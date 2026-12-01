package store

import (
	"path/filepath"
	"testing"
)

// (c) a failure in the side-table write must roll the main row back too.
// The failure is injected with a trigger, which fires inside the same tx.
func TestSideTableFailureRollsBackMainRow(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "side-tx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertRun(&Run{ID: "run", Mode: "zmf"}, []Image{{ID: "img", Idx: 0, Status: "done"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.sql.Exec(`CREATE TRIGGER fail_spec_catalog BEFORE INSERT ON zmf_spec_catalog
BEGIN SELECT RAISE(ABORT, 'injected spec_catalog failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpec(ZMFSpec{TaskID: "task", RunID: "run", CatalogMode: "legacy_recipe"}); err == nil {
		t.Fatal("PutZMFSpec succeeded despite injected side-table failure")
	}
	assertCount(t, db, `SELECT COUNT(*) FROM zmf_spec WHERE task_id='task'`, "zmf_spec")

	if _, err := db.sql.Exec(`DROP TRIGGER fail_spec_catalog`); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpec(ZMFSpec{TaskID: "task", RunID: "run", CatalogMode: "legacy_recipe"}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.sql.Exec(`CREATE TRIGGER fail_evidence_template BEFORE INSERT ON zmf_evidence_template
BEGIN SELECT RAISE(ABORT, 'injected evidence_template failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFEvidence(ZMFEvidence{TaskID: "task", ImageID: "img", Pass: "p1"}); err == nil {
		t.Fatal("PutZMFEvidence succeeded despite injected side-table failure")
	}
	assertCount(t, db, `SELECT COUNT(*) FROM zmf_evidence WHERE task_id='task'`, "zmf_evidence")
}

func assertCount(t *testing.T, db *DB, query, table string) {
	t.Helper()
	var count int
	if err := db.sql.QueryRow(query).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if count != 0 {
		t.Fatalf("%s has %d rows, want 0 after rollback", table, count)
	}
}
