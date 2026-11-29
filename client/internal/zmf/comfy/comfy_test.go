package comfy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yang0/handraw-client/internal/zmf/profile"
)

func testBinding() Binding {
	return Binding{
		Positive:       Target{Node: "1", Field: "text"},
		Negative:       Target{Node: "2", Field: "text"},
		Seeds:          []Target{{Node: "3", Field: "seed", Pass: "moss_base"}, {Node: "4", Field: "noise_seed", Pass: "krea2_refine"}},
		FilenamePrefix: []Target{{Node: "5", Field: "filename_prefix"}, {Node: "6", Field: "filename_prefix"}},
		Outputs:        []OutputLabel{{Node: "5", Pass: "moss_base"}, {Node: "6", Pass: "krea2_refine"}},
	}
}

func testGraph() Graph {
	return Graph{
		"1": map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{"text": "old"}},
		"2": map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{"text": "old negative"}},
		"3": map[string]any{"class_type": "KSampler", "inputs": map[string]any{"seed": 0}},
		"4": map[string]any{"class_type": "KSamplerAdvanced", "inputs": map[string]any{"noise_seed": 0}},
		"5": map[string]any{"class_type": "SaveImage", "inputs": map[string]any{"filename_prefix": "old"}},
		"6": map[string]any{"class_type": "SaveImage", "inputs": map[string]any{"filename_prefix": "old"}},
	}
}

func TestBindingApplyIsolatedAndUsesStageSeeds(t *testing.T) {
	template := testGraph()
	binding := testBinding()
	graph, err := binding.Apply(template, Request{Positive: "positive", Negative: "negative", Seed: 10, Seeds: map[string]int64{"moss_base": 101, "krea2_refine": 202}, Prefix: "task/../bad"})
	if err != nil {
		t.Fatal(err)
	}
	if got := graph["1"].(map[string]any)["inputs"].(map[string]any)["text"]; got != "positive" {
		t.Fatalf("positive=%v", got)
	}
	if got := graph["3"].(map[string]any)["inputs"].(map[string]any)["seed"]; got != int64(101) {
		t.Fatalf("moss seed=%v", got)
	}
	if got := graph["4"].(map[string]any)["inputs"].(map[string]any)["noise_seed"]; got != int64(202) {
		t.Fatalf("krea2 seed=%v", got)
	}
	if got := graph["5"].(map[string]any)["inputs"].(map[string]any)["filename_prefix"]; got != "task____bad" {
		t.Fatalf("prefix=%v", got)
	}
	if got := template["1"].(map[string]any)["inputs"].(map[string]any)["text"]; got != "old" {
		t.Fatal("template mutated")
	}
}

func TestGraphRejectsUIAndVirtualNodes(t *testing.T) {
	if _, err := ParseGraph([]byte(`{"nodes":[],"links":[]}`)); err == nil {
		t.Fatal("expected UI format rejection")
	}
	if _, err := ParseGraph([]byte(`{"1":{"class_type":"easy getNode","inputs":{}}}`)); err == nil {
		t.Fatal("expected virtual node rejection")
	}
}

