package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"modernc.org/sqlite"
)

func openNightRunRepositoryFixture(t *testing.T) (*NightRunRepository, *DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nightrun.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewNightRunRepository(db)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return repo, db, path
}

func nightRunTestPlan() nightrun.Plan {
	now := time.Date(2026, 11, 4, 12, 0, 0, 123456789, time.UTC)
	request := func(theme string) nightrun.GenerateRequest {
		return nightrun.GenerateRequest{Items: []map[string]any{{"theme_id": theme}}, Seed: 42, ModelRef: "local:comfyui"}
	}
	return nightrun.Plan{
		ID: "plan-1", Revision: 1, Status: nightrun.PlanPlanned, Budget: 3,
		WorkflowSHA256: strings.Repeat("b", 64), OutputDir: "output",
		CreatedAt: now, UpdatedAt: now, LastProgressAt: now,
		Items: []nightrun.Item{
			{ID: "item-1", PlanID: "plan-1", Version: 1, SeriesID: "series-a", SlotID: "slot-a", DecisionID: "decision-a", Quota: 2, Seed: 42,
				SpecHash: strings.Repeat("a", 64), GenerateRequest: request("theme-a"), State: nightrun.Planned, CreatedAt: now, UpdatedAt: now},
			{ID: "item-2", PlanID: "plan-1", Version: 1, SeriesID: "series-b", SlotID: "slot-b", DecisionID: "decision-b", Quota: 1, Seed: 43,
				SpecHash: strings.Repeat("c", 64), GenerateRequest: request("theme-b"), State: nightrun.Planned, CreatedAt: now, UpdatedAt: now},
		},
	}
}

func freezeNightRunTestPlan(t *testing.T, repo *NightRunRepository, plan nightrun.Plan) nightrun.Plan {
	t.Helper()
	plan.Revision++
	now := plan.UpdatedAt.Add(time.Second)
	plan.Status, plan.FrozenAt, plan.UpdatedAt = nightrun.PlanFrozen, &now, now
	if err := repo.SavePlan(context.Background(), plan, plan.Revision-1); err != nil {
		t.Fatal(err)
	}
	return plan
}

