package zmfseries

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func boolPtr(value bool) *bool { return &value }

func dimensions(keys []string, failKey string) []DimensionReview {
	out := make([]DimensionReview, 0, 5)
	for _, key := range keys {
		status := CheckPass
		reason := ""
		if key == failKey {
			status, reason = CheckFail, "测试失败原因"
		}
		out = append(out, DimensionReview{Key: key, Status: status, Reason: reason})
	}
	return out
}

func reviewPass(service *Service, seriesID, slotID, imageID string) (*SlotCandidate, error) {
	return service.ReviewCandidate(context.Background(), seriesID, CandidateReview{
		SlotID: slotID, ImageID: imageID, TriagePass: boolPtr(true), Verdict: VerdictSelected,
		Consistency: dimensions(consistencyKeys, ""), Motion: dimensions(motionKeys, ""),
	})
}

func TestCreateSeriesExactlyFifteenSlotsAndEditableLocks(t *testing.T) {
	service, _, series, slots := fixedService()
	if len(slots) != 15 {
		t.Fatalf("got %d slots, want 15", len(slots))
	}
	seen := map[int]bool{}
	for _, slot := range slots {
		if slot.SlotNo < 1 || slot.SlotNo > 15 || seen[slot.SlotNo] {
			t.Fatalf("invalid or duplicate slot_no %d", slot.SlotNo)
		}
		seen[slot.SlotNo] = true
	}
	if slots[0].Constraints["top_safe_area"] != 0.33 || slots[14].Constraints["bottom_safe_area"] != 0.33 {
		t.Fatal("01/15 hard constraints missing")
	}
	move := "环绕"
	updated, err := service.UpdateSlot(context.Background(), series.ID, slots[6].ID, SlotUpdate{CameraMove: &move, Scene: stringPtr("云海")})
	if err != nil || updated.CameraMove != move || updated.Scene != "云海" {
		t.Fatalf("slot edit failed: %#v %v", updated, err)
	}
	updatedSeries, err := service.UpdateSeries(context.Background(), series.ID, Series{ColorID: "C-41", RefImagePath: "series/ref/new.png"})
	if err != nil || updatedSeries.ColorID != "C-41" || updatedSeries.StyleID != series.StyleID {
		t.Fatalf("series lock edit failed: %#v %v", updatedSeries, err)
	}
	if _, _, err := service.CreateSeries(context.Background(), validSeriesInput()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateSeries(context.Background(), series.ID, Series{Name: "沧海剑阁·修订"}); err != nil {
		t.Fatalf("updating one of two active series failed: %v", err)
	}
	_, _, err = service.CreateSeries(context.Background(), validSeriesInput())
	var domainErr *Error
	if !errors.As(err, &domainErr) || domainErr.Status != 409 || domainErr.Code != "active_series_limit" {
		t.Fatalf("third active series should conflict, got %v", err)
	}
}

func stringPtr(value string) *string { return &value }

func TestMorningReviewDowngradesAndNullNote(t *testing.T) {
	service, repo, series, slots := fixedService()
	motionFail, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{
		SlotID: slots[0].ID, ImageID: "img-motion", TriagePass: boolPtr(true), Verdict: VerdictSelected,
		Consistency: dimensions(consistencyKeys, ""), Motion: dimensions(motionKeys, "edge_safety"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if motionFail.Verdict != VerdictBackup || motionFail.Risk != RiskMotion {
		t.Fatalf("motion failure not downgraded: %#v", motionFail)
	}
	persisted, _ := repo.GetCandidate(context.Background(), motionFail.ID)
	if persisted.Verdict != VerdictBackup || persisted.MotionCheck.Status != CheckFail {
		t.Fatalf("downgrade not persisted: %#v", persisted)
	}
	seriesFail, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{
		SlotID: slots[1].ID, ImageID: "img-series", TriagePass: boolPtr(true), Verdict: VerdictSelected,
		Consistency: dimensions(consistencyKeys, "dominant_color"), Motion: dimensions(motionKeys, ""),
	})
	if err != nil || seriesFail.Verdict != VerdictBackup || seriesFail.Risk != RiskSeries {
		t.Fatalf("series failure not downgraded: %#v %v", seriesFail, err)
	}
	primaryCandidate, err := reviewPass(service, series.ID, slots[1].ID, "img-primary")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.SelectPrimary(context.Background(), series.ID, slots[1].ID, primaryCandidate.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{
		CandidateID: primaryCandidate.ID, Verdict: VerdictSelected,
		Consistency: dimensions(consistencyKeys, ""), Motion: dimensions(motionKeys, "pose_motion"),
	}); err != nil {
		t.Fatal(err)
	}
	primarySlot, _ := repo.GetSlot(context.Background(), slots[1].ID)
	if primarySlot.PrimaryImageID != "" {
		t.Fatal("demoted primary image was not cleared")
	}
	_, err = service.ReviewCandidate(context.Background(), series.ID, CandidateReview{
		CandidateID: primaryCandidate.ID, ImageID: "replacement-image",
	})
	var immutable *Error
	if !errors.As(err, &immutable) || immutable.Code != "candidate_image_immutable" {
		t.Fatalf("existing candidate image should be immutable, got %v", err)
	}
	_, err = service.ReviewCandidate(context.Background(), series.ID, CandidateReview{
		SlotID: slots[2].ID, ImageID: "img-null", TriagePass: boolPtr(true), Verdict: VerdictNull,
	})
	var check *Error
	if !errors.As(err, &check) || check.Code != "null_note_required" {
		t.Fatalf("null without note should fail, got %v", err)
	}
	nullCandidate, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{
		SlotID: slots[2].ID, ImageID: "img-null", TriagePass: boolPtr(true), Verdict: VerdictNull, NullNote: "无法归类，保留原始证据",
	})
	if err != nil || nullCandidate.Verdict != VerdictNull {
		t.Fatalf("null review failed: %#v %v", nullCandidate, err)
	}
}

func quotaCandidate(verdict string, check CheckResult, reasons ...string) SlotCandidate {
	return SlotCandidate{Verdict: verdict, SeriesCheck: check, MotionCheck: CheckResult{Status: CheckPass}, RejectReasons: reasons}
}

func TestQuotaS1ThroughS6AndNullExcluded(t *testing.T) {
	pass := CheckResult{Status: CheckPass}
	fail := CheckResult{Status: CheckFail}
	tests := []struct {
		name       string
		candidates []SlotCandidate
		decision   string
		quota      int
		count      int
		nulls      int
	}{
		{"S1 filled", []SlotCandidate{quotaCandidate(VerdictSelected, pass), quotaCandidate(VerdictBackup, pass), quotaCandidate(VerdictBackup, pass), quotaCandidate(VerdictNull, CheckResult{})}, DecisionFilled, 0, 3, 1},
		{"S2 topping", []SlotCandidate{quotaCandidate(VerdictSelected, pass)}, DecisionTopping, 2, 1, 0},
		{"S3 filling", []SlotCandidate{quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复")}, DecisionFilling, 5, 7, 0},
		{"S4 fix_spec", []SlotCandidate{quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "构图普通"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "构图普通"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复")}, DecisionFixSpec, 0, 8, 0},
		{"S5 redesign precedes S4", []SlotCandidate{quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "主体错误"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复"), quotaCandidate(VerdictRejected, CheckResult{}, "重复")}, DecisionRedesign, 0, 12, 0},
		{"S6 relock", []SlotCandidate{quotaCandidate(VerdictSelected, pass), quotaCandidate(VerdictBackup, fail)}, DecisionRelock, 0, 2, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision, err := CalculateSlotDecision(test.candidates, DefaultQuotaConfig())
			if err != nil {
				t.Fatal(err)
			}
			if decision.Decision != test.decision || decision.RequestedQuota != test.quota || decision.Stats.CandidateCount != test.count || decision.Stats.NullCount != test.nulls {
				t.Fatalf("got %#v", decision)
			}
		})
	}
	// Eleven non-null candidates must not cross the twelve-candidate S5 threshold.
	candidates := make([]SlotCandidate, 11)
	for i := range candidates {
		candidates[i] = quotaCandidate(VerdictRejected, CheckResult{}, "重复")
	}
	candidates = append(candidates, quotaCandidate(VerdictNull, CheckResult{}))
	decision, err := CalculateSlotDecision(candidates, DefaultQuotaConfig())
	if err != nil || decision.Decision != DecisionFilling || decision.Stats.CandidateCount != 11 {
		t.Fatalf("null entered quota denominator: %#v %v", decision, err)
	}
}

func TestQuotaBudgetSeventyThirtyAndHardLimit(t *testing.T) {
	service, _, _, _ := fixedService()
	if _, _, err := service.CreateSeries(context.Background(), validSeriesInput()); err != nil {
		t.Fatal(err)
	}
	plan, err := service.ComputeQuotaPlan(context.Background(), DefaultQuotaConfig())
	if err != nil {
		t.Fatal(err)
	}
	byRole := map[string]int{}
	for _, item := range plan.Items {
		byRole[item.BudgetRole] += item.Quota
	}
	if plan.ActiveSeries != 2 || plan.TotalQuota != 75 || byRole[BudgetRolePrimary] != 52 || byRole[BudgetRoleSecondary] != 23 {
		t.Fatalf("70/30 allocation failed: %#v", plan)
	}
	config := DefaultQuotaConfig()
	config.Budget = 407
	if _, err := service.ComputeQuotaPlan(context.Background(), config); err == nil {
		t.Fatal("budget above 406 accepted")
	}
}

func TestPortraitSpecSafeAreasVariantsAndSwap(t *testing.T) {
	service, repo, series, slots := fixedService()
	candidate, err := reviewPass(service, series.ID, slots[0].ID, "img-primary")
	if err != nil {
		t.Fatal(err)
	}
	selected, warnings, err := service.SelectPrimary(context.Background(), series.ID, slots[0].ID, candidate.ID)
	if err != nil || selected.PrimaryImageID != "img-primary" || len(warnings) != 0 {
		t.Fatalf("primary selection failed: %#v %#v %v", selected, warnings, err)
	}
	source := BuildSlotSpec(&series, slots[0], OrientationLandscape)
	source["nested"] = map[string]any{"keep": true}
	source["composition"] = map[string]any{"layout_id": "ZL-004", "safe_areas": map[string]any{"left": 0.1}}
	rawBefore, _ := json.Marshal(source)
	portrait, err := BuildPortraitSpec(&series, slots[0], source)
	if err != nil {
		t.Fatal(err)
	}
	rawAfter, _ := json.Marshal(source)
	if string(rawBefore) != string(rawAfter) {
		t.Fatal("portrait derivation mutated source spec")
	}
	composition := portrait["composition"].(map[string]any)
	safe := composition["safe_areas"].(map[string]any)
	if portrait["orientation"] != OrientationPortrait || portrait["aspect_ratio"] != "9:16" || safe["top"] != 0.15 || safe["bottom"] != 0.20 || safe["left"] != 0.1 || composition["subject_position"] != "center_upper" || composition["layout_id"] != "ZL-004" || portrait["focal_position"] != "top" {
		t.Fatalf("portrait contract failed: %#v", portrait)
	}
	if _, exists := portrait["resolution"]; exists {
		t.Fatal("portrait spec invented a resolution")
	}
	wrongSlot := *slots[0]
	wrongSlot.ID = "slot_other"
	if _, err := BuildPortraitSpec(&series, &wrongSlot, source); err == nil {
		t.Fatal("portrait accepted a source from another slot")
	}
	wrongSource := cloneJSONMap(source)
	wrongSource["orientation"] = OrientationPortrait
	if _, err := BuildPortraitSpec(&series, slots[0], wrongSource); err == nil {
		t.Fatal("portrait accepted a non-landscape source")
	}
	result, err := service.CreatePortraitVariants(context.Background(), series.ID, map[string]map[string]any{slots[0].ID: source})
	if err != nil || len(result.Variants) != 1 || result.Variants[0].Status != "planned" || result.Variants[0].GeneratedImageID != "" {
		t.Fatalf("planned variant failed: %#v %v", result, err)
	}
	variant := result.Variants[0]
	variant.GeneratedImageID, variant.Verdict, variant.Status = "img-portrait", "pass", "generated"
	if err := repo.PutVariant(context.Background(), variant); err != nil {
		t.Fatal(err)
	}
	today, err := service.Today(context.Background())
	if err != nil || today.ReadyForMotion != 1 || today.FilledSlots != 1 {
		t.Fatalf("today readiness failed: %#v %v", today, err)
	}
	swapped, swapWarnings, err := service.SwapSlots(context.Background(), series.ID, slots[0].ID, slots[14].ID)
	if err != nil || len(swapped) != 15 {
		t.Fatalf("swap failed: %v", err)
	}
	if swapped[0].ID != slots[14].ID || swapped[14].ID != slots[0].ID || swapped[14].PrimaryImageID != "img-primary" {
		t.Fatalf("swap did not exchange slot_no only: %#v", swapped)
	}
	if len(swapWarnings) == 0 {
		t.Fatal("01/15 constraint warnings missing after incompatible swap")
	}
}

func TestPortraitValidationDoesNotPersistPartialVariants(t *testing.T) {
	service, repo, series, slots := fixedService()
	for _, index := range []int{0, 1} {
		candidate, err := reviewPass(service, series.ID, slots[index].ID, "img-"+string(rune('a'+index)))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := service.SelectPrimary(context.Background(), series.ID, slots[index].ID, candidate.ID); err != nil {
			t.Fatal(err)
		}
	}
	valid := BuildSlotSpec(&series, slots[0], OrientationLandscape)
	invalid := BuildSlotSpec(&series, slots[1], OrientationLandscape)
	invalid["color_id"] = "C-41"
	if _, err := service.CreatePortraitVariants(context.Background(), series.ID, map[string]map[string]any{
		slots[0].ID: valid, slots[1].ID: invalid,
	}); err == nil {
		t.Fatal("invalid second portrait source was accepted")
	}
	variants, err := repo.ListVariants(context.Background(), series.ID)
	if err != nil || len(variants) != 0 {
		t.Fatalf("partial portrait variants were persisted: %#v %v", variants, err)
	}
}

func TestSlotFifteenAllowsConfiguredBackView(t *testing.T) {
	_, _, _, slots := fixedService()
	backView := cloneSlot(*slots[14])
	delete(backView.Constraints, "subject_height_max")
	for _, warning := range CheckSlotConstraints(&backView) {
		if warning.Key != "subject_height_max" {
			t.Fatalf("unexpected slot 15 warning: %#v", warning)
		}
	}
	backView.Constraints["allow_back_view"] = true
	for _, warning := range CheckSlotConstraints(&backView) {
		t.Fatalf("back view should satisfy the small-figure alternative: %#v", warning)
	}
}

func TestPublishCRUDAndSeriesSummary(t *testing.T) {
	service, _, series, slots := fixedService()
	candidate, err := reviewPass(service, series.ID, slots[0].ID, "img-primary")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.SelectPrimary(context.Background(), series.ID, slots[0].ID, candidate.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{SlotID: slots[1].ID, ImageID: "img-null", TriagePass: boolPtr(true), Verdict: VerdictNull, NullNote: "证据不足"}); err != nil {
		t.Fatal(err)
	}
	publish, err := service.CreatePublish(context.Background(), Publish{SeriesID: series.ID, Platform: "抖音", PublishedAt: service.now(), VideoPath: "video/main.mp4", Views: 1000, CompletionRate: 60, Likes: 20, DMs: 2, Sales: 1})
	if err != nil || publish.Platform != "douyin" {
		t.Fatalf("create publish failed: %#v %v", publish, err)
	}
	publish.Likes, publish.DMs = 30, 3
	publish, err = service.UpdatePublish(context.Background(), publish.ID, *publish)
	if err != nil || publish.Likes != 30 {
		t.Fatalf("update publish failed: %#v %v", publish, err)
	}
	summary, err := service.SeriesSummary(context.Background(), series.ID)
	if err != nil || summary.FilledSlots != 1 || summary.PendingReview != 0 || summary.Publish.Likes != 30 || summary.Publish.DMs != 3 || summary.MotionPassRate != 1 {
		t.Fatalf("series summary failed: %#v %v", summary, err)
	}
	today, err := service.Today(context.Background())
	if err != nil || today.TodayPublications != 1 || today.Publish.Sales != 1 || today.FillRate != 1.0/15.0 {
		t.Fatalf("today summary failed: %#v %v", today, err)
	}
	items, err := service.ListPublish(context.Background(), series.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("list publish failed: %#v %v", items, err)
	}
	if err := service.DeletePublish(context.Background(), publish.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetPublish(context.Background(), publish.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted publish still exists: %v", err)
	}
}
