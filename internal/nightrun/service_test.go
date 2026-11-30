package nightrun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func readyPlan(t *testing.T, service *Service, repo *fakeRepository) Plan {
	t.Helper()
	plan, err := service.CreatePlan(context.Background(), testPlanRequest(t))
	if err != nil {
		t.Fatal(err)
	}
	plan, err = service.Freeze(context.Background(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	return repo.mustPlan(t, plan.ID)
}

func (r *fakeRepository) mustPlan(t *testing.T, planID string) Plan {
	t.Helper()
	plan, err := r.GetPlan(context.Background(), planID)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestFrozenPlanModificationConflict(t *testing.T) {
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)

	request := testPlanRequest(t)
	request.Items[0].Seed = 43
	_, err := service.UpdatePlan(context.Background(), plan.ID, PlanPatch{Items: request.Items})
	if testErrorStatus(err) != 409 {
		t.Fatalf("UpdatePlan status = %d, want 409", testErrorStatus(err))
	}
	if typed := AsError(err); typed == nil || typed.Code != "PLAN_FROZEN" {
		t.Fatalf("UpdatePlan error = %v, want PLAN_FROZEN", err)
	}
	if got := repo.mustPlan(t, plan.ID).Items[0].Seed; got != 42 {
		t.Fatalf("seed = %d, frozen value should remain 42", got)
	}
}

func TestRepeatedStartDoesNotCreateSecondBatch(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)

	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, _, _ := executor.counts()
	if submits != 1 {
		t.Fatalf("submit calls = %d, want exactly 1", submits)
	}
	stored := repo.mustPlan(t, plan.ID)
	if stored.StartedAt == nil {
		t.Fatal("started_at was cleared")
	}
	if len(stored.Items) != 1 || executor.submitCalls[0].RequestID == "" {
		t.Fatalf("unexpected stored plan: %#v", stored)
	}
}

func TestSubmittingCrashRecoveryNeverResubmits(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	executor.reconcile = []queryOutcome{{err: UnknownError("RECONCILE_UNSUPPORTED", "no request lookup")}}
	config := Config{DisableWatchdog: true, DisableDiskCheck: true, PollInterval: time.Nanosecond, Sleep: func(context.Context, time.Duration) error { return nil }}
	service, err := New(repo, executor, config)
	if err != nil {
		t.Fatal(err)
	}
	plan := readyPlan(t, service, repo)
	repo.forceRunning(plan.ID, Submitting, "nightreq-crashed", "")
	service.Close()

	service, err = New(repo, executor, config)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if err := service.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	submits, queries, _ := executor.counts()
	if submits != 0 || queries != 0 {
		t.Fatalf("submit/query calls = %d/%d, recovery must perform neither", submits, queries)
	}
	got := repo.mustPlan(t, plan.ID).Items[0]
	if got.State != Unknown || got.RequestID != "nightreq-crashed" {
		t.Fatalf("recovered item = %#v, want unknown with preserved request", got)
	}
	repo.forceRunning(plan.ID, Unknown, "nightreq-crashed", "")
	if err := service.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, _, reconciles := executor.counts()
	if submits != 0 || reconciles != 0 {
		t.Fatalf("unknown automatic submit/reconcile = %d/%d, want zero", submits, reconciles)
	}
}

func TestSubmittedRestartQueriesOnly(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	repo.forceRunning(plan.ID, Submitted, "nightreq-known", "task-known")
	if err := service.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, queries, reconciles := executor.counts()
	if submits != 0 || queries != 1 || reconciles != 0 {
		t.Fatalf("submit/query/reconcile = %d/%d/%d, want 0/1/0", submits, queries, reconciles)
	}
	if len(executor.queryCalls) != 1 || executor.queryCalls[0] != "task-known" {
		t.Fatalf("queries = %#v, want only task-known", executor.queryCalls)
	}
}

func TestUnknownExplicitReconcileDoesNotRetry(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	executor.reconcile = []queryOutcome{{err: UnknownError("RECONCILE_UNSUPPORTED", "not found")}}
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	repo.forceRunning(plan.ID, Unknown, "nightreq-unknown", "")
	item := repo.mustPlan(t, plan.ID).Items[0]

	if _, err := service.Reconcile(context.Background(), item.ID); err == nil {
		t.Fatal("unsupported reconciliation should surface unknown")
	}
	submits, queries, reconciles := executor.counts()
	if submits != 0 || queries != 0 || reconciles != 1 {
		t.Fatalf("submit/query/reconcile = %d/%d/%d, want 0/0/1", submits, queries, reconciles)
	}
	if _, err := service.Retry(context.Background(), item.ID, "again"); testErrorStatus(err) != 409 {
		t.Fatalf("retry unknown status = %d, want 409", testErrorStatus(err))
	}
	submits, _, _ = executor.counts()
	if submits != 0 {
		t.Fatalf("unknown retry submitted %d times", submits)
	}
}

func TestRetryRequiresFailedAndExplicitReason(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	item := plan.Items[0]

	if _, err := service.Retry(context.Background(), item.ID, ""); testErrorStatus(err) != 422 {
		t.Fatalf("empty retry status = %d, want 422", testErrorStatus(err))
	}
	if _, err := service.Retry(context.Background(), item.ID, "manual"); testErrorStatus(err) != 409 {
		t.Fatalf("compiled retry status = %d, want 409", testErrorStatus(err))
	}
	repo.forceRunning(plan.ID, Failed, "", "")
	if _, err := service.Retry(context.Background(), item.ID, "manual retry"); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, _, _ := executor.counts()
	if submits != 1 {
		t.Fatalf("failed retry submits = %d, want 1", submits)
	}
}

func TestRetryKnownTaskQueriesInsteadOfSubmitting(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	repo.forceRunning(plan.ID, Failed, "nightreq-failed", "task-existing")
	item := repo.mustPlan(t, plan.ID).Items[0]
	if _, err := service.Retry(context.Background(), item.ID, "query existing"); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, queries, _ := executor.counts()
	if submits != 0 || queries != 1 {
		t.Fatalf("submit/query = %d/%d, want 0/1", submits, queries)
	}
}

func TestConflictBackoffAndRetryLimit(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	executor.submitOutcomes = make([]submitOutcome, 6)
	for i := range executor.submitOutcomes {
		executor.submitOutcomes[i].err = Conflict("RATE_LIMITED", "busy")
	}
	var delays []time.Duration
	service := testService(t, repo, executor, func(config *Config) {
		config.Sleep = func(_ context.Context, delay time.Duration) error {
			delays = append(delays, delay)
			return nil
		}
	})
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	if want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}; !reflect.DeepEqual(delays, want) {
		t.Fatalf("delays = %v, want %v", delays, want)
	}
	submits, _, _ := executor.counts()
	if submits != 6 {
		t.Fatalf("submit calls = %d, want initial + five retries", submits)
	}
	if item := repo.mustPlan(t, plan.ID).Items[0]; item.State != Failed || item.ErrorCode != "SUBMIT_LOCK_EXHAUSTED" {
		t.Fatalf("exhausted item = %#v", item)
	}
}

