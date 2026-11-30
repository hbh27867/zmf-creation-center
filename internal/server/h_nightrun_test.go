package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
)

type nightRunTestRepository struct {
	nightrun.Repository
	mu     sync.Mutex
	plans  map[string]nightrun.Plan
	events []nightrun.Event
	next   int64
}

func newNightRunTestRepository() *nightRunTestRepository {
	return &nightRunTestRepository{plans: map[string]nightrun.Plan{}}
}

func cloneNightRunPlan(value nightrun.Plan) nightrun.Plan {
	raw, _ := json.Marshal(value)
	var copy nightrun.Plan
	_ = json.Unmarshal(raw, &copy)
	return copy
}

func (r *nightRunTestRepository) CreatePlan(ctx context.Context, plan nightrun.Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.plans[plan.ID]; exists {
		return nightrun.ErrConflict
	}
	r.plans[plan.ID] = cloneNightRunPlan(plan)
	return nil
}

func (r *nightRunTestRepository) GetPlan(ctx context.Context, planID string) (nightrun.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	plan, ok := r.plans[planID]
	if !ok {
		return nightrun.Plan{}, nightrun.ErrNotFound
	}
	return cloneNightRunPlan(plan), nil
}

func (r *nightRunTestRepository) ListPlans(ctx context.Context) ([]nightrun.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]nightrun.Plan, 0, len(r.plans))
	for _, plan := range r.plans {
		out = append(out, cloneNightRunPlan(plan))
	}
	return out, nil
}

func (r *nightRunTestRepository) SavePlan(ctx context.Context, plan nightrun.Plan, expected int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored, ok := r.plans[plan.ID]
	if !ok {
		return nightrun.ErrNotFound
	}
	if stored.Revision != expected || (stored.Status != nightrun.PlanPlanned && plan.Status == nightrun.PlanPlanned) {
		return nightrun.ErrConflict
	}
	r.plans[plan.ID] = cloneNightRunPlan(plan)
	return nil
}

func (r *nightRunTestRepository) AppendEvent(ctx context.Context, event nightrun.Event) (nightrun.Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	event.Sequence = r.next
	r.events = append(r.events, event)
	return event, nil
}

func (r *nightRunTestRepository) Events(ctx context.Context, planID string, after int64, limit int) ([]nightrun.Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []nightrun.Event{}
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

type nightRunTestExecutor struct{}

func (nightRunTestExecutor) Submit(context.Context, nightrun.SubmitRequest) (nightrun.SubmitResult, error) {
	return nightrun.SubmitResult{}, nightrun.UnknownError("NOT_EXPECTED", "unexpected submit")
}
func (nightRunTestExecutor) Query(context.Context, string) (nightrun.Observation, error) {
	return nightrun.Observation{}, nightrun.UnknownError("NOT_EXPECTED", "unexpected query")
}
func (nightRunTestExecutor) Reconcile(context.Context, string, string) (nightrun.Observation, error) {
	return nightrun.Observation{}, nightrun.UnknownError("NOT_EXPECTED", "unexpected reconcile")
}

func TestNightRunAPILifecycleAndErrors(t *testing.T) {
	repo := newNightRunTestRepository()
	service, err := nightrun.New(repo, nightRunTestExecutor{}, nightrun.Config{DisableWatchdog: true, DisableDiskCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	handler := NewNightRunAPI(service).Handler()
	hash := strings.Repeat("a", 64)
	body := `{"id":"api-plan","budget":2,"items":[{"series_id":"series","slot_id":"01","decision_id":"decision","quota":1,"seed":42,"spec_hash":"` + hash + `","generate_request":{"items":[{"theme_id":"theme"}]}}]}`
	request := func(method, path, payload string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(method, path, bytes.NewBufferString(payload)))
		return recorder
	}

	created := request(http.MethodPost, "/api/zmf/nightrun/plans", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", created.Code, created.Body.String())
	}
	frozen := request(http.MethodPost, "/api/zmf/nightrun/plans/api-plan/freeze", "{}")
	if frozen.Code != http.StatusOK {
		t.Fatalf("freeze status=%d body=%s", frozen.Code, frozen.Body.String())
	}
	conflict := request(http.MethodPost, "/api/zmf/nightrun/plans/api-plan/freeze", "{}")
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "PLAN_FROZEN") {
		t.Fatalf("re-freeze status=%d body=%s", conflict.Code, conflict.Body.String())
	}
	got := request(http.MethodGet, "/api/zmf/nightrun/plans/api-plan", "")
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"status":"frozen"`) {
		t.Fatalf("get status=%d body=%s", got.Code, got.Body.String())
	}
	events := request(http.MethodGet, "/api/zmf/nightrun/plans/api-plan/events?after=0&limit=10", "")
	if events.Code != http.StatusOK || !strings.Contains(events.Body.String(), `"stage":"freeze"`) {
		t.Fatalf("events status=%d body=%s", events.Code, events.Body.String())
	}
	missingReason := request(http.MethodPost, "/api/zmf/nightrun/items/unknown/retry", `{}`)
	if missingReason.Code != http.StatusUnprocessableEntity {
		t.Fatalf("retry validation status=%d body=%s", missingReason.Code, missingReason.Body.String())
	}
	invalid := request(http.MethodPost, "/api/zmf/nightrun/plans", `{`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid JSON status=%d", invalid.Code)
	}
	unknownField := request(http.MethodPost, "/api/zmf/nightrun/plans", `{"unexpected":true}`)
	if unknownField.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status=%d", unknownField.Code)
	}
	missing := request(http.MethodGet, "/api/zmf/nightrun/plans/missing", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing plan status=%d", missing.Code)
	}
}

func TestNightRunAPIHandlerSetsNoStore(t *testing.T) {
	service, err := nightrun.New(newNightRunTestRepository(), nightRunTestExecutor{}, nightrun.Config{DisableWatchdog: true, DisableDiskCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	recorder := httptest.NewRecorder()
	NewNightRunAPI(service).Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/zmf/nightrun/plans/missing", nil))
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", recorder.Header().Get("Cache-Control"))
	}
}
