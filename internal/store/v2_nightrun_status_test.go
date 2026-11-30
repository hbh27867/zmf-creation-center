package store

import (
	"context"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
)

func TestNightRunAggregateSeriesSlotAcrossPlans(t *testing.T) {
	repo, _, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	for _, id := range []string{"plan-a", "plan-b"} {
		plan := nightRunTestPlan()
		plan.ID = id
		plan.Items = plan.Items[:1]
		plan.Items[0].ID = id + "-item"
		plan.Items[0].PlanID = id
		if err := repo.CreatePlan(ctx, plan); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.AggregatePlans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].SeriesID != "series-a" || rows[0].SlotID != "slot-a" || rows[0].PlannedOutputs != 4 {
		t.Fatalf("aggregate=%+v", rows)
	}
}

func TestNightRunH3QueueFallbackNeverSubmits(t *testing.T) {
	repo, db, _ := openNightRunRepositoryFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	insertH3SeriesFixture(t, db, "series", "slot")
	// Insert through the existing H3 repository to honor the complete schema.
	h3repo := NewH3Repository(db)
	for _, clip := range []struct{ id, status, path string }{{"failed", "failed", ""}, {"backup", "succeeded", "C:/works/backup.mp4"}} {
		if err := h3repo.Create(h3ClipForQueueTest(clip.id, clip.status, clip.path, now)); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := repo.H3QueueTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("tasks=%+v", tasks)
	}
	fallback, found, err := repo.QueueFallback(ctx, "h3", "failed")
	if err != nil || !found || fallback.OutputPath != "C:/works/backup.mp4" {
		t.Fatalf("fallback=%+v found=%v err=%v", fallback, found, err)
	}
	tasks, _ = repo.H3QueueTasks(ctx)
	if len(tasks) != 2 {
		t.Fatalf("fallback mutated task count: %+v", tasks)
	}
}

func h3ClipForQueueTest(id, status, path, now string) h3.Clip {
	created, _ := time.Parse(time.RFC3339Nano, now)
	return h3.Clip{ID: id, SeriesID: "series", SlotID: "slot", ImageID: "image-slot", Orientation: h3.Landscape,
		Status: h3.Status(status), FilePath: path, Verdict: h3.VerdictPending, CreatedAt: created}
}
