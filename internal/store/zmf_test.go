package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestZMFEvidenceAndGroupVerdict(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertRun(&Run{ID: "run", Mode: "zmf", Meta: json.RawMessage(`{"keep":true}`)}, []Image{
		{ID: "m1", Idx: 0, Meta: json.RawMessage(`{"prompt":"x"}`)},
		{ID: "m2", Idx: 1, Meta: json.RawMessage(`{"prompt":"x"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpec(ZMFSpec{TaskID: "task", RunID: "run", ThemeID: "theme", CatalogMode: "legacy_recipe", AutoPass: true}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []ZMFEvidence{{TaskID: "task", ImageID: "m1", Pass: "moss_base"}, {TaskID: "task", ImageID: "m2", Pass: "krea2_refine"}} {
		if err := db.PutZMFEvidence(e); err != nil {
			t.Fatal(err)
		}
	}
	evidence, err := db.ZMFEvidence("task")
	if err != nil || len(evidence) != 2 {
		t.Fatalf("evidence=%+v err=%v", evidence, err)
	}
	if _, err := db.SetZMFVerdict("task", "rejected", ""); err == nil {
		t.Fatal("rejection without reason accepted")
	}
	spec, err := db.SetZMFVerdict("task", "alternate", "")
	if err != nil || spec.Verdict != "backup" || !spec.AutoPass {
		t.Fatalf("spec=%+v err=%v", spec, err)
	}
	run, err := db.GetRun("run")
	if err != nil {
		t.Fatal(err)
	}
	var runMeta, imageMeta map[string]any
	if err := json.Unmarshal(run.Meta, &runMeta); err != nil || runMeta["zmfVerdict"] != "backup" || runMeta["keep"] != true {
		t.Fatalf("run meta=%s", run.Meta)
	}
	for _, im := range run.Images {
		if err := json.Unmarshal(im.Meta, &imageMeta); err != nil || imageMeta["zmfVerdict"] != "backup" {
			t.Fatalf("image %s meta=%s", im.ID, im.Meta)
		}
	}
	if _, err := db.SetZMFVerdict("task", "selected", ""); err != nil {
		t.Fatal(err)
	}
	spec, _ = db.GetZMFSpec("task")
	if spec.Verdict != "selected" || spec.RejectReason != "" || !spec.AutoPass {
		t.Fatalf("final spec=%+v", spec)
	}
	if _, err := db.SetZMFVerdict("task", "unknown", ""); err == nil {
		t.Fatal("unknown verdict accepted")
	}
	if _, err := db.SetZMFVerdict("task", "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestZMFSpecNormalizesVerdictAndRejectsDuplicateSignature(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	newRun := func(id string) *Run {
		return &Run{ID: id, Mode: "zmf"}
	}
	if err := db.InsertRun(newRun("run1"), nil); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertRun(newRun("run2"), nil); err != nil {
		t.Fatal(err)
	}
	spec := ZMFSpec{TaskID: "task1", RunID: "run1", SemanticSignature: "signature", CatalogMode: "legacy_recipe", Verdict: "alternate"}
	if err := db.PutZMFSpec(spec); err != nil {
		t.Fatal(err)
	}
	stored, err := db.GetZMFSpec("task1")
	if err != nil || stored.Verdict != "backup" {
		t.Fatalf("stored=%+v err=%v", stored, err)
	}
	err = db.InsertZMFTask(newRun("run3"), nil, ZMFSpec{TaskID: "task2", RunID: "run3", SemanticSignature: "signature"})
	if !errors.Is(err, ErrDuplicateZMFSignature) {
		t.Fatalf("duplicate error=%v", err)
	}
	if _, err := db.GetRun("run3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("duplicate transaction left run: %v", err)
	}
}
