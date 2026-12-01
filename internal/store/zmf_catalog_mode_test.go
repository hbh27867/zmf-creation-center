package store

import (
	"path/filepath"
	"strings"
	"testing"
)

// (f) PutZMFSpec refuses an empty catalog_mode, and a legacy row with no mode
// anywhere lands in its own "unknown" attribution segment instead of the A arm.
func TestCatalogModeEmptyIsRejectedAndBucketedUnknown(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "catalog-mode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertRun(&Run{ID: "run", Mode: "zmf"}, nil); err != nil {
		t.Fatal(err)
	}

	err = db.PutZMFSpec(ZMFSpec{TaskID: "task", RunID: "run"})
	if err == nil || !strings.Contains(err.Error(), "catalog_mode") {
		t.Fatalf("empty catalog_mode error=%v want catalog_mode rejection", err)
	}

	now := Now()
	if _, err := db.sql.Exec(`INSERT INTO zmf_spec
(task_id, run_id, data, verdict, created_at, updated_at) VALUES ('legacy','run','{}','selected',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	verdicts, err := db.ZMFVerdictsByCatalogModeAndTemplate()
	if err != nil {
		t.Fatal(err)
	}
	unknown := verdicts["unknown|pre_template_hash"]
	if unknown == nil || unknown["selected"] != 1 || unknown["total"] != 1 {
		t.Fatalf("unknown segment=%v want selected=1 total=1", unknown)
	}
	if _, leaked := verdicts["legacy_recipe|pre_template_hash"]; leaked {
		t.Fatal("row without catalog_mode leaked into the legacy_recipe (A arm) segment")
	}
}
