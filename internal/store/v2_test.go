package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func openV2TestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func v2String(value string) *string { return &value }

func TestV2MigrationPreservesLegacyRowsAndAddsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE UNIQUE INDEX zmf_spec_signature ON zmf_spec(semantic_signature) WHERE semantic_signature <> ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO runs(id,created_at,updated_at,mode,title) VALUES('legacy-run','2026-01-01','2026-01-01','single','存量')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO images(id,run_id,idx,status,created_at,updated_at) VALUES('legacy-image','legacy-run',0,'done','2026-01-01','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_spec(task_id,run_id,semantic_signature,data,verdict,created_at,updated_at) VALUES('legacy-task','legacy-run','legacy-sig','{"kept":true}','selected','2026-01-01','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_evidence(task_id,image_id,pass,sha256) VALUES('legacy-task','legacy-image','legacy-pass','abc')`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacy, err := db.GetZMFSpec("legacy-task")
	if err != nil || legacy.Verdict != "selected" || !strings.Contains(string(legacy.Data), `"kept":true`) {
		t.Fatalf("legacy spec not preserved: %+v, %v", legacy, err)
	}
	var orientation, scope string
	var imported, triage, risk int
	if err := db.sql.QueryRow(`SELECT orientation,scope,imported FROM zmf_spec WHERE task_id='legacy-task'`).Scan(&orientation, &scope, &imported); err != nil {
		t.Fatal(err)
	}
	if orientation != "landscape" || scope != "production" || imported != 0 {
		t.Fatalf("unexpected spec defaults: %q %q %d", orientation, scope, imported)
	}
	if err := db.sql.QueryRow(`SELECT triage_pass,motion_risk FROM zmf_evidence WHERE task_id='legacy-task'`).Scan(&triage, &risk); err != nil {
		t.Fatal(err)
	}
	if triage != 0 || risk != 0 {
		t.Fatalf("legacy evidence checks must default to unreviewed: %d %d", triage, risk)
	}
	var oldIndex int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='zmf_spec_signature'`).Scan(&oldIndex); err != nil {
		t.Fatal(err)
	}
	if oldIndex != 0 {
		t.Fatal("global semantic_signature index still exists")
	}
	for table, columns := range map[string]int{"zmf_spec": 25, "zmf_evidence": 16} {
		var count int
		if err := db.sql.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?)`, table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != columns {
			t.Fatalf("%s has %d columns, expected %d", table, count, columns)
		}
	}
	for _, table := range []string{"zmf_series", "zmf_shot_slot", "zmf_slot_candidate", "zmf_variant", "zmf_clip", "zmf_publish", "zmf_decision", "zmf_night_run", "zmf_night_plan"} {
		var count int
		if err := db.sql.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_list(?)`, table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Fatalf("%s has no foreign keys", table)
		}
	}
	rows, err := db.sql.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("migration left a foreign-key violation")
	}
	// Reopening is idempotent and does not duplicate columns or tables.
	if _, err := db.sql.Exec(`SELECT 1`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.GetZMFSpec("legacy-task"); err != nil {
		t.Fatalf("second open lost legacy row: %v", err)
	}
}

