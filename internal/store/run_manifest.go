package store

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AtomicWriteFile writes a complete file in the destination directory and
// replaces the destination only after the contents are durable.
func AtomicWriteFile(path string, data []byte, mode fs.FileMode) (err error) {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("atomic write path is empty")
	}
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer func() {
		_ = file.Close()
		if err != nil {
			_ = os.Remove(tempPath)
		}
	}()
	if err = file.Chmod(mode); err != nil {
		return err
	}
	if _, err = file.Write(data); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(tempPath, path); err != nil {
		return err
	}
	return nil
}

// WriteJSONAtomic marshals before touching the destination and then uses the
// same temp-file/fsync/rename path as every other ZMF export.
func WriteJSONAtomic(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return AtomicWriteFile(path, raw, 0o644)
}

// ZMFRunManifest is a per-image backup of the SQLite evidence row. The
// embedded evidence fields intentionally keep the same JSON names as
// zmf_evidence; SQLite remains the source of truth.
type ZMFRunManifest struct {
	SchemaVersion     string          `json:"schema_version"`
	SourceOfTruth     string          `json:"source_of_truth"`
	RunID             string          `json:"runId"`
	CreatedAt         string          `json:"createdAt"`
	OriginalRequest   string          `json:"originalRequest,omitempty"`
	Recipe            json.RawMessage `json:"recipe,omitempty"`
	Model             string          `json:"model,omitempty"`
	ModelLabel        string          `json:"modelLabel,omitempty"`
	SemanticSignature string          `json:"semanticSignature,omitempty"`
	CompilerVersion   string          `json:"compilerVersion,omitempty"`
	ZMFEvidence
}

// ImageRunManifestPath returns the unique sidecar path for one image. A run
// directory can contain many images, so each sidecar is named after its image
// rather than sharing a single run.json filename.
func ImageRunManifestPath(imagePath string) string {
	ext := filepath.Ext(imagePath)
	return strings.TrimSuffix(imagePath, ext) + ".run.json"
}

// WriteZMFImageRunManifest reads the authoritative Spec/run rows and writes a
// durable JSON sidecar beside one evidence-backed image.
func WriteZMFImageRunManifest(db *DB, evidence ZMFEvidence) (string, error) {
	if db == nil {
		return "", fmt.Errorf("run manifest database is required")
	}
	if strings.TrimSpace(evidence.Path) == "" {
		return "", fmt.Errorf("run manifest evidence path is empty")
	}
	stored, err := db.GetZMFSpec(evidence.TaskID)
	if err != nil {
		return "", err
	}
	run, err := db.GetRun(stored.RunID)
	if err != nil {
		return "", err
	}
	manifest := ZMFRunManifest{
		SchemaVersion: "1.0", SourceOfTruth: "sqlite", RunID: run.ID, CreatedAt: run.CreatedAt,
		OriginalRequest: run.OriginalRequest, Recipe: run.Recipe, Model: run.Model, ModelLabel: run.ModelLabel,
		SemanticSignature: stored.SemanticSignature, CompilerVersion: stored.CompilerVersion,
		ZMFEvidence: evidence,
	}
	path := ImageRunManifestPath(evidence.Path)
	if err := WriteJSONAtomic(path, manifest); err != nil {
		return "", err
	}
	return path, nil
}
