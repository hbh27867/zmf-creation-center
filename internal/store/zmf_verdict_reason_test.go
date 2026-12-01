package store

import (
	"path/filepath"
	"testing"
)

func TestSetZMFVerdictRejectReasonEnum(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "verdict-reason.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertRun(&Run{ID: "run", Mode: "zmf"}, []Image{{ID: "m1", Idx: 0, Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpec(ZMFSpec{TaskID: "task", RunID: "run", CatalogMode: "legacy_recipe", AutoPass: true}); err != nil {
		t.Fatal(err)
	}

	// A non-empty reason that is not in ZMFRejectReasons must be rejected.
	if _, err := db.SetZMFVerdict("task", "rejected", "我自己写的自由文本理由"); err == nil {
		t.Fatal("illegal reject reason accepted")
	}

	// A reason from the allowed set is accepted and persisted.
	if _, err := db.SetZMFVerdict("task", "rejected", "主体太小"); err != nil {
		t.Fatalf("legal reject reason rejected: %v", err)
	}
	spec, err := db.GetZMFSpec("task")
	if err != nil {
		t.Fatal(err)
	}
	if spec.RejectReason != "主体太小" {
		t.Fatalf("persisted reason=%q want 主体太小", spec.RejectReason)
	}
}