func TestV2SlotCandidateMigrationPreservesRowsAndAllowsPending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-candidate.db")
	raw, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(zmfSeriesSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(zmfV2SchemaStatements[0]); err != nil {
		t.Fatal(err)
	}
	now := Now()
	for _, statement := range []string{
		`INSERT INTO runs(id,created_at,updated_at,mode,status) VALUES('run',?,?,'single','done')`,
		`INSERT INTO images(id,run_id,idx,status,created_at,updated_at) VALUES('image','run',0,'done',?,?)`,
		`INSERT INTO images(id,run_id,idx,status,created_at,updated_at) VALUES('image-2','run',1,'done',?,?)`,
		`INSERT INTO zmf_series(series_id,created_at,updated_at) VALUES('series',?,?)`,
		`INSERT INTO zmf_shot_slot(slot_id,series_id,slot_no,role,camera_move,created_at,updated_at) VALUES('slot','series',1,'主镜','固定',?,?)`,
	} {
		if _, err := raw.Exec(statement, now, now); err != nil {
			t.Fatal(err)
		}
	}
	oldSchema := strings.Replace(zmfSlotCandidateTableSchema,
		"verdict TEXT NOT NULL DEFAULT '' CHECK (verdict IN ('','selected','backup','rejected','null'))",
		"verdict TEXT NOT NULL CHECK (verdict IN ('selected','backup','rejected','null'))", 1)
	if _, err := raw.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO zmf_slot_candidate(candidate_id,slot_id,image_id,verdict,rank,created_at,updated_at) VALUES('old','slot','image','selected',2,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var verdict string
	var rank, triage int
	if err := db.sql.QueryRow(`SELECT verdict,rank,triage_pass FROM zmf_slot_candidate WHERE candidate_id='old'`).Scan(&verdict, &rank, &triage); err != nil {
		t.Fatal(err)
	}
	if verdict != "selected" || rank != 2 || triage != 0 {
		t.Fatalf("legacy candidate changed: %q %d %d", verdict, rank, triage)
	}
	if _, err := db.sql.Exec(`INSERT INTO zmf_slot_candidate(candidate_id,slot_id,image_id,created_at,updated_at) VALUES('pending','slot','image-2',?,?)`, now, now); err != nil {
		t.Fatalf("pending candidate rejected after migration: %v", err)
	}
	if err := db.sql.QueryRow(`SELECT verdict FROM zmf_slot_candidate WHERE candidate_id='pending'`).Scan(&verdict); err != nil || verdict != "" {
		t.Fatalf("new pending verdict = %q, %v", verdict, err)
	}
}

func TestV2SignatureLimitIsPerSlot(t *testing.T) {
	db := openV2TestDB(t)
	if err := db.InsertRun(&Run{ID: "run", Mode: "single", Status: "done"}, nil); err != nil {
		t.Fatal(err)
	}
	now := Now()
	if _, err := db.sql.Exec(`INSERT INTO zmf_series(series_id,created_at,updated_at) VALUES('series',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 15; i++ {
		id := fmt.Sprintf("slot-%02d", i)
		if _, err := db.sql.Exec(`INSERT INTO zmf_shot_slot(slot_id,series_id,slot_no,role,camera_move,created_at,updated_at) VALUES(?,'series',?,'主镜','缓推',?,?)`, id, i, now, now); err != nil {
			t.Fatal(err)
		}
		if err := db.PutZMFSpecV2(ZMFSpecV2{ZMFSpec: ZMFSpec{TaskID: "task-" + id, RunID: "run", SemanticSignature: "same-signature"}, SeriesID: v2String("series"), SlotID: v2String(id)}); err != nil {
			t.Fatalf("same signature in different slot %s rejected: %v", id, err)
		}
	}
	if err := db.PutZMFSpecV2(ZMFSpecV2{ZMFSpec: ZMFSpec{TaskID: "slot-01-second", RunID: "run", SemanticSignature: "same-signature"}, SeriesID: v2String("series"), SlotID: v2String("slot-01")}); err != nil {
		t.Fatalf("second candidate in slot rejected: %v", err)
	}
	err := db.PutZMFSpecV2(ZMFSpecV2{ZMFSpec: ZMFSpec{TaskID: "slot-01-third", RunID: "run", SemanticSignature: "same-signature"}, SeriesID: v2String("series"), SlotID: v2String("slot-01")})
	if !errors.Is(err, ErrDuplicateZMFSignature) {
		t.Fatalf("third same-slot signature error = %v", err)
	}
	if err := db.PutZMFSpecV2(ZMFSpecV2{ZMFSpec: ZMFSpec{TaskID: "slot-02-second", RunID: "run", SemanticSignature: "same-signature"}, SeriesID: v2String("series"), SlotID: v2String("slot-02")}); err != nil {
		t.Fatal(err)
	}
	err = db.PutZMFSpecV2(ZMFSpecV2{ZMFSpec: ZMFSpec{TaskID: "task-slot-03", RunID: "run", SemanticSignature: "same-signature"}, SeriesID: v2String("series"), SlotID: v2String("slot-02")})
	if !errors.Is(err, ErrDuplicateZMFSignature) {
		t.Fatalf("update escaping slot limit error = %v", err)
	}
	still, err := db.GetZMFSpecV2("task-slot-03")
	if err != nil || still.SlotID == nil || *still.SlotID != "slot-03" {
		t.Fatalf("failed update changed slot: %+v, %v", still, err)
	}
}

func TestV2NullVerdictAndForeignKeys(t *testing.T) {
	db := openV2TestDB(t)
	if err := db.InsertRun(&Run{ID: "run", Mode: "single"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpecV2(ZMFSpecV2{ZMFSpec: ZMFSpec{TaskID: "null-task", RunID: "run", Verdict: "null"}, Scope: "experiment"}); err != nil {
		t.Fatalf("null verdict rejected: %v", err)
	}
	spec, err := db.GetZMFSpecV2("null-task")
	if err != nil || spec.Verdict != "null" || spec.RejectReason != "" {
		t.Fatalf("null verdict was rewritten: %+v, %v", spec, err)
	}
	if _, err := db.sql.Exec(`INSERT INTO zmf_slot_candidate(candidate_id,slot_id,image_id,verdict,created_at,updated_at) VALUES('bad','missing','missing','selected',?,?)`, Now(), Now()); err == nil {
		t.Fatal("candidate with missing slot/image passed foreign keys")
	}
	if _, err := db.sql.Exec(`INSERT INTO zmf_night_run(run_id,plan_id,status,created_at,updated_at) VALUES('bad','missing','planned',?,?)`, Now(), Now()); err == nil {
		t.Fatal("night run with missing plan passed foreign keys")
	}
}

func TestNightRunTransitionDoesNotAssembleSlot(t *testing.T) {
	db := openV2TestDB(t)
	now := Now()
	if _, err := db.sql.Exec(`INSERT INTO zmf_series(series_id,created_at,updated_at) VALUES('s',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.Exec(`INSERT INTO zmf_shot_slot(slot_id,series_id,slot_no,role,camera_move,created_at,updated_at) VALUES('slot','s',1,'开场钩子','缓推',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.Exec(`INSERT INTO zmf_night_plan(plan_id,batch_id,created_at,updated_at) VALUES('plan','batch',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.Exec(`INSERT INTO zmf_night_run(run_id,plan_id,series_id,slot_id,status,created_at,updated_at) VALUES('night','plan','s','slot','planned',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := db.TransitionNightRun("night", "submitting", "", ""); err == nil {
		t.Fatal("planned -> submitting should be rejected")
	}
	for _, target := range []string{"compiled", "submitting", "unknown", "succeeded"} {
		if err := db.TransitionNightRun("night", target, "remote-1", ""); err != nil {
			t.Fatalf("transition to %s: %v", target, err)
		}
	}
	var decision, primary string
	if err := db.sql.QueryRow(`SELECT decision, COALESCE(primary_image_id,'') FROM zmf_shot_slot WHERE slot_id='slot'`).Scan(&decision, &primary); err != nil {
		t.Fatal(err)
	}
	if decision != "" || primary != "" {
		t.Fatalf("night success auto-assembled slot: %q %q", decision, primary)
	}
	if err := db.TransitionNightRun("night", "running", "", ""); err == nil {
		t.Fatal("terminal night run should not transition to running")
	}
}

func TestAcceptanceImportIsAtomicIdempotentAndImmutable(t *testing.T) {
	db := openV2TestDB(t)
	rows := []AcceptanceSample{
		{ID: "1", RunID: "r1", Plan: "X1", Verdict: "selected", ImageSHA256: strings.Repeat("1", 64), PromptSHA256: strings.Repeat("a", 64), Width: 100, Height: 100},
		{ID: "2", RunID: "r2", Plan: "X1", Verdict: "backup", ImageSHA256: strings.Repeat("2", 64), PromptSHA256: strings.Repeat("a", 64), Width: 100, Height: 100},
		{ID: "3", RunID: "r3", Plan: "X1", Verdict: "rejected", ImageSHA256: strings.Repeat("3", 64), PromptSHA256: strings.Repeat("a", 64), Width: 100, Height: 100},
		{ID: "4", RunID: "r4", Plan: "X1", Verdict: "null", ImageSHA256: strings.Repeat("4", 64), PromptSHA256: strings.Repeat("a", 64), Width: 100, Height: 100},
	}
	first, err := db.ImportAcceptanceBatch("test", rows)
	if err != nil || first.Inserted != 4 || first.Summary.Total != 4 || first.Summary.Rated != 3 || first.PreviewOnly != 4 || first.MissingPreview != 4 {
		t.Fatalf("first import = %+v, %v", first, err)
	}
	second, err := db.ImportAcceptanceBatch("test", rows)
	if err != nil || second.Inserted != 0 || second.Existing != 4 || second.Summary.Total != 4 {
		t.Fatalf("second import = %+v, %v", second, err)
	}
	rejected, err := db.GetZMFSpecV2("test:3")
	if err != nil || rejected.Verdict != "rejected" || rejected.RejectReason != "" || rejected.SlotID != nil || rejected.SeriesID != nil || rejected.Scope != "experiment" || rejected.BatchID != "test" || !rejected.Imported {
		t.Fatalf("rejected source row was annotated or assembled: %+v, %v", rejected, err)
	}
	nullEvidence, err := db.GetZMFEvidenceV2("test:4", "acceptance_test")
	if err != nil || nullEvidence.NullNote != "" || nullEvidence.BatchReason != "" || nullEvidence.TriagePass {
		t.Fatalf("null evidence was annotated: %+v, %v", nullEvidence, err)
	}
	if _, err := db.sql.Exec(`UPDATE zmf_spec SET verdict='selected' WHERE task_id='test:4'`); err == nil {
		t.Fatal("imported spec update succeeded")
	}
	if _, err := db.sql.Exec(`DELETE FROM zmf_evidence WHERE task_id='test:4'`); err == nil {
		t.Fatal("imported evidence delete succeeded")
	}
	if _, err := db.sql.Exec(`UPDATE runs SET title='changed' WHERE id='test:run:r4'`); err == nil {
		t.Fatal("imported run update succeeded")
	}
	if _, err := db.sql.Exec(`UPDATE images SET width=1 WHERE id='test:image:4'`); err == nil {
		t.Fatal("imported image update succeeded")
	}
	before, _ := db.ZMFBatchReport("test")
	bad := append([]AcceptanceSample(nil), rows...)
	bad = append(bad, AcceptanceSample{ID: "1", RunID: "other", Plan: "X1", Verdict: "null", ImageSHA256: strings.Repeat("5", 64), PromptSHA256: "p"})
	if _, err := db.ImportAcceptanceBatch("atomic", bad[:1]); err != nil {
		t.Fatalf("setup atomic batch: %v", err)
	}
	bad = bad[:2]
	bad[1].ID = "collision"
	bad[1].RunID = "r1" // collides with the run inserted by bad[0]
	if _, err := db.ImportAcceptanceBatch("atomic", bad); err == nil {
		t.Fatal("expected atomic import collision")
	}
	after, _ := db.ZMFBatchReport("atomic")
	if after.Total != 1 || after.Plans["X1"].Selected != 1 {
		t.Fatalf("failed transaction left partial rows: %+v", after)
	}
	unchanged, _ := db.ZMFBatchReport("test")
	if unchanged.Total != before.Total {
		t.Fatal("failed transaction changed another batch")
	}
}