func startNightRunTestPlan(t *testing.T, repo *NightRunRepository, plan nightrun.Plan) nightrun.Plan {
	t.Helper()
	if err := repo.CreatePlan(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	plan = freezeNightRunTestPlan(t, repo, plan)
	plan.Revision++
	now := plan.UpdatedAt.Add(time.Second)
	plan.Status, plan.StartedAt, plan.UpdatedAt = nightrun.PlanRunning, &now, now
	if err := repo.SavePlan(context.Background(), plan, plan.Revision-1); err != nil {
		t.Fatal(err)
	}
	return plan
}

func advanceNightRunTestItem(t *testing.T, repo *NightRunRepository, item nightrun.Item, state nightrun.State, requestID, taskID string) nightrun.Item {
	t.Helper()
	old := item.Version
	item.Version++
	item.State = state
	if requestID != "" {
		item.RequestID = requestID
	}
	if taskID != "" {
		item.TaskID = taskID
	}
	item.UpdatedAt = item.UpdatedAt.Add(time.Second)
	if err := repo.SaveItem(context.Background(), item, old); err != nil {
		t.Fatal(err)
	}
	return item
}

func runningNightRunTestItem(t *testing.T, repo *NightRunRepository, plan nightrun.Plan, itemID, taskID string) nightrun.Item {
	t.Helper()
	item, err := repo.GetItem(context.Background(), itemID)
	if err != nil {
		t.Fatal(err)
	}
	item = advanceNightRunTestItem(t, repo, item, nightrun.Compiled, "", "")
	item = advanceNightRunTestItem(t, repo, item, nightrun.Submitting, "request-"+itemID, "")
	item = advanceNightRunTestItem(t, repo, item, nightrun.Submitted, "", taskID)
	item = advanceNightRunTestItem(t, repo, item, nightrun.Running, "", "")
	return item
}

func nightRunCompletionRequest(item nightrun.Item, results ...nightrun.Result) nightrun.CompleteItemRequest {
	return nightrun.CompleteItemRequest{
		ItemID: item.ID, ExpectedVersion: item.Version, TaskID: item.TaskID, Results: results,
		Event: nightrun.Event{
			Timestamp: item.UpdatedAt.Add(time.Second), PlanID: item.PlanID, ItemID: item.ID,
			SeriesID: item.SeriesID, SlotID: item.SlotID, Stage: "query", Status: string(nightrun.Succeeded),
			Attempt: item.SubmitAttempts, TaskID: item.TaskID, RequestID: item.RequestID, SpecHash: item.SpecHash,
		},
	}
}

func nightRunTestResult(item nightrun.Item, runID, imageID string) nightrun.Result {
	return nightrun.Result{RunID: runID, ImageID: imageID, SpecTaskID: item.TaskID, Pass: "base", SHA256: strings.Repeat("d", 64),
		Path: "output/" + imageID + ".png", Thumb: "output/" + imageID + "-thumb.png", Width: 1024, Height: 768}
}

func TestNightRunRepositoryPlanCASAndFrozenDefinitions(t *testing.T) {
	repo, db, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := nightRunTestPlan()
	if _, err := NewNightRunRepository(db); err != nil {
		t.Fatalf("schema migration is not idempotent: %v", err)
	}
	foreignKeys, err := db.sql.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if foreignKeys.Next() {
		foreignKeys.Close()
		t.Fatal("night-run schema left a foreign-key mismatch")
	}
	if err := foreignKeys.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreatePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreatePlan(ctx, plan); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("duplicate plan error = %v", err)
	}
	collision := plan
	collision.ID = "plan-collision"
	collision.Items = []nightrun.Item{plan.Items[0]}
	collision.Items[0].PlanID = collision.ID
	if err := repo.CreatePlan(ctx, collision); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("duplicate item error = %v", err)
	}
	if _, err := repo.GetPlan(ctx, collision.ID); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("failed CreatePlan left a partial plan: %v", err)
	}

	loaded, err := repo.GetPlan(ctx, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Revision != 1 || len(loaded.Items) != 2 || loaded.Items[0].GenerateRequest.Items[0]["theme_id"] != "theme-a" {
		t.Fatalf("plan did not round trip: %+v", loaded)
	}
	plans, err := repo.ListPlans(ctx)
	if err != nil || len(plans) != 1 || len(plans[0].Items) != 2 {
		t.Fatalf("ListPlans = %+v, %v", plans, err)
	}
	if _, err := repo.GetPlan(ctx, "missing"); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("missing plan error = %v", err)
	}
	if _, err := repo.GetItem(ctx, "missing"); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("missing item error = %v", err)
	}

	stale := loaded
	stale.Revision = 2
	stale.Status = nightrun.PlanFrozen
	if err := repo.SavePlan(ctx, stale, 99); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("stale plan CAS error = %v", err)
	}
	jump := loaded
	jump.Revision = 2
	jump.Status, jump.StartedAt = nightrun.PlanRunning, &jump.UpdatedAt
	if err := repo.SavePlan(ctx, jump, 1); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("planned-to-running transition bypassed freeze: %v", err)
	}
	loaded.Revision++
	loaded.Budget = 4
	loaded.Items[0].Quota = 3
	loaded.Items[0].SlotID = "slot-a-edited"
	loaded.UpdatedAt = loaded.UpdatedAt.Add(time.Second)
	if err := repo.SavePlan(ctx, loaded, 1); err != nil {
		t.Fatalf("planned definition update failed: %v", err)
	}
	loaded, err = repo.GetPlan(ctx, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Budget != 4 || loaded.Items[0].Quota != 3 || loaded.Items[0].SlotID != "slot-a-edited" {
		t.Fatalf("planned definition update was not persisted: %+v", loaded)
	}
	loaded = freezeNightRunTestPlan(t, repo, loaded)
	frozen, err := repo.GetPlan(ctx, plan.ID)
	if err != nil {
		t.Fatal(err)
	}

	mutations := []struct {
		name   string
		mutate func(*nightrun.Plan)
	}{
		{"budget", func(p *nightrun.Plan) { p.Budget++ }},
		{"workflow", func(p *nightrun.Plan) { p.WorkflowSHA256 = strings.Repeat("e", 64) }},
		{"output", func(p *nightrun.Plan) { p.OutputDir = "other" }},
		{"item quota", func(p *nightrun.Plan) { p.Items[0].Quota++ }},
		{"item slot", func(p *nightrun.Plan) { p.Items[0].SlotID = "cross-slot" }},
		{"item spec", func(p *nightrun.Plan) { p.Items[0].SpecHash = strings.Repeat("f", 64) }},
		{"item removal", func(p *nightrun.Plan) { p.Items = p.Items[:1] }},
		{"unfreeze", func(p *nightrun.Plan) { p.Status = nightrun.PlanPlanned }},
	}
	for _, test := range mutations {
		t.Run(test.name, func(t *testing.T) {
			candidate := frozen
			candidate.Items = append([]nightrun.Item(nil), frozen.Items...)
			candidate.Revision++
			candidate.UpdatedAt = candidate.UpdatedAt.Add(time.Second)
			test.mutate(&candidate)
			if err := repo.SavePlan(ctx, candidate, frozen.Revision); !errors.Is(err, nightrun.ErrConflict) {
				t.Fatalf("frozen mutation error = %v", err)
			}
			still, err := repo.GetPlan(ctx, plan.ID)
			if err != nil || still.Revision != frozen.Revision || still.Budget != frozen.Budget || still.Items[0].SlotID != frozen.Items[0].SlotID {
				t.Fatalf("frozen mutation changed stored plan: %+v, %v", still, err)
			}
		})
	}

	metadata := frozen
	metadata.Revision++
	metadata.Status, metadata.PauseReason, metadata.UpdatedAt = nightrun.PlanPaused, "OPERATOR_PAUSE", metadata.UpdatedAt.Add(time.Second)
	if err := repo.SavePlan(ctx, metadata, frozen.Revision); err != nil {
		t.Fatalf("frozen metadata update failed: %v", err)
	}
	paused, err := repo.GetPlan(ctx, plan.ID)
	if err != nil || paused.Status != nightrun.PlanPaused || paused.PauseReason != "OPERATOR_PAUSE" || paused.Budget != frozen.Budget {
		t.Fatalf("metadata update = %+v, %v", paused, err)
	}
}