func TestValidateBaseURLOnlyAllowsLoopback(t *testing.T) {
	for _, raw := range []string{"http://example.com:8188", "ftp://127.0.0.1:8188", "http://user@127.0.0.1:8188", "http://127.0.0.1:8188?x=1"} {
		if _, err := ValidateBaseURL(raw); err == nil {
			t.Fatalf("expected rejection: %s", raw)
		}
	}
	if _, err := ValidateBaseURL("http://127.0.0.1:8188/"); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateDownloadsAllLabelledOutputs(t *testing.T) {
	var interrupted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			var body struct {
				Prompt   Graph  `json:"prompt"`
				ClientID string `json:"client_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.ClientID == "" || body.Prompt["1"].(map[string]any)["inputs"].(map[string]any)["text"] != "positive" {
				t.Errorf("bad submission: %#v", body)
			}
			_, _ = io.WriteString(w, `{"prompt_id":"p1"}`)
		case "/history/p1":
			if r.URL.Query().Get("unused") != "" {
				t.Error("unexpected query")
			}
			_, _ = io.WriteString(w, `{"p1":{"outputs":{"5":{"images":[{"filename":"m1.png","subfolder":"","type":"output"}]},"6":{"images":[{"filename":"m2.png","subfolder":"","type":"output"}]}},"status":{"completed":true,"status_str":"success"}}}`)
		case "/view":
			if r.URL.Query().Get("filename") == "m1.png" {
				_, _ = io.WriteString(w, "first-image")
			} else {
				_, _ = io.WriteString(w, "second-image")
			}
		case "/interrupt":
			interrupted.Store(true)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewClient(Config{BaseURL: server.URL, PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	outputs, err := client.Generate(context.Background(), testGraph(), testBinding(), Request{Positive: "positive", Negative: "negative", Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(outputs) != 2 || outputs[0].Pass != "moss_base" || outputs[1].Pass != "krea2_refine" {
		t.Fatalf("outputs=%#v", outputs)
	}
	if string(outputs[0].Data) != "first-image" || string(outputs[1].Data) != "second-image" {
		t.Fatal("wrong image bytes")
	}
	if interrupted.Load() {
		t.Fatal("successful generation interrupted")
	}
}

func TestGeneratePersistsPromptIDBeforePolling(t *testing.T) {
	var persisted atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			_, _ = io.WriteString(w, `{"prompt_id":"persisted"}`)
		case "/history/persisted":
			if persisted.Load() != "persisted" {
				t.Error("polling began before prompt ID persistence")
			}
			_, _ = io.WriteString(w, `{"persisted":{"outputs":{"5":{"images":[{"filename":"m1.png"}]},"6":{"images":[{"filename":"m2.png"}]}},"status":{"completed":true}}}`)
		case "/view":
			_, _ = io.WriteString(w, "image")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewClient(Config{BaseURL: server.URL, PollInterval: time.Millisecond, OnSubmit: func(id string) error {
		persisted.Store(id)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Generate(context.Background(), testGraph(), testBinding(), Request{Positive: "positive", Seed: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateCancellationInterrupts(t *testing.T) {
	interrupted := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			_, _ = io.WriteString(w, `{"prompt_id":"p1"}`)
		case "/history/p1":
			http.NotFound(w, r)
		case "/interrupt":
			interrupted <- struct{}{}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewClient(Config{BaseURL: server.URL, PollInterval: 5 * time.Millisecond, Timeout: 40 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Generate(context.Background(), testGraph(), testBinding(), Request{Positive: "positive", Negative: "negative", Seed: 1})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error=%v", err)
	}
	select {
	case <-interrupted:
	case <-time.After(time.Second):
		t.Fatal("missing /interrupt")
	}
}

func TestDefaultProfileGraphBinding(t *testing.T) {
	_, binding, raw, err := profile.Default()
	if err != nil {
		t.Fatal(err)
	}
	graph, err := ParseGraph(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, violation := range bindingBinding(binding).Verify(graph) {
		if strings.HasPrefix(violation.Code, "E_") {
			t.Fatalf("%s: %s", violation.Field, violation.Msg)
		}
	}
	applied, err := bindingBinding(binding).Apply(graph, Request{Positive: "positive", Negative: "negative", Seed: 11, Seeds: map[string]int64{"moss_base": 11, "krea2_refine": 12}, Prefix: "ZMF_TEST"})
	if err != nil {
		t.Fatal(err)
	}
	if got := applied["76"].(map[string]any)["inputs"].(map[string]any)["value"]; got != "positive" {
		t.Fatalf("positive binding=%v", got)
	}
	if got := applied["26"].(map[string]any)["inputs"].(map[string]any)["text"]; got != "negative" {
		t.Fatalf("negative binding=%v", got)
	}
	if binding.Size != nil {
		t.Fatal("default profile must not inject size")
	}
}

func bindingBinding(binding profile.Binding) Binding {
	result := Binding{
		Positive:     Target{Node: binding.Positive.Node, Field: binding.Positive.Field, Optional: binding.Positive.Optional, Pass: binding.Positive.Pass},
		Negative:     Target{Node: binding.Negative.Node, Field: binding.Negative.Field, Optional: binding.Negative.Optional, Pass: binding.Negative.Pass},
		NativePixels: binding.NativePixels,
	}
	for _, target := range binding.Seeds {
		result.Seeds = append(result.Seeds, Target{Node: target.Node, Field: target.Field, Optional: target.Optional, Pass: target.Pass})
	}
	for _, target := range binding.FilenamePrefix {
		result.FilenamePrefix = append(result.FilenamePrefix, Target{Node: target.Node, Field: target.Field, Optional: target.Optional, Pass: target.Pass})
	}
	for _, output := range binding.Outputs {
		result.Outputs = append(result.Outputs, OutputLabel{Node: output.Node, Pass: output.Pass})
	}
	if binding.Size != nil {
		result.Size = &SizeTarget{Node: binding.Size.Node, WidthField: binding.Size.WidthField, HeightField: binding.Size.HeightField}
	}
	return result
}
