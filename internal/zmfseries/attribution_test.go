package zmfseries

import (
	"encoding/json"
	"testing"
)

func TestBuildAttributionExcludesNullAndNeverMergesSegments(t *testing.T) {
	records := []AttributionRecord{
		{Verdict: VerdictSelected, Recipe: "R-1", Style: "ZM-R2-L", Color: "C-40", Layout: "ZL-004", Scene: "s1", Series: "series", Slot: "01", WorkflowHash: "w1", PoolRevision: "p1"},
		{Verdict: VerdictRejected, RejectReasons: []string{"重复", "国风不足", ""}, Recipe: "R-1", Style: "ZM-R2-L", Color: "C-40", Layout: "ZL-004", Scene: "s1", Series: "series", Slot: "02", WorkflowHash: "w1", PoolRevision: "p1"},
		{Verdict: VerdictNull, Recipe: "R-1", WorkflowHash: "w1", PoolRevision: "p1"},
		{Verdict: "", Recipe: "R-1", WorkflowHash: "w1", PoolRevision: "p1"},
		{Verdict: "pending", Recipe: "R-1", WorkflowHash: "w1", PoolRevision: "p1"},
		{Verdict: "alternate", Recipe: "R-1", WorkflowHash: "w1", PoolRevision: "p1"},
		{Verdict: VerdictSelected, Recipe: "R-2", Style: "ZM-R3-L", WorkflowHash: "w2", PoolRevision: "p1"},
		{Verdict: VerdictSelected, Recipe: "R-1", Style: "ZM-R2-L", WorkflowHash: "w1", PoolRevision: "p2"},
		{Verdict: VerdictRejected, RejectReasons: []string{"重复"}, WorkflowHash: "w1", PoolRevision: "p1"},
	}
	segments := BuildAttribution(records)
	if len(segments) != 3 {
		t.Fatalf("segments=%+v", segments)
	}
	if segments[0].WorkflowHash != "w1" || segments[0].PoolRevision != "p1" || segments[1].WorkflowHash != "w1" || segments[1].PoolRevision != "p2" || segments[2].WorkflowHash != "w2" || segments[2].PoolRevision != "p1" {
		t.Fatalf("segments not sorted by workflow_hash + pool_revision: %+v", segments)
	}
	dimensions := segments[0].Dimensions
	if len(dimensions) != 7 {
		t.Fatalf("dimensions=%v", dimensions)
	}
	recipe := dimensions[AttributionByRecipe]["R-1"]
	if recipe.Total != 3 || recipe.Selected != 1 || recipe.Backup != 1 || recipe.Rejected != 1 || recipe.SelectionRate != 1.0/3 || recipe.CandidateRate != 2.0/3 {
		t.Fatalf("R-1 bucket=%+v", recipe)
	}
	if recipe.Reasons["重复"] != 1 || recipe.Reasons["国风不足"] != 1 || len(recipe.Reasons) != 2 {
		t.Fatalf("R-1 reasons=%v", recipe.Reasons)
	}
	unknown := dimensions[AttributionByRecipe]["unknown"]
	if unknown.Total != 1 || unknown.Rejected != 1 || unknown.Reasons["重复"] != 1 {
		t.Fatalf("unknown bucket=%+v", unknown)
	}
	slot := dimensions[AttributionBySlot]
	if slot["01"].Total != 1 || slot["01"].SelectionRate != 1 || slot["02"].Total != 1 || slot["02"].Rejected != 1 || slot["unknown"].Total != 2 {
		t.Fatalf("byslot=%+v", slot)
	}
	if dimensions[AttributionByStyle]["ZM-R2-L"].Total != 2 || dimensions[AttributionByColor]["C-40"].Total != 2 || dimensions[AttributionByLayout]["ZL-004"].Total != 2 || dimensions[AttributionByScene]["s1"].Total != 2 || dimensions[AttributionBySeries]["series"].Total != 2 {
		t.Fatalf("five legacy dimensions=%+v", dimensions)
	}
	if _, merged := segments[0].Dimensions[AttributionByStyle]["ZM-R3-L"]; merged {
		t.Fatal("style from w2 merged into w1")
	}
	if _, merged := segments[1].Dimensions[AttributionByRecipe]["R-2"]; merged {
		t.Fatal("pool revision p2 merged with p1")
	}
	if segments[2].Dimensions[AttributionByRecipe]["R-2"].Total != 1 || len(segments[2].Dimensions[AttributionByStyle]["unknown"].Reasons) != 0 {
		t.Fatalf("w2 segment=%+v", segments[2])
	}
	raw, _ := json.Marshal(segments[0])
	var wire struct {
		Dimensions map[string]map[string]struct {
			Selected      int            `json:"selected"`
			Backup        int            `json:"backup"`
			Rejected      int            `json:"rejected"`
			Total         int            `json:"total"`
			SelectionRate float64        `json:"selection_rate"`
			CandidateRate float64        `json:"candidate_rate"`
			Reasons       map[string]int `json:"reasons"`
		} `json:"dimensions"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Dimensions[AttributionByRecipe]["R-1"].CandidateRate != 2.0/3 || wire.Dimensions[AttributionByRecipe]["R-1"].Reasons["重复"] != 1 {
		t.Fatalf("json shape=%s", raw)
	}
	if got := BuildAttribution(nil); len(got) != 0 {
		t.Fatalf("empty input produced %d segments", len(got))
	}
	if got := BuildAttribution([]AttributionRecord{{Verdict: VerdictNull}, {Verdict: ""}}); len(got) != 0 {
		t.Fatalf("null-only input produced %d segments", len(got))
	}
}
