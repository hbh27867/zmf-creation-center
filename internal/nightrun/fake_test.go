package nightrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"
)

type fakeRepository struct {
	mu             sync.Mutex
	plans          map[string]Plan
	items          map[string]Item
	events         []Event
	nextEvent      int64
	locks          map[string]Lock
	heartbeats     map[string]Heartbeat
	results        map[string][]Result
	completeErr    error
	checkErr       error
	busyWrites     int
	selectedWrites int
	historyWrites  int
	completeCalls  int
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{
		plans: map[string]Plan{}, items: map[string]Item{}, locks: map[string]Lock{},
		heartbeats: map[string]Heartbeat{}, results: map[string][]Result{},
	}
}

func clonePlan(plan Plan) Plan {
	raw, _ := json.Marshal(plan)
	var out Plan
	_ = json.Unmarshal(raw, &out)
	return out
}

func cloneItem(item Item) Item {
	raw, _ := json.Marshal(item)
	var out Item
	_ = json.Unmarshal(raw, &out)
	return out
}

func (r *fakeRepository) CreatePlan(ctx context.Context, plan Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.plans[plan.ID]; exists {
		return ErrConflict
	}
	r.plans[plan.ID] = clonePlan(plan)
	for _, item := range plan.Items {
		if _, exists := r.items[item.ID]; exists {
			return ErrConflict
		}
		r.items[item.ID] = cloneItem(item)
	}
	return nil
}

func (r *fakeRepository) GetPlan(ctx context.Context, planID string) (Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	plan, ok := r.plans[planID]
	if !ok {
		return Plan{}, ErrNotFound
	}
	plan = clonePlan(plan)
	plan.Items = nil
	for _, item := range r.items {
		if item.PlanID == planID {
			plan.Items = append(plan.Items, cloneItem(item))
		}
	}
	sort.Slice(plan.Items, func(i, j int) bool { return plan.Items[i].ID < plan.Items[j].ID })
	return plan, nil
}

func (r *fakeRepository) ListPlans(ctx context.Context) ([]Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Plan, 0, len(r.plans))
	for _, plan := range r.plans {
		copy := clonePlan(plan)
		copy.Items = nil
		for _, item := range r.items {
			if item.PlanID == plan.ID {
				copy.Items = append(copy.Items, cloneItem(item))
			}
		}
		out = append(out, copy)
	}
	return out, nil
}

func (r *fakeRepository) SavePlan(ctx context.Context, plan Plan, expected int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored, ok := r.plans[plan.ID]
	if !ok {
		return ErrNotFound
	}
	if stored.Revision != expected {
		return ErrConflict
	}
	if stored.Status != PlanPlanned && plan.Status == PlanPlanned {
		return ErrConflict
	}
	r.plans[plan.ID] = clonePlan(plan)
	return nil
}

func (r *fakeRepository) GetItem(ctx context.Context, itemID string) (Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[itemID]
	if !ok {
		return Item{}, ErrNotFound
	}
	return cloneItem(item), nil
}

func (r *fakeRepository) SaveItem(ctx context.Context, item Item, expected int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busyWrites > 0 {
		r.busyWrites--
		return Busy("injected")
	}
	stored, ok := r.items[item.ID]
	if !ok {
		return ErrNotFound
	}
	if stored.Version != expected {
		return ErrConflict
	}
	if !CanTransition(stored.State, item.State) {
		return fmt.Errorf("illegal transition %s -> %s: %w", stored.State, item.State, ErrConflict)
	}
	r.items[item.ID] = cloneItem(item)
	return nil
}

func (r *fakeRepository) CompleteItem(ctx context.Context, request CompleteItemRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completeCalls++
	if r.completeErr != nil {
		return r.completeErr
	}
	item, ok := r.items[request.ItemID]
	if !ok || item.Version != request.ExpectedVersion || request.TaskID != item.TaskID || len(request.Results) == 0 {
		return ErrConflict
	}
	if item.State != Submitted && item.State != Running && item.State != Unknown {
		return ErrConflict
	}
	for _, result := range request.Results {
		if result.SpecTaskID != request.TaskID || result.RunID == "" || result.ImageID == "" {
			return ErrConflict
		}
	}
	// The result contract has no selected/batch fields. These counters make any
	// future accidental write to those protected areas visible to the test.
	r.selectedWrites = 0
	r.historyWrites = 0
	r.results[item.ID] = append([]Result(nil), request.Results...)
	item.Version++
	item.State, item.UpdatedAt = Succeeded, time.Now().UTC()
	r.items[item.ID] = item
	r.appendEventLocked(request.Event)
	return nil
}

func (r *fakeRepository) CheckResult(ctx context.Context, itemID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.checkErr != nil {
		return r.checkErr
	}
	if len(r.results[itemID]) == 0 {
		return errors.New("missing result")
	}
	return nil
}

func (r *fakeRepository) CandidateCount(ctx context.Context, itemID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.results[itemID]), nil
}

func (r *fakeRepository) AppendEvent(ctx context.Context, event Event) (Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.appendEventLocked(event), nil
}

func (r *fakeRepository) appendEventLocked(event Event) Event {
	r.nextEvent++
	event.Sequence = r.nextEvent
	r.events = append(r.events, event)
	return event
}

