package nightrun

import (
	"context"
	"testing"
)

func TestSettlePausedPlanAfterAllItemsSucceeded(t *testing.T) {
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)
	pauseWithItemState(t, repo, plan.ID, Succeeded)

	settled, err := service.Settle(context.Background(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settled.Status != PlanCompleted || settled.CompletedAt == nil {
		t.Fatalf("settled plan = %#v, want completed with completion time", settled)
	}
	events, err := service.Events(context.Background(), plan.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	settleEvents := 0
	for _, event := range events {
		if event.Stage == "settle" {
			settleEvents++
		}
	}
	if settleEvents != 1 {
		t.Fatalf("settle events = %d, want 1", settleEvents)
	}

	again, err := service.Settle(context.Background(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != PlanCompleted || again.Revision != settled.Revision {
		t.Fatalf("idempotent settlement changed plan: %#v -> %#v", settled, again)
	}
}

func TestSettleRejectsUnfinishedItems(t *testing.T) {
	for _, state := range []State{Unknown, Failed, Running, Submitted} {
		t.Run(string(state), func(t *testing.T) {
			repo := newFakeRepository()
			service := testService(t, repo, newFakeExecutor(), nil)
			plan := readyPlan(t, service, repo)
			pauseWithItemState(t, repo, plan.ID, state)

			if _, err := service.Settle(context.Background(), plan.ID); testErrorStatus(err) != 409 {
				t.Fatalf("settle status = %d, want 409", testErrorStatus(err))
			}
			if got := repo.mustPlan(t, plan.ID); got.Status != PlanPaused || got.CompletedAt != nil {
				t.Fatalf("unfinished plan was completed: %#v", got)
			}
		})
	}
}

func TestSettleRejectsFrozenPlan(t *testing.T) {
	repo := newFakeRepository()
	service := testService(t, repo, newFakeExecutor(), nil)
	plan := readyPlan(t, service, repo)

	if _, err := service.Settle(context.Background(), plan.ID); testErrorStatus(err) != 409 {
		t.Fatalf("settle status = %d, want 409", testErrorStatus(err))
	}
}

func pauseWithItemState(t *testing.T, repo *fakeRepository, planID string, state State) {
	t.Helper()
	repo.forceRunning(planID, state, "nightreq-test", "task-test")
	plan := repo.mustPlan(t, planID)
	plan.Status = PlanPaused
	plan.PauseReason = "TEST_PAUSE"
	if err := repo.SavePlan(context.Background(), plan, plan.Revision); err != nil {
		t.Fatal(err)
	}
}
