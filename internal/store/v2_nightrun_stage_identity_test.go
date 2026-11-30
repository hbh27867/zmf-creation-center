package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
)

func TestNightRunGroupAllowsSharedImageIDAcrossStages(t *testing.T) {
	repo, db, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := nightRunTestPlan()
	plan.Budget = 1
	plan.Items = plan.Items[:1]
	plan.Items[0].Quota = 1
	plan.QuotaUnit = nightrun.QuotaUnitGroup
	plan = startNightRunTestPlan(t, repo, plan)
	item := runningNightRunTestItem(t, repo, plan, "item-1", "task-group")
	moss := nightRunTestResult(item, "run-group", "shared-image")
	moss.Pass = nightrun.MOSSBasePass
	moss.GroupIndex = 1
	krea := nightRunTestResult(item, "run-group", "shared-image")
	krea.Pass = nightrun.Krea2RefinePass
	krea.GroupIndex = 1
	krea.Path = "output/krea2.png"
	krea.SHA256 = "different-stage-hash"
	krea.Width, krea.Height = 2064, 1152
	request := nightRunCompletionRequest(item, moss, krea)
	if err := repo.CompleteItem(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckResult(ctx, item.ID); err != nil {
		t.Fatalf("CheckResult rejected shared-image group: %v", err)
	}
	for table, want := range map[string]int{
		"zmf_v2_night_image": 2, "zmf_v2_night_evidence": 2,
		"zmf_v2_night_candidate": 1, "zmf_v2_night_group": 1,
	} {
		var got int
		if err := db.sql.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&got); err != nil || got != want {
			t.Fatalf("%s count = %d, %v; want %d", table, got, err, want)
		}
	}
	var candidatePass, candidatePath string
	if err := db.sql.QueryRow(`SELECT c.pass_name,e.path FROM zmf_v2_night_candidate c JOIN zmf_v2_night_evidence e ON e.item_id=c.item_id AND e.image_id=c.image_id AND e.pass_name=c.pass_name WHERE c.item_id=?`, item.ID).Scan(&candidatePass, &candidatePath); err != nil {
		t.Fatal(err)
	}
	if candidatePass != nightrun.Krea2RefinePass || candidatePath != krea.Path {
		t.Fatalf("candidate stage = %q, path = %q", candidatePass, candidatePath)
	}
}

func TestNightRunGroupRejectsDuplicateStage(t *testing.T) {
	repo, _, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := nightRunTestPlan()
	plan.Budget = 1
	plan.Items = plan.Items[:1]
	plan.Items[0].Quota = 1
	plan.QuotaUnit = nightrun.QuotaUnitGroup
	plan = startNightRunTestPlan(t, repo, plan)
	item := runningNightRunTestItem(t, repo, plan, "item-1", "task-group")
	moss := nightRunTestResult(item, "run-group", "shared-image")
	moss.Pass = nightrun.MOSSBasePass
	moss.GroupIndex = 1
	duplicate := moss
	duplicate.Path = "output/duplicate.png"
	if err := repo.CompleteItem(ctx, nightRunCompletionRequest(item, moss, duplicate)); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("duplicate group stage error = %v", err)
	}
	stored, err := repo.GetItem(ctx, item.ID)
	if err != nil || stored.State != nightrun.Running {
		t.Fatalf("duplicate stage changed item: %+v, %v", stored, err)
	}
}

func TestNightRunStageIdentityMigrationPreservesLegacyResult(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy-night.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`PRAGMA foreign_keys=ON`,
		`CREATE TABLE zmf_v2_night_item (item_id TEXT PRIMARY KEY)`,
		`CREATE TABLE zmf_v2_night_plan (plan_id TEXT PRIMARY KEY)`,
		`CREATE TABLE zmf_v2_night_run (run_id TEXT PRIMARY KEY)`,
		`CREATE TABLE zmf_v2_night_spec (task_id TEXT PRIMARY KEY)`,
		`CREATE TABLE zmf_v2_night_image (
		  image_id TEXT PRIMARY KEY,item_id TEXT NOT NULL,run_id TEXT NOT NULL,pass_name TEXT NOT NULL DEFAULT '',
		  group_id TEXT NOT NULL DEFAULT '',group_index INTEGER NOT NULL DEFAULT 0,sha256 TEXT NOT NULL DEFAULT '',
		  path TEXT NOT NULL DEFAULT '',thumb TEXT NOT NULL DEFAULT '',width INTEGER NOT NULL DEFAULT 0,
		  height INTEGER NOT NULL DEFAULT 0,created_at TEXT NOT NULL,UNIQUE(run_id,image_id))`,
		`CREATE TABLE zmf_v2_night_evidence (
		  evidence_id INTEGER PRIMARY KEY AUTOINCREMENT,item_id TEXT NOT NULL,image_id TEXT NOT NULL,task_id TEXT NOT NULL,
		  pass_name TEXT NOT NULL DEFAULT '',sha256 TEXT NOT NULL DEFAULT '',width INTEGER NOT NULL DEFAULT 0,
		  height INTEGER NOT NULL DEFAULT 0,path TEXT NOT NULL DEFAULT '',thumb TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,
		  UNIQUE(item_id,image_id))`,
		`CREATE TABLE zmf_v2_night_candidate (
		  candidate_id TEXT PRIMARY KEY,item_id TEXT NOT NULL,plan_id TEXT NOT NULL,series_id TEXT NOT NULL,slot_id TEXT NOT NULL,
		  run_id TEXT NOT NULL,image_id TEXT NOT NULL,group_id TEXT NOT NULL DEFAULT '',task_id TEXT NOT NULL,
		  kind TEXT NOT NULL,selected INTEGER NOT NULL,human_verdict TEXT NOT NULL,source_batch TEXT NOT NULL,created_at TEXT NOT NULL,
		  UNIQUE(item_id,image_id))`,
		`INSERT INTO zmf_v2_night_item VALUES ('item-1')`,
		`INSERT INTO zmf_v2_night_plan VALUES ('plan-1')`,
		`INSERT INTO zmf_v2_night_run VALUES ('run-1')`,
		`INSERT INTO zmf_v2_night_spec VALUES ('task-1')`,
		`INSERT INTO zmf_v2_night_image VALUES ('image-1','item-1','run-1','base','',0,'sha','legacy.png','legacy.jpg',1024,768,'now')`,
		`INSERT INTO zmf_v2_night_evidence(item_id,image_id,task_id,pass_name,sha256,width,height,path,thumb,created_at) VALUES ('item-1','image-1','task-1','base','sha',1024,768,'legacy.png','legacy.jpg','now')`,
		`INSERT INTO zmf_v2_night_candidate VALUES ('candidate-1','item-1','plan-1','series-1','slot-1','run-1','image-1','','task-1','candidate',0,'','','now')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := migrateNightRunStageIdentity(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var path, pass string
	if err := db.QueryRow(`SELECT e.path,c.pass_name FROM zmf_v2_night_evidence e JOIN zmf_v2_night_candidate c ON c.item_id=e.item_id AND c.image_id=e.image_id AND c.pass_name=e.pass_name`).Scan(&path, &pass); err != nil {
		t.Fatal(err)
	}
	if path != "legacy.png" || pass != "base" {
		t.Fatalf("migrated result = %q, %q", path, pass)
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("stage identity migration left a foreign-key mismatch")
	}
}