func TestNightRunRepositorySaveItemCASIdentityAndStateMachine(t *testing.T) {
	repo, _, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := startNightRunTestPlan(t, repo, nightRunTestPlan())
	item, err := repo.GetItem(ctx, "item-1")
	if err != nil {
		t.Fatal(err)
	}
	compiled := advanceNightRunTestItem(t, repo, item, nightrun.Compiled, "", "")
	stale := compiled
	stale.Version++
	stale.UpdatedAt = stale.UpdatedAt.Add(time.Second)
	if err := repo.SaveItem(ctx, stale, item.Version); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("stale item CAS error = %v", err)
	}
	illegal := compiled
	illegal.Version++
	illegal.State = nightrun.Running
	illegal.TaskID = "task-too-early"
	if err := repo.SaveItem(ctx, illegal, compiled.Version); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("illegal transition error = %v", err)
	}
	immutable := compiled
	immutable.Version++
	immutable.State = nightrun.Submitting
	immutable.RequestID = "request-item-1"
	immutable.Quota++
	if err := repo.SaveItem(ctx, immutable, compiled.Version); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("immutable item field error = %v", err)
	}

	item = advanceNightRunTestItem(t, repo, compiled, nightrun.Submitting, "request-item-1", "")
	item.SubmitAttempts = 2
	item = advanceNightRunTestItem(t, repo, item, nightrun.Submitting, "", "")
	item = advanceNightRunTestItem(t, repo, item, nightrun.Submitted, "", "task-1")
	changedTask := item
	changedTask.Version++
	changedTask.TaskID = "task-changed"
	if err := repo.SaveItem(ctx, changedTask, item.Version); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("task identity rewrite error = %v", err)
	}
	item = advanceNightRunTestItem(t, repo, item, nightrun.Running, "", "")
	missingSuccess := item
	missingSuccess.Version++
	missingSuccess.State = nightrun.Succeeded
	if err := repo.SaveItem(ctx, missingSuccess, item.Version); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("SaveItem bypassed CompleteItem: %v", err)
	}

	other, err := repo.GetItem(ctx, "item-2")
	if err != nil {
		t.Fatal(err)
	}
	other = advanceNightRunTestItem(t, repo, other, nightrun.Compiled, "", "")
	other = advanceNightRunTestItem(t, repo, other, nightrun.Submitting, "request-item-2", "")
	other.Version++
	other.State = nightrun.Submitted
	other.TaskID = "task-1"
	if err := repo.SaveItem(ctx, other, other.Version-1); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("duplicate remote task error = %v", err)
	}
	if err := repo.SaveItem(ctx, item, item.Version); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("missing item CAS error = %v", err)
	}
	_ = plan
}