func TestDuplicateSignatureConflictDoesNotRetry(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	executor.submitOutcomes = []submitOutcome{{err: &Error{
		Status: 409, Code: "duplicate_semantic_signature", Message: "语义签名重复", RelatedTaskID: "zmf_20261130T104539_8ade4f3b11bf",
	}}}
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, queries, _ := executor.counts()
	if submits != 1 || queries != 0 {
		t.Fatalf("submit/query = %d/%d, want 1/0", submits, queries)
	}
	item := repo.mustPlan(t, plan.ID).Items[0]
	if item.State != Failed || item.ErrorCode != "duplicate_semantic_signature" || item.TaskID != "" {
		t.Fatalf("duplicate item = %#v", item)
	}
	if !strings.Contains(item.Message, "zmf_20261130T104539_8ade4f3b11bf") {
		t.Fatalf("existing task reference missing: %#v", item)
	}
	if _, err := service.Retry(context.Background(), item.ID, "same identity"); testErrorStatus(err) != 409 {
		t.Fatalf("duplicate retry status = %d, want 409", testErrorStatus(err))
	}
	submits, _, _ = executor.counts()
	if submits != 1 {
		t.Fatalf("duplicate retry submitted %d times, want 1", submits)
	}
}

func TestUnknownConflictIsNotMarkedFailedOrRetried(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	executor.submitOutcomes = []submitOutcome{{err: Conflict("UNCLASSIFIED_CONFLICT", "状态不明")}}
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, queries, _ := executor.counts()
	if submits != 1 || queries != 0 {
		t.Fatalf("submit/query = %d/%d, want 1/0", submits, queries)
	}
	item := repo.mustPlan(t, plan.ID).Items[0]
	if item.State != Unknown || item.ErrorCode != "UNCLASSIFIED_CONFLICT" {
		t.Fatalf("unknown conflict item = %#v", item)
	}
}

