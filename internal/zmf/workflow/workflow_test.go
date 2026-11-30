package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func fixtureGraph() map[string]any {
	node := func(class string, inputs map[string]any) map[string]any {
		return map[string]any{"class_type": class, "inputs": inputs}
	}
	return map[string]any{
		"76":  node("PrimitiveStringMultiline", map[string]any{"value": "old"}),
		"26":  node("PrimitiveString", map[string]any{"text": "old"}),
		"16":  node("KSampler", map[string]any{"seed": 0}),
		"276": node("KSamplerAdvanced", map[string]any{"noise_seed": 0}),
		"437": node("SaveImage", map[string]any{"filename_prefix": "old"}),
		"407": node("SaveImage", map[string]any{"filename_prefix": "old"}),
	}
}

func fixtureStore(t *testing.T) (*Store, []byte) {
	t.Helper()
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(fixtureGraph())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	store.Profile.Source.APISHA256 = hex.EncodeToString(sum[:])
	return store, raw
}

func TestMissingWorkflowFailsClosed(t *testing.T) {
	store, _ := fixtureStore(t)
	store.Profile.ID = "missing-custom-workflow"
	state := store.Status()
	if state.Ready || state.ErrorCode != "E_WORKFLOW_MISSING" {
		t.Fatalf("state=%+v", state)
	}
	_, err := store.Load()
	var wfErr *Error
	if !errors.As(err, &wfErr) || wfErr.Code != "E_WORKFLOW_MISSING" {
		t.Fatalf("error=%v", err)
	}
}

func TestImportValidatesAndAtomicallyInstalls(t *testing.T) {
	store, raw := fixtureStore(t)
	state, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Ready || state.SHA256 != store.Profile.Source.APISHA256 {
		t.Fatalf("state=%+v", state)
	}
	installed, err := os.ReadFile(filepath.Join(store.Dir, store.Profile.Workflow))
	if err != nil || string(installed) != string(raw) {
		t.Fatalf("installed=%q err=%v", installed, err)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.Graph) != 6 {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
}

func TestLoadRejectsSymlink(t *testing.T) {
	store, raw := fixtureStore(t)
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(store.Dir, store.Profile.Workflow)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err := store.Load()
	var wfErr *Error
	if !errors.As(err, &wfErr) || wfErr.Code != "E_WORKFLOW_INVALID" {
		t.Fatalf("error=%v", err)
	}
}

func TestImportFailurePreservesExistingWorkflow(t *testing.T) {
	store, raw := fixtureStore(t)
	if _, err := store.Import(raw); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		raw  []byte
		code string
	}{
		{"json", []byte(`{"76":`), "E_WORKFLOW_INVALID_JSON"},
		{"format", []byte(`{"nodes":[],"links":[]}`), "E_WORKFLOW_INVALID_FORMAT"},
		{"hash", []byte(`{"76":{"class_type":"PrimitiveStringMultiline","inputs":{"value":"changed"}}}`), "E_WORKFLOW_HASH_MISMATCH"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Import(tc.raw)
			var wfErr *Error
			if !errors.As(err, &wfErr) || wfErr.Code != tc.code {
				t.Fatalf("error=%v", err)
			}
			installed, readErr := os.ReadFile(filepath.Join(store.Dir, store.Profile.Workflow))
			if readErr != nil || string(installed) != string(raw) {
				t.Fatal("failed import replaced the valid workflow")
			}
		})
	}
}

func TestImportRejectsBindingMismatch(t *testing.T) {
	for _, missing := range []string{"76", "437"} {
		t.Run(missing, func(t *testing.T) {
			store, _ := fixtureStore(t)
			graph := fixtureGraph()
			delete(graph, missing)
			raw, _ := json.Marshal(graph)
			sum := sha256.Sum256(raw)
			store.Profile.Source.APISHA256 = hex.EncodeToString(sum[:])
			_, err := store.Import(raw)
			var wfErr *Error
			if !errors.As(err, &wfErr) || wfErr.Code != "E_WORKFLOW_BINDING_MISMATCH" {
				t.Fatalf("error=%v", err)
			}
			if _, statErr := os.Stat(filepath.Join(store.Dir, store.Profile.Workflow)); !os.IsNotExist(statErr) {
				t.Fatal("invalid binding created a workflow file")
			}
		})
	}
}