func (r *fakeRepository) Events(ctx context.Context, planID string, after int64, limit int) ([]Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Event{}
	for _, event := range r.events {
		if event.PlanID == planID && event.Sequence > after {
			out = append(out, event)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *fakeRepository) AcquireLock(ctx context.Context, lock Lock) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored, ok := r.locks[lock.Scope]
	if ok && stored.Owner != lock.Owner && stored.ExpiresAt.After(time.Now()) {
		return ErrConflict
	}
	r.locks[lock.Scope] = lock
	return nil
}

func (r *fakeRepository) ReleaseLock(ctx context.Context, lock Lock) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if stored, ok := r.locks[lock.Scope]; ok && stored.Owner == lock.Owner {
		delete(r.locks, lock.Scope)
	}
	return nil
}

func (r *fakeRepository) SaveHeartbeat(ctx context.Context, heartbeat Heartbeat) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.heartbeats[heartbeat.PlanID] = heartbeat
	plan := r.plans[heartbeat.PlanID]
	at := heartbeat.LastHeartbeatAt
	plan.LastHeartbeatAt = &at
	r.plans[heartbeat.PlanID] = plan
	return nil
}

func (r *fakeRepository) forceRunning(planID string, itemState State, requestID, taskID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	plan := r.plans[planID]
	now := time.Now().UTC()
	plan.Status, plan.StartedAt, plan.LastProgressAt = PlanRunning, &now, now
	r.plans[planID] = plan
	for id, item := range r.items {
		if item.PlanID == planID {
			item.State, item.RequestID, item.TaskID = itemState, requestID, taskID
			r.items[id] = item
		}
	}
}

type submitOutcome struct {
	result SubmitResult
	err    error
}

type queryOutcome struct {
	observation Observation
	err         error
}

type fakeExecutor struct {
	mu             sync.Mutex
	submitOutcomes []submitOutcome
	queryOutcomes  map[string][]queryOutcome
	reconcile      []queryOutcome
	submitCalls    []SubmitRequest
	queryCalls     []string
	reconcileCalls []string
	onSubmit       func(SubmitRequest) error
	nextTask       int
}

func newFakeExecutor() *fakeExecutor {
	return &fakeExecutor{queryOutcomes: map[string][]queryOutcome{}}
}

func (e *fakeExecutor) Submit(ctx context.Context, request SubmitRequest) (SubmitResult, error) {
	e.mu.Lock()
	e.submitCalls = append(e.submitCalls, request)
	var outcome submitOutcome
	if len(e.submitOutcomes) > 0 {
		outcome = e.submitOutcomes[0]
		e.submitOutcomes = e.submitOutcomes[1:]
	}
	hook := e.onSubmit
	e.mu.Unlock()
	if hook != nil {
		if err := hook(request); err != nil {
			return SubmitResult{}, err
		}
	}
	if outcome.err != nil {
		return SubmitResult{}, outcome.err
	}
	if outcome.result.TaskID == "" {
		e.mu.Lock()
		e.nextTask++
		outcome.result.TaskID = fmt.Sprintf("task-%d", e.nextTask)
		e.mu.Unlock()
	}
	return outcome.result, nil
}

func successObservation(taskID string) Observation {
	return Observation{TaskID: taskID, RunID: "run-1", State: Succeeded, Results: []Result{{RunID: "run-1", ImageID: "image-1", SpecTaskID: taskID, SHA256: "sha"}}}
}

func (e *fakeExecutor) Query(ctx context.Context, taskID string) (Observation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.queryCalls = append(e.queryCalls, taskID)
	if outcomes := e.queryOutcomes[taskID]; len(outcomes) > 0 {
		outcome := outcomes[0]
		e.queryOutcomes[taskID] = outcomes[1:]
		return outcome.observation, outcome.err
	}
	return successObservation(taskID), nil
}

func (e *fakeExecutor) Reconcile(ctx context.Context, requestID, taskID string) (Observation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reconcileCalls = append(e.reconcileCalls, requestID)
	if len(e.reconcile) > 0 {
		outcome := e.reconcile[0]
		e.reconcile = e.reconcile[1:]
		return outcome.observation, outcome.err
	}
	if taskID != "" {
		return successObservation(taskID), nil
	}
	return Observation{}, UnknownError("RECONCILE_UNSUPPORTED", "unsupported")
}

func (e *fakeExecutor) counts() (submits, queries, reconciles int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.submitCalls), len(e.queryCalls), len(e.reconcileCalls)
}

func testPlanRequest(t *testing.T) CreatePlanRequest {
	return CreatePlanRequest{ID: "plan-1", OutputDir: t.TempDir(), Items: []ItemInput{{
		SeriesID: "series-1", SlotID: "01", DecisionID: "decision-1", Quota: 1, Seed: 42,
		SpecHash: stringsRepeat("a", 64), GenerateRequest: GenerateRequest{Items: []map[string]any{{"theme_id": "theme-1"}}},
	}}}
}

func stringsRepeat(value string, count int) string {
	out := ""
	for i := 0; i < count; i++ {
		out += value
	}
	return out
}

func testService(t *testing.T, repo Repository, executor Executor, configure func(*Config)) *Service {
	t.Helper()
	config := Config{DisableWatchdog: true, DisableDiskCheck: true, PollInterval: time.Nanosecond, Sleep: func(context.Context, time.Duration) error { return nil }}
	if configure != nil {
		configure(&config)
	}
	service, err := New(repo, executor, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	return service
}
