package nightrun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestControllerPIDReuseIsExited(t *testing.T) {
	dir := t.TempDir()
	created := time.Date(2026, 11, 4, 1, 2, 3, 0, time.UTC)
	controller := NewController(ControllerConfig{Dir: dir, ProbeProcess: func(context.Context, int) (ProcessIdentity, bool) {
		return ProcessIdentity{PID: 42, CreatedAt: created.Add(time.Second)}, true
	}})
	if err := controller.Record(context.Background(), ProcessIdentity{PID: 42, CreatedAt: created}); err != nil {
		t.Fatal(err)
	}
	status, err := controller.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.Exited || status.Status != "exited" {
		t.Fatalf("reused pid status=%+v", status)
	}
}

func TestControllerStopLocksQueueAndLogLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/queue" {
			t.Errorf("path=%s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"queue_running":[{}],"queue_pending":[{},{}]}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "run.log")
	if err := os.WriteFile(logPath, []byte(strings.Repeat("x", MaxLogTailBytes+100)), 0o600); err != nil {
		t.Fatal(err)
	}
	controller := NewController(ControllerConfig{Dir: dir, LogPath: logPath, ComfyUIURL: server.URL,
		ProbeProcess: func(context.Context, int) (ProcessIdentity, bool) {
			return ProcessIdentity{PID: 7, CreatedAt: time.Unix(100, 0)}, true
		},
		ListLocks: func(context.Context) ([]Lock, error) { return []Lock{{Scope: "nightrun:active"}}, nil },
	})
	identity := ProcessIdentity{PID: 7, CreatedAt: time.Unix(100, 0)}
	if err := controller.Record(context.Background(), identity); err != nil {
		t.Fatal(err)
	}
	if err := controller.RequestStop(context.Background()); err != nil {
		t.Fatal(err)
	}
	status, err := controller.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "stop_requested" || !status.StopRequested || status.Exited {
		t.Fatalf("status=%+v", status)
	}
	if !status.ComfyUI.Reachable || status.ComfyUI.Running != 1 || status.ComfyUI.Pending != 2 {
		t.Fatalf("queue=%+v", status.ComfyUI)
	}
	if len(status.Locks) != 1 || status.LogTailBytes != MaxLogTailBytes || len(status.LogTail) != MaxLogTailBytes {
		t.Fatalf("locks/log=%+v", status)
	}
}

func TestLogTailInvalidUTF8StillBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("\xff", MaxLogTailBytes+100)), 0o600); err != nil {
		t.Fatal(err)
	}
	tail, err := ReadLogTail(path, MaxLogTailBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail) > MaxLogTailBytes || !utf8.ValidString(tail) {
		t.Fatalf("tail bytes=%d", len(tail))
	}
}

func TestStartConfirmGate(t *testing.T) {
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	if _, err := service.StartWithConfirm(context.Background(), "missing", false); testErrorStatus(err) != 422 {
		t.Fatalf("err=%v", err)
	}
	if err := RequireH3Confirm(false); testErrorStatus(err) != 422 {
		t.Fatalf("H3 err=%v", err)
	}
	if err := RequireH3Confirm(true); err != nil {
		t.Fatal(err)
	}
}

func TestQueueRestartRunningQueriesOnly(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, nil)
	plan := readyPlan(t, service, repo)
	repo.forceRunning(plan.ID, Running, "request", "task-running")
	service.Close()
	service = testService(t, repo, executor, nil)
	if err := service.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RefreshQueueTask(context.Background(), "nightrun", plan.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	submits, queries, _ := executor.counts()
	if submits != 0 || queries != 1 {
		t.Fatalf("submit/query=%d/%d, want 0/1", submits, queries)
	}
	snapshot, err := service.Queue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tasks) != 1 || snapshot.Tasks[0].Status != "succeeded" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
}

