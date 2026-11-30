package nightrun

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeartbeatContainsRequiredMetricsAndPausesStalePlan(t *testing.T) {
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)
	repo.forceRunning(plan.ID, Submitted, "request-1", "task-1")
	repo.mu.Lock()
	stored := repo.plans[plan.ID]
	stored.LastProgressAt = time.Now().UTC().Add(-16 * time.Minute)
	repo.plans[plan.ID] = stored
	repo.mu.Unlock()

	heartbeat, err := service.HeartbeatOnce(context.Background(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !heartbeat.Stale || heartbeat.SubmittedCount != 1 || heartbeat.QueueDepth != 1 || heartbeat.ActiveSlotCount != 1 {
		t.Fatalf("incomplete heartbeat: %#v", heartbeat)
	}
	if heartbeat.Status != PlanPaused || heartbeat.PlanID != plan.ID || heartbeat.StartedAt == nil || heartbeat.LastHeartbeatAt.IsZero() {
		t.Fatalf("stale plan was not paused with timing metadata: %#v", heartbeat)
	}
	if repo.mustPlan(t, plan.ID).PauseReason != "WATCHDOG_STALE" {
		t.Fatalf("pause reason = %s", repo.mustPlan(t, plan.ID).PauseReason)
	}
}

func TestSettlementWritesJSONAndMarkdownWithoutSelection(t *testing.T) {
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)
	if _, err := service.Start(context.Background(), plan.ID); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	dir := t.TempDir()
	paths, err := service.WriteSettlement(context.Background(), plan.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("report paths = %v", paths)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var report Settlement
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.Succeeded != 1 || report.AutoSelected != 0 || report.HistoryModified || len(report.Slots) != 1 || report.Slots[0].CandidateCount != 1 {
		t.Fatalf("unsafe or incomplete settlement: %#v", report)
	}
	markdown, err := os.ReadFile(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(markdown), "夜跑不会自动 selected") || !strings.Contains(string(markdown), "20261129") {
		t.Fatalf("missing safety warnings: %s", markdown)
	}
	if _, err := os.Stat(filepath.Join(dir, "selected.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected selected artifact: %v", err)
	}
}