func TestSubmitPersistsIntentBeforeExecutorCall(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	planID, itemID, requestID := "", "", ""
	executor.onSubmit = func(request SubmitRequest) error {
		item, err := repo.GetItem(context.Background(), itemID)
		if err != nil {
			return err
		}
		if item.State != Submitting || item.RequestID == "" || item.RequestID != request.RequestID {
			return errors.New("executor called without durable submitting intent")
		}
		return nil
	}
	service := testService(t, repo, executor, nil)
	plan, err := service.CreatePlan(context.Background(), testPlanRequest(t))
	if err != nil {
		t.Fatal(err)
	}
	planID, itemID = plan.ID, plan.Items[0].ID
	if _, err := service.Freeze(context.Background(), planID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(context.Background(), planID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	item := repo.mustPlan(t, planID).Items[0]
	requestID = item.RequestID
	if requestID == "" {
		t.Fatal("missing request ID")
	}
	if item.State != Succeeded || item.TaskID == "" {
		t.Fatalf("item not completed: %#v", item)
	}
	if len(executor.submitCalls) != 1 || executor.submitCalls[0].RequestID != requestID {
		t.Fatalf("submit requests = %#v", executor.submitCalls)
	}
}

func TestResultWriteFailurePreservesTaskAndResumesQueryOnly(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	repo.completeErr = errors.New("database unavailable")
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	stored := repo.mustPlan(t, plan.ID)
	if stored.Status != PlanPaused || stored.PauseReason != "DATA_WRITEBACK_FAILED" {
		t.Fatalf("plan status/reason = %s/%s", stored.Status, stored.PauseReason)
	}
	if item := stored.Items[0]; (item.State != Running && item.State != Submitted) || item.TaskID == "" {
		t.Fatalf("task identity lost on writeback failure: %#v", item)
	}
	repo.completeErr = nil
	if err := service.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, queries, _ := executor.counts()
	if submits != 1 || queries < 1 {
		t.Fatalf("submit/query = %d/%d, want 1/query-only resume", submits, queries)
	}
	stored = repo.mustPlan(t, plan.ID)
	if stored.Items[0].State != Succeeded || stored.Status != PlanCompleted {
		t.Fatalf("resume did not finish: %#v", stored)
	}
}

func TestResultContractHasNoSelectedOrHistory(t *testing.T) {
	typ := reflect.TypeOf(Result{})
	for _, name := range []string{"Selected", "Batch", "Verdict"} {
		if _, ok := typ.FieldByName(name); ok {
			t.Fatalf("Result exposes forbidden field %s", name)
		}
	}
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	if repo.selectedWrites != 0 || repo.historyWrites != 0 {
		t.Fatalf("selected/history writes = %d/%d", repo.selectedWrites, repo.historyWrites)
	}
	report, err := service.Settlement(context.Background(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if report.AutoSelected != 0 || report.HistoryModified {
		t.Fatalf("unsafe settlement fields: %#v", report)
	}
}

func TestConcurrentStartUsesSingleBatch(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	var wait sync.WaitGroup
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, _ = service.Start(context.Background(), plan.ID)
		}()
	}
	wait.Wait()
	service.Wait()
	submits, _, _ := executor.counts()
	if submits != 1 {
		t.Fatalf("concurrent submit calls = %d, want 1", submits)
	}
	if plan := repo.mustPlan(t, plan.ID); plan.StartedAt == nil || len(plan.Items) != 1 {
		t.Fatalf("concurrent start corrupted plan: %#v", plan)
	}
}

func TestAuditLogsAreSecretFreeStructuredJSONL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	events, err := service.Events(context.Background(), plan.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 2 {
		t.Fatalf("events = %d, want lifecycle events", len(events))
	}
	writer, err := NewJSONLEventWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if err := writer.LogEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.LogEvent(Event{PlanID: plan.ID, Stage: "fault", Status: "failed", Message: "Authorization: Bearer super-secret-token"}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "super-secret-token") || strings.Contains(string(raw), "Authorization") {
		t.Fatalf("audit contains secret: %s", raw)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 2 {
		t.Fatalf("audit lines = %d, want lifecycle events", len(lines))
	}
	for _, line := range lines {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid JSONL line %q: %v", line, err)
		}
		if event["ts"] == nil || event["stage"] == nil {
			t.Fatalf("non-structured event: %#v", event)
		}
	}
}

func testErrorStatus(err error) int {
	if err == nil {
		return 0
	}
	if typed := AsError(err); typed != nil {
		return typed.Status
	}
	return 500
}

func timePtr(value time.Time) *time.Time { return &value }