func TestStopRequestedPreventsDispatch(t *testing.T) {
	repo := newFakeRepository()
	executor := newFakeExecutor()
	service := testService(t, repo, executor, func(cfg *Config) { cfg.Controller = NewController(ControllerConfig{Dir: t.TempDir()}) })
	plan := readyPlan(t, service, repo)
	if err := service.Controller().RequestStop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	submits, _, _ := executor.counts()
	if submits != 0 {
		t.Fatalf("submit=%d after stop request", submits)
	}
	if got := repo.mustPlan(t, plan.ID); got.Status != PlanPaused || got.PauseReason != "STOP_REQUESTED" {
		t.Fatalf("plan=%+v", got)
	}
}

func TestAggregateBySeriesAndSlot(t *testing.T) {
	plans := []Plan{{QuotaUnit: QuotaUnitGroup, Items: []Item{
		{SeriesID: "s", SlotID: "01", Quota: 2, State: Submitting},
		{SeriesID: "s", SlotID: "01", Quota: 1, State: Succeeded},
	}}}
	rows := AggregatePlans(plans, []PlanAggregate{{SeriesID: "s", SlotID: "01", DoneOutputs: 4, AcceptedOutputs: 2, LedgerRows: 4}})
	if len(rows) != 1 || rows[0].PlannedOutputs != 6 || rows[0].SubmittingRows != 1 || rows[0].DoneOutputs != 4 || rows[0].AcceptedOutputs != 2 || rows[0].Selected != 0 {
		t.Fatalf("rows=%+v", rows)
	}
}

func TestControllerRecordClearsPreviousStopRequest(t *testing.T) {
	controller := NewController(ControllerConfig{Dir: t.TempDir()})
	identity := ProcessIdentity{PID: 7, CreatedAt: time.Unix(100, 0)}
	if err := controller.Record(context.Background(), identity); err != nil {
		t.Fatal(err)
	}
	if err := controller.RequestStop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !controller.StopRequested() {
		t.Fatal("stop request was not recorded")
	}
	if err := controller.Record(context.Background(), identity); err != nil {
		t.Fatal(err)
	}
	if controller.StopRequested() {
		t.Fatal("new controller run inherited the previous stop request")
	}
}

func TestRequestStopTargetsCurrentRunToken(t *testing.T) {
	controller := NewController(ControllerConfig{Dir: t.TempDir()})
	identity := ProcessIdentity{PID: 7, CreatedAt: time.Unix(100, 0)}
	if err := controller.Record(context.Background(), identity); err != nil {
		t.Fatal(err)
	}
	// Simulate a stop file left over from the previous run token.
	stale := stopRequest{RequestedAt: time.Now().UTC(), Target: &ProcessIdentity{PID: 7, CreatedAt: time.Unix(100, 0), RunToken: "stale-token"}}
	if err := atomicWriteFile(controller.stopPath(), stale); err != nil {
		t.Fatal(err)
	}
	// A fresh run records a new token; RequestStop must retarget to the current
	// identity instead of trusting the stale target.
	if err := controller.Record(context.Background(), identity); err != nil {
		t.Fatal(err)
	}
	if err := controller.RequestStop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !controller.StopRequested() {
		t.Fatal("stop request does not target the current run")
	}
	stop, ok := controller.readStop()
	if !ok || stop.Target == nil || stop.Target.RunToken == "stale-token" {
		t.Fatalf("stop=%+v", stop)
	}
}

func TestControllerExitedStillReportsQueue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[{}]}`))
	}))
	defer server.Close()
	controller := NewController(ControllerConfig{Dir: t.TempDir(), ComfyUIURL: server.URL,
		ProbeProcess: func(context.Context, int) (ProcessIdentity, bool) {
			return ProcessIdentity{}, false
		}})
	if err := controller.Record(context.Background(), ProcessIdentity{PID: 7, CreatedAt: time.Unix(100, 0)}); err != nil {
		t.Fatal(err)
	}
	status, err := controller.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.Exited || !status.ComfyUI.Reachable || status.ComfyUI.Pending != 1 {
		t.Fatalf("status=%+v", status)
	}
}
