package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow"
)

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestZMFProcessSavesBothOutputsAndNeverResubmits(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	first, second := testPNG(t, 8, 4), testPNG(t, 12, 6)
	var submissions atomic.Int32
	comfyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			submissions.Add(1)
			var body struct {
				Prompt map[string]any `json:"prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			node := body.Prompt["76"].(map[string]any)["inputs"].(map[string]any)
			if node["value"] != "compiled positive" {
				t.Errorf("positive=%v", node["value"])
			}
			_, _ = io.WriteString(w, `{"prompt_id":"p1"}`)
		case "/history/p1":
			_, _ = io.WriteString(w, `{"p1":{"outputs":{"437":{"images":[{"filename":"m1.png"}]},"407":{"images":[{"filename":"m2.png"}]}},"status":{"completed":true,"status_str":"success"}}}`)
		case "/view":
			if r.URL.Query().Get("filename") == "m1.png" {
				_, _ = w.Write(first)
			} else {
				_, _ = w.Write(second)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer comfyServer.Close()

	dir := t.TempDir()
	job := Spec{ModelRef: "local:comfyui", Prompt: "compiled positive", WPS: &WallpaperSpecRef{TaskID: "task", BaseURL: comfyServer.URL}}
	jobRaw, _ := json.Marshal(job)
	run := &store.Run{ID: "run", Mode: "zmf", Status: "queued", Dir: dir}
	im := store.Image{ID: "img", Idx: 0, Status: "queued", Meta: jobRaw}
	if err := db.InsertZMFTask(run, []store.Image{im}, store.ZMFSpec{
		TaskID: "task", RunID: "run", Data: json.RawMessage(`{"prompt":"compiled positive","negative_prompt":"negative","spec":{"seed":42}}`),
	}); err != nil {
		t.Fatal(err)
	}
	manager := New(db, nil, func(Event) {})
	workflowStore, err := workflow.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	node := func(class string, inputs map[string]any) map[string]any {
		return map[string]any{"class_type": class, "inputs": inputs}
	}
	raw, err := json.Marshal(map[string]any{
		"76":  node("PrimitiveStringMultiline", map[string]any{"value": "old"}),
		"26":  node("PrimitiveString", map[string]any{"text": "old"}),
		"16":  node("KSampler", map[string]any{"seed": 0}),
		"276": node("KSamplerAdvanced", map[string]any{"noise_seed": 0}),
		"437": node("SaveImage", map[string]any{"filename_prefix": "old"}),
		"407": node("SaveImage", map[string]any{"filename_prefix": "old"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	workflowStore.Profile.Source.APISHA256 = hex.EncodeToString(sum[:])
	if _, err := workflowStore.Import(raw); err != nil {
		t.Fatal(err)
	}
	manager.Workflows = workflowStore
	manager.process(context.Background(), im.ID)
	storedImage, err := db.GetImage(im.ID)
	if err != nil || storedImage.Status != "done" || storedImage.RemoteTaskID != "p1" {
		t.Fatalf("image=%+v err=%v", storedImage, err)
	}
	var storedJob Spec
	if err := json.Unmarshal(storedImage.Meta, &storedJob); err != nil || storedJob.WPS.PromptID != "p1" {
		t.Fatalf("job=%+v err=%v", storedJob, err)
	}
	for _, name := range []string{"01.png", "02-krea2_refine.png"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	evidence, err := db.ZMFEvidence("task")
	if err != nil || len(evidence) != 2 {
		t.Fatalf("evidence=%+v err=%v", evidence, err)
	}
	for _, item := range evidence {
		if item.PromptID != "p1" || item.Path == "" {
			t.Fatalf("evidence=%+v", item)
		}
		if _, err := os.Stat(item.Path); err != nil {
			t.Fatalf("evidence path %s: %v", item.Path, err)
		}
	}
	if err := db.UpdateImage(im.ID, map[string]any{"status": "queued"}); err != nil {
		t.Fatal(err)
	}
	manager.process(context.Background(), im.ID)
	if submissions.Load() != 1 {
		t.Fatalf("submissions=%d", submissions.Load())
	}
	storedImage, _ = db.GetImage(im.ID)
	if storedImage.Status != "done" {
		t.Fatalf("recovered image status=%s", storedImage.Status)
	}
}

func TestZMFProcessRejectsSiteModel(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	meta, _ := json.Marshal(Spec{ModelRef: "site:test", WPS: &WallpaperSpecRef{TaskID: "task"}})
	if err := db.InsertRun(&store.Run{ID: "run", Mode: "zmf"}, []store.Image{{ID: "img", Status: "queued", Meta: meta}}); err != nil {
		t.Fatal(err)
	}
	manager := New(db, nil, func(Event) {})
	manager.process(context.Background(), "img")
	im, _ := db.GetImage("img")
	if im.Status != "failed" || im.Error == "" {
		t.Fatalf("image=%+v", im)
	}
}