func TestNightRunRepositoryCompleteItemGraphAndSafety(t *testing.T) {
	repo, db, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := startNightRunTestPlan(t, repo, nightRunTestPlan())
	item := runningNightRunTestItem(t, repo, plan, "item-1", "task-1")
	request := nightRunCompletionRequest(item,
		nightRunTestResult(item, "run-1", "image-1"),
		nightRunTestResult(item, "run-1", "image-2"),
	)
	if err := repo.CompleteItem(ctx, request); err != nil {
		t.Fatal(err)
	}
	succeeded, err := repo.GetItem(ctx, item.ID)
	if err != nil || succeeded.State != nightrun.Succeeded || succeeded.Version != item.Version+1 {
		t.Fatalf("completed item = %+v, %v", succeeded, err)
	}
	if err := repo.CheckResult(ctx, item.ID); err != nil {
		t.Fatalf("CheckResult rejected committed graph: %v", err)
	}
	count, err := repo.CandidateCount(ctx, item.ID)
	if err != nil || count != 2 {
		t.Fatalf("CandidateCount = %d, %v", count, err)
	}
	for table, want := range map[string]int{
		"zmf_v2_night_run": 1, "zmf_v2_night_spec": 1, "zmf_v2_night_image": 2,
		"zmf_v2_night_evidence": 2, "zmf_v2_night_candidate": 2,
	} {
		var got int
		if err := db.sql.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&got); err != nil || got != want {
			t.Fatalf("%s count = %d, %v; want %d", table, got, err, want)
		}
	}
	var kind, human, source string
	var selected int
	if err := db.sql.QueryRow(`SELECT kind,selected,human_verdict,source_batch FROM zmf_v2_night_candidate LIMIT 1`).Scan(&kind, &selected, &human, &source); err != nil ||
		kind != "candidate" || selected != 0 || human != "" || source != "" {
		t.Fatalf("candidate safety columns = %q/%d/%q/%q, %v", kind, selected, human, source, err)
	}
	for _, table := range []string{"runs", "images", "zmf_spec", "zmf_evidence", "zmf_slot_candidate", "zmf_night_run"} {
		var got int
		if err := db.sql.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&got); err != nil || got != 0 {
			t.Fatalf("night completion wrote legacy/human table %s: %d, %v", table, got, err)
		}
	}
	events, err := repo.Events(ctx, plan.ID, 0, 100)
	if err != nil || len(events) != 1 || events[0].Sequence != 1 || events[0].ItemID != item.ID {
		t.Fatalf("completion event = %+v, %v", events, err)
	}
	if err := repo.CompleteItem(ctx, request); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("completion replay error = %v", err)
	}
	count, _ = repo.CandidateCount(ctx, item.ID)
	if count != 2 {
		t.Fatalf("completion replay duplicated candidates: %d", count)
	}
	if err := repo.CheckResult(ctx, "missing"); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("CheckResult missing error = %v", err)
	}
	if _, err := repo.CandidateCount(ctx, "missing"); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("CandidateCount missing error = %v", err)
	}
}

