package nightrun

// P0 preflight tests. Every ComfyUI interaction is an httptest stub; nothing
// here touches a real ComfyUI endpoint or port 3415.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

type comfyStub struct {
	server *httptest.Server
	mu     sync.Mutex
	hits   map[string]int
}

func (s *comfyStub) objectInfoURL() string { return s.server.URL + "/object_info" }

func (s *comfyStub) record(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hits[r.Method+" "+r.URL.Path]++
}

func (s *comfyStub) count(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[key]
}

func (s *comfyStub) total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := 0
	for _, n := range s.hits {
		sum += n
	}
	return sum
}

func (s *comfyStub) keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.hits))
	for key := range s.hits {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func newComfyStub(t *testing.T, info map[string]any) *comfyStub {
	t.Helper()
	stub := &comfyStub{hits: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/object_info", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			t.Errorf("encode stub object_info: %v", err)
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		http.NotFound(w, r)
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

// buildObjectInfo fabricates an object_info catalogue that exactly satisfies the
// embedded frozen graph. COMBO options are the union of every value used by
// nodes of that class, which is how real ComfyUI reports shared loader classes.
func buildObjectInfo(t *testing.T) map[string]any {
	t.Helper()
	raw, _, err := frozenWorkflow()
	if err != nil {
		t.Fatalf("frozenWorkflow: %v", err)
	}
	nodes, err := parseWorkflow(raw)
	if err != nil {
		t.Fatalf("parseWorkflow: %v", err)
	}
	generic := map[string]map[string]bool{}
	options := map[string]map[string]map[string]bool{}
	for _, node := range nodes {
		if generic[node.ClassType] == nil {
			generic[node.ClassType] = map[string]bool{}
		}
		if options[node.ClassType] == nil {
			options[node.ClassType] = map[string]map[string]bool{}
		}
		for name, value := range node.Inputs {
			if text, ok := value.(string); ok && isModelInputKey(name) {
				if options[node.ClassType][name] == nil {
					options[node.ClassType][name] = map[string]bool{}
				}
				options[node.ClassType][name][text] = true
				continue
			}
			generic[node.ClassType][name] = true
		}
	}
	info := map[string]any{}
	for class, names := range generic {
		required := map[string]any{}
		for name := range names {
			required[name] = []any{"STRING"}
		}
		for name, set := range options[class] {
			list := make([]string, 0, len(set))
			for value := range set {
				list = append(list, value)
			}
			sort.Strings(list)
			required[name] = []any{"COMBO", map[string]any{"options": list}}
		}
		info[class] = map[string]any{"input": map[string]any{"required": required}}
	}
	return info
}

func requiredInputs(t *testing.T, info map[string]any, class string) map[string]any {
	t.Helper()
	node, ok := info[class].(map[string]any)
	if !ok {
		t.Fatalf("stub object_info missing class %q", class)
	}
	input, ok := node["input"].(map[string]any)
	if !ok {
		t.Fatalf("stub object_info class %q missing input", class)
	}
	required, ok := input["required"].(map[string]any)
	if !ok {
		t.Fatalf("stub object_info class %q missing required", class)
	}
	return required
}

func dropComboOption(t *testing.T, info map[string]any, class, input, value string) {
	t.Helper()
	required := requiredInputs(t, info, class)
	spec, ok := required[input].([]any)
	if !ok || len(spec) != 2 {
		t.Fatalf("stub input %s.%s is not a COMBO spec: %#v", class, input, required[input])
	}
	meta, ok := spec[1].(map[string]any)
	if !ok {
		t.Fatalf("stub input %s.%s has no COMBO meta", class, input)
	}
	list, ok := meta["options"].([]string)
	if !ok {
		t.Fatalf("stub input %s.%s has no options", class, input)
	}
	kept := make([]string, 0, len(list))
	removed := false
	for _, option := range list {
		if normalizeModelPath(option) == normalizeModelPath(value) {
			removed = true
			continue
		}
		kept = append(kept, option)
	}
	if !removed {
		t.Fatalf("stub input %s.%s does not contain %q", class, input, value)
	}
	meta["options"] = kept
}

func newTestPreflight(t *testing.T, objectInfoURL, modelsDir string) (*Preflight, *ManifestStore) {
	t.Helper()
	store, err := OpenManifestStore(filepath.Join(t.TempDir(), "preflight.db"), nil)
	if err != nil {
		t.Fatalf("OpenManifestStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p, err := NewPreflight(PreflightConfig{ObjectInfoURL: objectInfoURL, ModelsDir: modelsDir, Store: store})
	if err != nil {
		t.Fatalf("NewPreflight: %v", err)
	}
	return p, store
}

func hasItem(items []PreflightItem, level, kind, nodeID string) bool {
	for _, item := range items {
		if item.Level == level && item.Kind == kind && item.NodeID == nodeID {
			return true
		}
	}
	return false
}

func TestPreflightBlocksMissingNodeClass(t *testing.T) {
	info := buildObjectInfo(t)
	delete(info, "LoadImage")
	stub := newComfyStub(t, info)
	p, store := newTestPreflight(t, stub.objectInfoURL(), "")

	result, err := p.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result.Result != PreflightBlock {
		t.Fatalf("result=%s want block; items=%+v", result.Result, result.Items)
	}
	if !hasItem(result.Items, PreflightBlock, "node_class", "419") {
		t.Fatalf("block item for node 419 missing: %+v", result.Items)
	}
	log, ok, err := store.LatestLog(context.Background())
	if err != nil || !ok {
		t.Fatalf("LatestLog ok=%v err=%v", ok, err)
	}
	if log.Result != PreflightBlock {
		t.Fatalf("persisted result=%s want block", log.Result)
	}
	if err := p.RequirePass(context.Background()); err == nil {
		t.Fatalf("RequirePass must fail on block")
	} else if structured := AsError(err); structured == nil || structured.Status != http.StatusConflict || structured.Code != "E_PREFLIGHT_BLOCKED" {
		t.Fatalf("RequirePass error=%v want 409 E_PREFLIGHT_BLOCKED", err)
	}
}

func TestPreflightBlocksMissingInputName(t *testing.T) {
	info := buildObjectInfo(t)
	required := requiredInputs(t, info, "EmptyLatentImage")
	required["width_v2"] = required["width"]
	delete(required, "width")
	stub := newComfyStub(t, info)
	p, _ := newTestPreflight(t, stub.objectInfoURL(), "")

	result, err := p.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result.Result != PreflightBlock {
		t.Fatalf("result=%s want block; items=%+v", result.Result, result.Items)
	}
	found := false
	for _, item := range result.Items {
		if item.Kind == "input_name" && item.NodeID == "22" && item.InputName == "width" {
			found = true
		}
	}
	if !found {
		t.Fatalf("input_name block for node 22 width missing: %+v", result.Items)
	}
}

func TestPreflightBlocksMissingModelFile(t *testing.T) {
	info := buildObjectInfo(t)
	dropComboOption(t, info, "VAELoader", "vae_name", "flux2-vae.safetensors")
	stub := newComfyStub(t, info)
	p, _ := newTestPreflight(t, stub.objectInfoURL(), "")

	result, err := p.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result.Result != PreflightBlock {
		t.Fatalf("result=%s want block; items=%+v", result.Result, result.Items)
	}
	found := false
	for _, item := range result.Items {
		if item.Kind == "model_file" && item.NodeID == "27" && normalizeModelPath(item.FileName) == "flux2-vae.safetensors" {
			found = true
		}
	}
	if !found {
		t.Fatalf("model_file block for node 27 missing: %+v", result.Items)
	}
}

func TestPreflightWarnHashChange(t *testing.T) {
	info := buildObjectInfo(t)
	stub := newComfyStub(t, info)
	modelsDir := t.TempDir()
	target := filepath.Join(modelsDir, "flux2-vae.safetensors")
	if err := os.WriteFile(target, []byte("first-content"), 0o644); err != nil {
		t.Fatalf("write model: %v", err)
	}
	p, store := newTestPreflight(t, stub.objectInfoURL(), modelsDir)

	first, err := p.Check(context.Background())
	if err != nil {
		t.Fatalf("first Check: %v", err)
	}
	if first.Result != PreflightPass {
		t.Fatalf("first result=%s want pass; items=%+v", first.Result, first.Items)
	}
	entries, err := store.Entries(context.Background(), first.WorkflowSHA256)
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	verified := 0
	for _, entry := range entries {
		if entry.Verified && normalizeModelPath(entry.FileName) == "flux2-vae.safetensors" {
			verified++
		}
	}
	if verified != 1 {
		t.Fatalf("verified manifest rows for flux2-vae=%d want 1 (rows=%+v)", verified, entries)
	}

	if err := os.WriteFile(target, []byte("second-content-different"), 0o644); err != nil {
		t.Fatalf("rewrite model: %v", err)
	}
	second, err := p.Check(context.Background())
	if err != nil {
		t.Fatalf("second Check: %v", err)
	}
	if second.Result != PreflightWarn {
		t.Fatalf("second result=%s want warn; items=%+v", second.Result, second.Items)
	}
	if !hasItem(second.Items, PreflightWarn, "model_hash", "27") {
		t.Fatalf("model_hash warn for node 27 missing: %+v", second.Items)
	}
	for _, item := range second.Items {
		if item.Level == PreflightBlock {
			t.Fatalf("hash change must not block: %+v", second.Items)
		}
	}
}

func TestPreflightPassAllOk(t *testing.T) {
	info := buildObjectInfo(t)
	stub := newComfyStub(t, info)
	// An empty models directory means every file is 无法核对, which is not a
	// failure: the COMBO list is the authoritative existence check.
	p, _ := newTestPreflight(t, stub.objectInfoURL(), t.TempDir())

	result, err := p.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result.Result != PreflightPass {
		t.Fatalf("result=%s want pass; items=%+v", result.Result, result.Items)
	}
	if len(result.Items) != 0 {
		t.Fatalf("pass must produce no items: %+v", result.Items)
	}
	if result.ModelCount == 0 {
		t.Fatalf("model count must be non-zero for the frozen graph")
	}
	if result.UnverifiedCount != result.ModelCount {
		t.Fatalf("unverified=%d want %d", result.UnverifiedCount, result.ModelCount)
	}
	if err := p.RequirePass(context.Background()); err != nil {
		t.Fatalf("RequirePass: %v", err)
	}
}

func TestManifestAcceptRejectShortReason(t *testing.T) {
	info := buildObjectInfo(t)
	stub := newComfyStub(t, info)
	p, store := newTestPreflight(t, stub.objectInfoURL(), "")
	api := &PreflightAPI{Preflight: p, Store: store}
	server := httptest.NewServer(api.Handler())
	defer server.Close()

	resp, err := http.Post(server.URL+"/api/zmf/nightrun/manifest/accept", "application/json",
		strings.NewReader(`{"reason":"abc"}`))
	if err != nil {
		t.Fatalf("POST accept: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d want 422", resp.StatusCode)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != "preflight_reason_too_short" {
		t.Fatalf("code=%q want preflight_reason_too_short", body.Code)
	}
}

func TestPreflightNeverSubmitsToComfy(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"pass", func(map[string]any) {}},
		{"missing_class", func(info map[string]any) { delete(info, "LoadImage") }},
		{"missing_input", func(info map[string]any) {
			required := requiredInputs(t, info, "EmptyLatentImage")
			required["width_v2"] = required["width"]
			delete(required, "width")
		}},
		{"missing_model", func(info map[string]any) {
			dropComboOption(t, info, "VAELoader", "vae_name", "flux2-vae.safetensors")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info := buildObjectInfo(t)
			tc.mutate(info)
			stub := newComfyStub(t, info)
			p, _ := newTestPreflight(t, stub.objectInfoURL(), "")
			if _, err := p.Check(context.Background()); err != nil {
				t.Fatalf("Check: %v", err)
			}
			if got := stub.count("POST /prompt"); got != 0 {
				t.Fatalf("preflight POSTed to /prompt %d times", got)
			}
			if stub.count("GET /object_info") == 0 {
				t.Fatalf("stub never saw GET /object_info")
			}
			for _, key := range stub.keys() {
				if key != "GET /object_info" {
					t.Fatalf("unexpected ComfyUI call %q", key)
				}
			}
			if stub.total() != stub.count("GET /object_info") {
				t.Fatalf("unexpected extra requests: %+v", stub.keys())
			}
		})
	}
}
