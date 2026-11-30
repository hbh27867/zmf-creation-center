package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func TestSeriesRepositoryLifecycleAndAtomicSwap(t *testing.T) {
	db := openV2TestDB(t)
	repo := NewSeriesRepository(db)
	ctx := context.Background()
	if err := db.InsertRun(&Run{ID: "images", Mode: "single", Status: "done"}, []Image{{ID: "image-1", Status: "done"}, {ID: "image-2", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	series := &zmfseries.Series{ID: "series", Name: "云海", Brief: "十五镜", StyleID: "style", ColorID: "color", LampID: "lamp", SceneFamilies: []string{"云海"}, CostumeRule: "白衣", LampLock: []string{"冷青"}, RefImagePath: "ref.png"}
	slots := make([]*zmfseries.ShotSlot, 0, 15)
	for _, template := range zmfseries.DefaultSlots() {
		slots = append(slots, &zmfseries.ShotSlot{ID: fmt.Sprintf("slot-%02d", template.SlotNo), SeriesID: series.ID, SlotNo: template.SlotNo, Role: template.Role, CameraMove: template.CameraMove, MotionElements: template.MotionElements, Constraints: template.Constraints})
	}
	if err := repo.CreateSeries(ctx, series, slots); err != nil {
		t.Fatal(err)
	}
	if series.Status != zmfseries.SeriesStatusDraft {
		t.Fatalf("default series status = %q", series.Status)
	}
	gotSeries, err := repo.GetSeries(ctx, series.ID)
	if err != nil || gotSeries.CostumeRule != "白衣" || len(gotSeries.SceneFamilies) != 1 || len(gotSeries.LampLock) != 1 {
		t.Fatalf("series round trip = %+v, %v", gotSeries, err)
	}
	gotSlots, err := repo.ListSlots(ctx, series.ID)
	if err != nil || len(gotSlots) != 15 || gotSlots[0].Constraints["subject_height_min"] != 0.30 {
		t.Fatalf("slot round trip count/constraints = %d %+v, %v", len(gotSlots), gotSlots[0], err)
	}
	if err := repo.SwapSlots(ctx, series.ID, "slot-01", "slot-15"); err != nil {
		t.Fatalf("atomic slot swap: %v", err)
	}
	gotSlots, _ = repo.ListSlots(ctx, series.ID)
	if gotSlots[0].ID != "slot-15" || gotSlots[0].SlotNo != 1 || gotSlots[14].ID != "slot-01" || gotSlots[14].SlotNo != 15 {
		t.Fatalf("slot swap mismatch: %+v", gotSlots)
	}
	if err := repo.SwapSlots(ctx, "other-series", "slot-01", "slot-15"); !errors.Is(err, zmfseries.ErrNotFound) {
		t.Fatalf("cross-series swap error = %v", err)
	}

	candidate := &zmfseries.SlotCandidate{ID: "candidate", SlotID: "slot-15", ImageID: "image-1", Verdict: zmfseries.VerdictSelected, TriagePass: true, Rank: 1,
		SeriesCheck: zmfseries.CheckResult{Status: zmfseries.CheckPass, Items: []zmfseries.DimensionResult{{Key: "color", Status: zmfseries.CheckPass}}},
		MotionCheck: zmfseries.CheckResult{Status: zmfseries.CheckPass, Items: []zmfseries.DimensionResult{{Key: "motion", Status: zmfseries.CheckPass}}},
	}
	if err := repo.PutCandidate(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	gotCandidate, err := repo.GetCandidate(ctx, candidate.ID)
	if err != nil || gotCandidate.SeriesCheck.Status != zmfseries.CheckPass || len(gotCandidate.SeriesCheck.Items) != 1 || !gotCandidate.TriagePass {
		t.Fatalf("candidate round trip = %+v, %v", gotCandidate, err)
	}
	if err := repo.AssembleSlot(ctx, series.ID, "slot-15", candidate.ID); err != nil {
		t.Fatal(err)
	}
	assembled, _ := repo.GetSlot(ctx, "slot-15")
	if assembled.PrimaryImageID != "image-1" {
		t.Fatalf("assembled primary = %q", assembled.PrimaryImageID)
	}
	assembled.Decision = zmfseries.DecisionFilled
	if err := repo.UpdateSlot(ctx, assembled); err != nil {
		t.Fatalf("quota decision failed schema check: %v", err)
	}
	nullCandidate := &zmfseries.SlotCandidate{ID: "null-candidate", SlotID: "slot-15", ImageID: "image-2", Verdict: zmfseries.VerdictNull, NullNote: "source final null", Rank: 2}
	if err := repo.PutCandidate(ctx, nullCandidate); err != nil {
		t.Fatal(err)
	}
	gotNull, _ := repo.GetCandidate(ctx, nullCandidate.ID)
	if gotNull.Verdict != zmfseries.VerdictNull || gotNull.NullNote != "source final null" || len(gotNull.RejectReasons) != 0 || gotNull.SeriesCheck.Status != "" {
		t.Fatalf("null candidate was inferred or rewritten: %+v", gotNull)
	}
	if err := repo.AssembleSlot(ctx, series.ID, "slot-15", nullCandidate.ID); !errors.Is(err, zmfseries.ErrConflict) {
		t.Fatalf("null candidate assembled: %v", err)
	}

	variant := &zmfseries.Variant{ID: "variant", SeriesID: series.ID, SlotID: "slot-15", ImageID: "image-1", Orientation: zmfseries.OrientationPortrait, Spec: map[string]any{"subject": "旅人"}}
	if err := repo.PutVariant(ctx, variant); err != nil {
		t.Fatal(err)
	}
	variants, err := repo.ListVariants(ctx, series.ID)
	if err != nil || len(variants) != 1 || variants[0].Status != "planned" || variants[0].Spec["subject"] != "旅人" {
		t.Fatalf("variant round trip = %+v, %v", variants, err)
	}
	variant.GeneratedImageID, variant.Verdict, variant.Status = "image-2", "pass", "generated"
	if err := repo.PutVariant(ctx, variant); err != nil {
		t.Fatalf("generated variant status rejected: %v", err)
	}

	publish := &zmfseries.Publish{ID: "publish", SeriesID: series.ID, Platform: "douyin", VideoPath: "video.mp4", Views: 10, CompletionRate: 0.5, Likes: 2, DMs: 1}
	if err := repo.CreatePublish(ctx, publish); err != nil {
		t.Fatal(err)
	}
	publish.Sales = 3
	if err := repo.UpdatePublish(ctx, publish); err != nil {
		t.Fatal(err)
	}
	gotPublish, err := repo.GetPublish(ctx, publish.ID)
	if err != nil || gotPublish.Sales != 3 || gotPublish.Views != 10 {
		t.Fatalf("publish round trip = %+v, %v", gotPublish, err)
	}
	if err := repo.DeletePublish(ctx, publish.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetPublish(ctx, publish.ID); !errors.Is(err, zmfseries.ErrNotFound) {
		t.Fatalf("deleted publish lookup = %v", err)
	}
}

func TestSeriesRepositoryRejectsPartialSeriesAtomically(t *testing.T) {
	db := openV2TestDB(t)
	repo := NewSeriesRepository(db)
	series := &zmfseries.Series{ID: "partial", Name: "partial"}
	slots := []*zmfseries.ShotSlot{{ID: "only", SeriesID: series.ID, SlotNo: 1, Role: "opening", CameraMove: "push"}}
	if err := repo.CreateSeries(context.Background(), series, slots); err == nil {
		t.Fatal("partial series creation passed")
	}
	if _, err := repo.GetSeries(context.Background(), series.ID); !errors.Is(err, zmfseries.ErrNotFound) {
		t.Fatalf("partial series left a header: %v", err)
	}
}