func TestNightRunRepositoryCompleteItemRejectsInvalidResultsAtomically(t *testing.T) {
	repo, db, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := startNightRunTestPlan(t, repo, nightRunTestPlan())
	item := runningNightRunTestItem(t, repo, plan, "item-1", "task-1")
	valid := nightRunCompletionRequest(item, nightRunTestResult(item, "run-1", "image-1"))
	tests := []struct {
		name   string
		mutate func(*nightrun.CompleteItemRequest)
	}{
		{"task", func(r *nightrun.CompleteItemRequest) { r.TaskID = "other-task" }},
		{"result task", func(r *nightrun.CompleteItemRequest) { r.Results[0].SpecTaskID = "other-task" }},
		{"event plan", func(r *nightrun.CompleteItemRequest) { r.Event.PlanID = "other-plan" }},
		{"event slot", func(r *nightrun.CompleteItemRequest) { r.Event.SlotID = "other-slot" }},
		{"event series", func(r *nightrun.CompleteItemRequest) { r.Event.SeriesID = "other-series" }},
		{"event spec", func(r *nightrun.CompleteItemRequest) { r.Event.SpecHash = strings.Repeat("e", 64) }},
		{"event task", func(r *nightrun.CompleteItemRequest) { r.Event.TaskID = "other-task" }},
		{"version", func(r *nightrun.CompleteItemRequest) { r.ExpectedVersion++ }},
		{"quota", func(r *nightrun.CompleteItemRequest) {
			r.Results = append(r.Results, nightRunTestResult(item, "run-1", "image-2"), nightRunTestResult(item, "run-1", "image-3"))
		}},
		{"selected", func(r *nightrun.CompleteItemRequest) { r.Results[0].Pass = "selected" }},
		{"human", func(r *nightrun.CompleteItemRequest) { r.Results[0].Pass = "human" }},
		{"history path", func(r *nightrun.CompleteItemRequest) { r.Results[0].Path = "ledger/20261129/image.png" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := valid
			request.Results = append([]nightrun.Result(nil), valid.Results...)
			test.mutate(&request)
			if err := repo.CompleteItem(ctx, request); !errors.Is(err, nightrun.ErrConflict) {
				t.Fatalf("invalid completion error = %v", err)
			}
			stored, err := repo.GetItem(ctx, item.ID)
			if err != nil || stored.State != nightrun.Running || stored.Version != item.Version {
				t.Fatalf("invalid completion changed item: %+v, %v", stored, err)
			}
		})
	}
	var resultRows, eventRows int
	if err := db.sql.QueryRow(`SELECT (SELECT COUNT(*) FROM zmf_v2_night_candidate)+(SELECT COUNT(*) FROM zmf_v2_night_run)+(SELECT COUNT(*) FROM zmf_v2_night_spec)+(SELECT COUNT(*) FROM zmf_v2_night_image)+(SELECT COUNT(*) FROM zmf_v2_night_evidence)`).Scan(&resultRows); err != nil || resultRows != 0 {
		t.Fatalf("invalid completion left result rows: %d, %v", resultRows, err)
	}
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM zmf_v2_night_event`).Scan(&eventRows); err != nil || eventRows != 0 {
		t.Fatalf("invalid completion left events: %d, %v", eventRows, err)
	}

	if _, err := db.sql.Exec(`CREATE TRIGGER nightrun_test_fail_candidate BEFORE INSERT ON zmf_v2_night_candidate
	WHEN NEW.image_id='rollback-image' BEGIN SELECT RAISE(ABORT,'injected candidate failure'); END`); err != nil {
		t.Fatal(err)
	}
	rollback := nightRunCompletionRequest(item, nightRunTestResult(item, "run-rollback", "rollback-image"))
	if err := repo.CompleteItem(ctx, rollback); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("injected candidate failure error = %v", err)
	}
	stored, err := repo.GetItem(ctx, item.ID)
	if err != nil || stored.State != nightrun.Running || stored.Version != item.Version {
		t.Fatalf("rolled-back completion changed item: %+v, %v", stored, err)
	}
	if err := db.sql.QueryRow(`SELECT (SELECT COUNT(*) FROM zmf_v2_night_candidate)+(SELECT COUNT(*) FROM zmf_v2_night_run)+(SELECT COUNT(*) FROM zmf_v2_night_spec)+(SELECT COUNT(*) FROM zmf_v2_night_image)+(SELECT COUNT(*) FROM zmf_v2_night_evidence)`).Scan(&resultRows); err != nil || resultRows != 0 {
		t.Fatalf("rolled-back completion left result rows: %d, %v", resultRows, err)
	}
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM zmf_v2_night_event`).Scan(&eventRows); err != nil || eventRows != 0 {
		t.Fatalf("rolled-back completion left events: %d, %v", eventRows, err)
	}
	if _, err := db.sql.Exec(`DROP TRIGGER nightrun_test_fail_candidate`); err != nil {
		t.Fatal(err)
	}
	if err := repo.CompleteItem(ctx, valid); err != nil {
		t.Fatalf("valid completion after rollback failed: %v", err)
	}

	other := runningNightRunTestItem(t, repo, plan, "item-2", "task-2")
	crossRun := nightRunCompletionRequest(other, nightRunTestResult(other, "run-1", "image-other"))
	if err := repo.CompleteItem(ctx, crossRun); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("cross-item run reuse error = %v", err)
	}
	crossImage := nightRunCompletionRequest(other, nightRunTestResult(other, "run-other", "image-1"))
	if err := repo.CompleteItem(ctx, crossImage); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("cross-item image reuse error = %v", err)
	}
}

