package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZ3AtomicWriteReplacesDurablyAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cut_sheet.json")
	if err := WriteJSONAtomic(path, map[string]any{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSONAtomic(path, map[string]any{"b": []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "{\n  \"b\": [\n    1,\n    2\n  ]\n}\n" {
		t.Fatalf("content=%q err=%v", raw, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "cut_sheet.json" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("temp files left behind: %v", names)
	}
	// A marshal failure never touches the destination.
	before := string(raw)
	if err := WriteJSONAtomic(path, map[string]any{"bad": make(chan int)}); err == nil {
		t.Fatal("unmarshalable value accepted")
	}
	raw, _ = os.ReadFile(path)
	if string(raw) != before {
		t.Fatal("failed write changed the destination")
	}
	// An empty path or a missing directory fails without creating anything.
	if err := AtomicWriteFile("  ", []byte("x"), 0o644); err == nil {
		t.Fatal("empty path accepted")
	}
	if err := AtomicWriteFile(filepath.Join(dir, "missing", "x.json"), []byte("x"), 0o644); err == nil {
		t.Fatal("missing directory accepted")
	}
	// Existing destination survives a write into an unwritable directory.
	if err := AtomicWriteFile(filepath.Join(dir, "cut_sheet.json"), []byte(`{"c":3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if string(raw) != `{"c":3}` {
		t.Fatalf("raw bytes not written verbatim: %q", raw)
	}
}

func TestH15RunManifestMirrorsEvidenceRowBesideImage(t *testing.T) {
	db := openV2TestDB(t)
	path, sha := seedVerifiedTask(t, db, "task", "img")
	if _, err := db.sql.Exec(`UPDATE runs SET original_request=?,recipe=?,model=?,model_label=? WHERE id='run-task'`,
		`{"prompt":"compiled positive"}`, `{"styleIds":["ZM-R2-L"],"ratio":"16:9"}`, "local:comfyui", "MOSS"); err != nil {
		t.Fatal(err)
	}
	if ImageRunManifestPath(path) != strings.TrimSuffix(path, ".png")+".run.json" {
		t.Fatalf("sidecar path=%s", ImageRunManifestPath(path))
	}
	manifestPath, err := WriteZMFImageRunManifest(db, ZMFEvidence{TaskID: "task", ImageID: "img", Pass: "krea2_refine", SHA256: sha, Path: path, Width: 8, Height: 4, PromptID: "p1", Backend: "comfyui-local"})
	if err != nil {
		t.Fatal(err)
	}
	if manifestPath != ImageRunManifestPath(path) {
		t.Fatalf("manifest written to %s", manifestPath)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest ZMFRunManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != "1.0" || manifest.SourceOfTruth != "sqlite" || manifest.RunID != "run-task" || manifest.TaskID != "task" || manifest.ImageID != "img" || manifest.Pass != "krea2_refine" || manifest.SHA256 != sha || manifest.Width != 8 || manifest.Height != 4 || manifest.PromptID != "p1" || manifest.Backend != "comfyui-local" || manifest.CreatedAt == "" {
		t.Fatalf("manifest=%s", raw)
	}
	if manifest.OriginalRequest != `{"prompt":"compiled positive"}` || manifest.Model != "local:comfyui" || manifest.ModelLabel != "MOSS" {
		t.Fatalf("run fields not mirrored: %s", raw)
	}
	var recipe map[string]any
	if err := json.Unmarshal(manifest.Recipe, &recipe); err != nil || recipe["ratio"] != "16:9" {
		t.Fatalf("recipe=%s err=%v", manifest.Recipe, err)
	}
	// Evidence fields keep the same JSON names as zmf_evidence.
	var wire map[string]any
	_ = json.Unmarshal(raw, &wire)
	for _, key := range []string{"taskId", "imageId", "pass", "sha256", "width", "height", "promptId", "backend", "path"} {
		if _, ok := wire[key]; !ok {
			t.Fatalf("evidence field %q missing from sidecar: %s", key, raw)
		}
	}
	if _, ok := wire["verdict"]; ok {
		t.Fatalf("sidecar must not carry a verdict: %s", raw)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 2 {
		t.Fatalf("unexpected files beside the image: %d", len(entries))
	}
	if _, err := WriteZMFImageRunManifest(nil, ZMFEvidence{TaskID: "task", Path: path}); err == nil {
		t.Fatal("nil database accepted")
	}
	if _, err := WriteZMFImageRunManifest(db, ZMFEvidence{TaskID: "task"}); err == nil {
		t.Fatal("empty evidence path accepted")
	}
	if _, err := WriteZMFImageRunManifest(db, ZMFEvidence{TaskID: "missing", Path: path}); err == nil {
		t.Fatal("unknown task accepted")
	}
}