func TestNightRunRepositoryEventsAreMonotonicAndBoundToIdentity(t *testing.T) {
	repo, _, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := nightRunTestPlan()
	if err := repo.CreatePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	const attempts = 24
	start := make(chan struct{})
	results := make(chan nightrun.Event, attempts)
	errs := make(chan error, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			event, err := repo.AppendEvent(ctx, nightrun.Event{Sequence: 999999, Timestamp: time.Now().UTC(), PlanID: plan.ID,
				Stage: "test", Status: "ok", Message: fmt.Sprintf("event-%d", i)})
			if err != nil {
				errs <- err
				return
			}
			results <- event
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var appended []nightrun.Event
	for event := range results {
		if event.Sequence == 999999 {
			t.Fatal("caller-supplied event sequence was trusted")
		}
		appended = append(appended, event)
	}
	sort.Slice(appended, func(i, j int) bool { return appended[i].Sequence < appended[j].Sequence })
	for i, event := range appended {
		if event.Sequence != int64(i+1) {
			t.Fatalf("event sequences are not monotonic: %+v", appended)
		}
	}
	events, err := repo.Events(ctx, plan.ID, 0, 1000)
	if err != nil || len(events) != attempts {
		t.Fatalf("Events = %d, %v", len(events), err)
	}
	page, err := repo.Events(ctx, plan.ID, 10, 5)
	if err != nil || len(page) != 5 || page[0].Sequence != 11 || page[4].Sequence != 15 {
		t.Fatalf("paged Events = %+v, %v", page, err)
	}
	if _, err := repo.Events(ctx, "missing", 0, 10); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("missing plan events error = %v", err)
	}
	if _, err := repo.AppendEvent(ctx, nightrun.Event{PlanID: plan.ID, ItemID: "missing", Stage: "test"}); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("missing event item error = %v", err)
	}
	if _, err := repo.AppendEvent(ctx, nightrun.Event{PlanID: plan.ID, ItemID: "item-1", SeriesID: "series-b", SlotID: "slot-b", Stage: "test"}); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("cross-slot event error = %v", err)
	}
}

func TestNightRunRepositoryLocksHeartbeatsAndBusyMapping(t *testing.T) {
	repo, db, path := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := nightRunTestPlan()
	if err := repo.CreatePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	lock := nightrun.Lock{Scope: "nightrun:test", Owner: "owner-a", ExpiresAt: time.Now().Add(time.Hour)}
	if err := repo.AcquireLock(ctx, lock); err != nil {
		t.Fatal(err)
	}
	other := lock
	other.Owner = "owner-b"
	if err := repo.AcquireLock(ctx, other); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("foreign lock owner error = %v", err)
	}
	if err := repo.ReleaseLock(ctx, other); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("foreign lock release error = %v", err)
	}
	renewed := lock
	renewed.ExpiresAt = renewed.ExpiresAt.Add(time.Hour)
	if err := repo.AcquireLock(ctx, renewed); err != nil {
		t.Fatalf("owner lock renewal failed: %v", err)
	}
	if _, err := db.sql.Exec(`UPDATE zmf_v2_night_lock SET expires_at=? WHERE scope=?`, time.Now().Add(-time.Second).UnixNano(), lock.Scope); err != nil {
		t.Fatal(err)
	}
	if err := repo.AcquireLock(ctx, other); err != nil {
		t.Fatalf("expired lock was not reclaimed: %v", err)
	}
	if err := repo.ReleaseLock(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReleaseLock(ctx, other); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("missing lock release error = %v", err)
	}

	heartbeat := nightrun.Heartbeat{PlanID: plan.ID, Status: nightrun.PlanRunning, LastHeartbeatAt: time.Now().UTC(),
		PlannedCount: 2, ActiveSlotCount: 2, QueueDepth: 1, DiskFreeBytes: 6 * 1024 * 1024 * 1024,
		ComfyUIHealthy: true, EstimatedRemainingMinutes: 2.5, Diagnostic: "healthy"}
	if err := repo.SaveHeartbeat(ctx, heartbeat); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.GetPlan(ctx, plan.ID)
	if err != nil || loaded.LastHeartbeatAt == nil || !loaded.LastHeartbeatAt.Equal(heartbeat.LastHeartbeatAt) || loaded.Status != nightrun.PlanPlanned {
		t.Fatalf("heartbeat plan projection = %+v, %v", loaded, err)
	}
	var status string
	var healthy, stale int
	var estimate float64
	if err := db.sql.QueryRow(`SELECT status,comfyui_healthy,stale,estimated_remaining_minutes FROM zmf_v2_night_heartbeat WHERE plan_id=?`, plan.ID).
		Scan(&status, &healthy, &stale, &estimate); err != nil || status != string(nightrun.PlanRunning) || healthy != 1 || stale != 0 || estimate != 2.5 {
		t.Fatalf("heartbeat row = %q/%d/%d/%v, %v", status, healthy, stale, estimate, err)
	}
	heartbeat.Status, heartbeat.LastHeartbeatAt = nightrun.PlanPaused, heartbeat.LastHeartbeatAt.Add(time.Minute)
	if err := repo.SaveHeartbeat(ctx, heartbeat); err != nil {
		t.Fatalf("heartbeat upsert failed: %v", err)
	}
	if err := repo.SaveHeartbeat(ctx, nightrun.Heartbeat{PlanID: "missing", Status: nightrun.PlanRunning}); !errors.Is(err, nightrun.ErrNotFound) {
		t.Fatalf("missing heartbeat plan error = %v", err)
	}

	db.sql.SetMaxOpenConns(1)
	if _, err := db.sql.Exec(`PRAGMA busy_timeout=0`); err != nil {
		t.Fatal(err)
	}
	holder, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	holder.SetMaxOpenConns(1)
	tx, err := holder.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE zmf_v2_night_lock SET owner=owner WHERE scope='nightrun:test'`); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	busyLock := nightrun.Lock{Scope: "nightrun:busy", Owner: "owner", ExpiresAt: time.Now().Add(time.Hour)}
	busyErr := repo.AcquireLock(ctx, busyLock)
	_ = tx.Rollback()
	if !errors.Is(busyErr, nightrun.ErrBusy) {
		t.Fatalf("busy error = %v", busyErr)
	}
	var sqliteErr *sqlite.Error
	if !errors.As(busyErr, &sqliteErr) || sqliteErr.Code()&0xff != 5 && sqliteErr.Code()&0xff != 6 {
		t.Fatalf("busy error lost SQLite diagnostics: %v", busyErr)
	}
	if _, err := db.sql.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		t.Fatal(err)
	}
	db.sql.SetMaxOpenConns(4)
}

func TestNightRunRepositoryPersistsAcrossReopen(t *testing.T) {
	repo, db, path := openNightRunRepositoryFixture(t)
	plan := startNightRunTestPlan(t, repo, nightRunTestPlan())
	item := runningNightRunTestItem(t, repo, plan, "item-1", "task-1")
	if err := repo.CompleteItem(context.Background(), nightRunCompletionRequest(item, nightRunTestResult(item, "run-1", "image-1"))); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	repo, err = NewNightRunRepository(reopened)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.GetPlan(context.Background(), plan.ID)
	if err != nil || loaded.Status != nightrun.PlanRunning || loaded.Items[0].State != nightrun.Succeeded {
		t.Fatalf("reopened plan = %+v, %v", loaded, err)
	}
	if err := repo.CheckResult(context.Background(), item.ID); err != nil {
		t.Fatalf("reopened result graph is invalid: %v", err)
	}
	count, err := repo.CandidateCount(context.Background(), item.ID)
	if err != nil || count != 1 {
		t.Fatalf("reopened candidate count = %d, %v", count, err)
	}
}

type nightRunNoExecutor struct{}

func (nightRunNoExecutor) Submit(context.Context, nightrun.SubmitRequest) (nightrun.SubmitResult, error) {
	return nightrun.SubmitResult{}, errors.New("unexpected generation")
}
func (nightRunNoExecutor) Query(context.Context, string) (nightrun.Observation, error) {
	return nightrun.Observation{}, errors.New("unexpected query")
}
func (nightRunNoExecutor) Reconcile(context.Context, string, string) (nightrun.Observation, error) {
	return nightrun.Observation{}, errors.New("unexpected reconcile")
}

func TestNightRunRepositoryServicePlanLifecycleWithoutGeneration(t *testing.T) {
	repo, _, _ := openNightRunRepositoryFixture(t)
	service, err := nightrun.New(repo, nightRunNoExecutor{}, nightrun.Config{DisableWatchdog: true, DisableDiskCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	ctx := context.Background()
	created, err := service.CreatePlan(ctx, nightrun.CreatePlanRequest{ID: "service-plan", Budget: 1, Items: []nightrun.ItemInput{{
		SeriesID: "series", SlotID: "slot", DecisionID: "decision", Quota: 1, Seed: 7, SpecHash: strings.Repeat("a", 64),
		GenerateRequest: nightrun.GenerateRequest{Items: []map[string]any{{"theme_id": "theme"}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := service.UpdatePlan(ctx, created.ID, nightrun.PlanPatch{OutputDir: stringPtr("new-output")})
	if err != nil || updated.OutputDir != "new-output" || updated.Revision != 2 {
		t.Fatalf("service UpdatePlan = %+v, %v", updated, err)
	}
	frozen, err := service.Freeze(ctx, created.ID)
	if err != nil || frozen.Status != nightrun.PlanFrozen || frozen.Revision != 3 {
		t.Fatalf("service Freeze = %+v, %v", frozen, err)
	}
	if _, err := service.UpdatePlan(ctx, created.ID, nightrun.PlanPatch{Budget: intPtr(2)}); !errors.Is(err, nightrun.ErrConflict) {
		t.Fatalf("service frozen update error = %v", err)
	}
	events, err := service.Events(ctx, created.ID, 0, 20)
	if err != nil || len(events) != 3 {
		t.Fatalf("service lifecycle events = %+v, %v", events, err)
	}
	for i, event := range events {
		if event.Sequence != int64(i+1) {
			t.Fatalf("service event sequence = %+v", events)
		}
	}
	stored, err := repo.GetPlan(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(stored.Items[0].GenerateRequest.Items, created.Items[0].GenerateRequest.Items) {
		t.Fatalf("service plan was not persisted: %+v, %v", stored, err)
	}
}

func stringPtr(value string) *string { return &value }
func intPtr(value int) *int          { return &value }

// PlanSummary generated 口径：3 组各一条 moss_base 初稿 + 一条 krea2_refine 精修，
// 共 6 张图，generated 只按 krea2_refine 组数计为 3。
func TestNightRunPlanSummaryGeneratedCountsRefineOnly(t *testing.T) {
	repo, db, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	plan := nightRunTestPlan()
	plan.Items = plan.Items[:0]
	for i := 1; i <= 3; i++ {
		plan.Items = append(plan.Items, nightrun.Item{
			ID: fmt.Sprintf("item-gen-%d", i), PlanID: plan.ID, Version: 1,
			SeriesID: "series-gen", SlotID: fmt.Sprintf("slot-gen-%d", i), DecisionID: "decision-gen",
			Quota: 1, Seed: 42, SpecHash: strings.Repeat("a", 64),
			GenerateRequest: nightrun.GenerateRequest{Items: []map[string]any{{"theme": "书斋"}}, Seed: 42},
			State:           nightrun.Planned, CreatedAt: plan.CreatedAt, UpdatedAt: plan.UpdatedAt,
		})
	}
	if err := repo.CreatePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i := 1; i <= 3; i++ {
		itemID := fmt.Sprintf("item-gen-%d", i)
		runID := fmt.Sprintf("run-gen-%d", i)
		if _, err := db.sql.Exec(`INSERT INTO zmf_v2_night_run
			(run_id,item_id,plan_id,series_id,slot_id,task_id,status,created_at) VALUES (?,?,?,?,?,?,?,?)`,
			runID, itemID, plan.ID, "series-gen", fmt.Sprintf("slot-gen-%d", i), "task-gen-"+runID, "succeeded", now); err != nil {
			t.Fatal(err)
		}
		for _, pass := range []string{"moss_base", "krea2_refine"} {
			imageID := fmt.Sprintf("img-gen-%d-%s", i, pass)
			if _, err := db.sql.Exec(`INSERT INTO zmf_v2_night_image
				(image_id,item_id,run_id,pass_name,group_id,group_index,sha256,path,thumb,width,height,created_at)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
				imageID, itemID, runID, pass, fmt.Sprintf("group-gen-%d", i), 1,
				strings.Repeat("f", 64), "output/"+imageID+".png", "output/"+imageID+"-thumb.png", 1024, 768, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	summary, err := repo.PlanSummary(ctx, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Generated != 3 {
		t.Fatalf("generated = %d, want 3 (krea2_refine groups only): %+v", summary.Generated, summary)
	}
}
