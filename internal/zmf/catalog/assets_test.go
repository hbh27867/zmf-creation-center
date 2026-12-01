package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestGeneratedCatalogAssetUsesRealCountsAndHasNoDanglingProductionReferences(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(projectRoot(t), "zmf-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	hub, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(hub.Data["MIGRATION_REPORT"])
	if err != nil {
		t.Fatal(err)
	}
	var report MigrationReport
	if err := json.Unmarshal(encoded, &report); err != nil {
		t.Fatal(err)
	}
	if report.SourceCounts["STYLES"] != 63 || report.SourceCounts["COLORS"] != 170 || report.SourceCounts["LAYOUTS"] != 123 || report.SourceCounts["SCENES"] != 175 || report.SourceCounts["RECIPES"] != 259 {
		t.Fatalf("asset does not describe the real R4 source: %+v", report.SourceCounts)
	}
	if len(report.ExcludedColorIDs) != 37 || len(report.ExcludedLayoutIDs) != 38 || report.MigratedCounts["COLORS"] != 133 || report.MigratedCounts["LAYOUTS"] != 85 || report.MigratedCounts["SCENES"] != 138 {
		t.Fatalf("unexpected CR/LR migration counts: %+v", report)
	}
	if len(report.NonProductionStyleIDs) == 0 || report.NegativeTextEntryCount == 0 || len(report.NegativeTextEntries) != report.NegativeTextEntryCount {
		t.Fatalf("missing non-production or negative-text report: %+v", report)
	}
	colorIDs, layoutIDs, styleRows := map[string]bool{}, map[string]bool{}, map[string]map[string]any{}
	for _, value := range hub.Rows("COLORS") {
		row := value.(map[string]any)
		id := text(row["id"])
		if strings.HasPrefix(strings.ToUpper(id), "CR") {
			t.Fatalf("retired color %s migrated", id)
		}
		colorIDs[id] = true
	}
	for _, value := range hub.Rows("LAYOUTS") {
		row := value.(map[string]any)
		id := text(row["id"])
		if strings.HasPrefix(strings.ToUpper(id), "LR") {
			t.Fatalf("retired layout %s migrated", id)
		}
		layoutIDs[id] = true
	}
	for _, value := range hub.Rows("STYLES") {
		row := value.(map[string]any)
		styleRows[text(row["number"])] = row
	}
	for _, value := range hub.Rows("RECIPES") {
		row := value.(map[string]any)
		style := styleRows[text(row["style"])]
		if style == nil || style["inProduction"] != true || !colorIDs[text(row["color"])] || !layoutIDs[text(row["layout"])] {
			t.Fatalf("dangling or non-production recipe %s", text(row["id"]))
		}
	}
	// Every reported negative sentence still exists verbatim in its source card.
	cards := map[string]map[string]map[string]any{}
	for _, collection := range []string{"STYLES", "COLORS", "LAYOUTS", "SCENES", "RECIPES"} {
		cards[collection] = map[string]map[string]any{}
		for _, value := range hub.Rows(collection) {
			row := value.(map[string]any)
			id := text(row["id"])
			if collection == "STYLES" {
				id = text(row["number"])
			}
			cards[collection][id] = row
		}
	}
	for _, entry := range report.NegativeTextEntries {
		row := cards[entry.Collection][entry.ID]
		if row == nil || text(row[entry.Field]) != entry.Text || !containsNegativeText(entry.Text) {
			t.Fatalf("negative text entry was not preserved verbatim: %+v", entry)
		}
	}
	production, err := hub.ProductionReady()
	if err != nil || len(production.Rows("RECIPES")) == 0 {
		t.Fatalf("generated production catalog is not ready: %v", err)
	}
}

func TestSlotAndReasonAssetsMatchContracts(t *testing.T) {
	root := projectRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "ZMF_SLOT_TEMPLATE.json"))
	if err != nil {
		t.Fatal(err)
	}
	var template struct {
		DurationSeconds int `json:"duration_seconds"`
		Slots           []struct {
			SlotNo         int            `json:"slot_no"`
			Start          int            `json:"start_seconds"`
			End            int            `json:"end_seconds"`
			Role           string         `json:"role"`
			CameraMove     string         `json:"camera_move"`
			MotionElements []string       `json:"motion_elements"`
			Constraints    map[string]any `json:"constraints"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(raw, &template); err != nil {
		t.Fatal(err)
	}
	if template.DurationSeconds != 60 || len(template.Slots) != 15 {
		t.Fatalf("slot template duration/count mismatch: %+v", template)
	}
	for i, slot := range template.Slots {
		if slot.SlotNo != i+1 || slot.Start != i*4 || slot.End != (i+1)*4 || slot.Role == "" || slot.CameraMove == "" || len(slot.MotionElements) == 0 {
			t.Fatalf("slot %d does not match §2.2: %+v", i+1, slot)
		}
	}
	if template.Slots[0].Constraints["subject_height_min"] != 0.30 || template.Slots[0].Constraints["top_safe_area"] != 0.33 || template.Slots[7].Constraints["impact"] != true || template.Slots[14].Constraints["subject_height_max"] != 0.25 || template.Slots[14].Constraints["mood"] != "calm" {
		t.Fatalf("hard slot constraints missing: %+v", template.Slots)
	}

	raw, err = os.ReadFile(filepath.Join(root, "ZMF_REASON_MAP.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reasons struct {
		Reasons []struct {
			Reason           string `json:"reason"`
			Responsibility   string `json:"responsibility"`
			Track            string `json:"track"`
			CountsAsCompiler bool   `json:"counts_as_compiler"`
		} `json:"reasons"`
	}
	if err := json.Unmarshal(raw, &reasons); err != nil {
		t.Fatal(err)
	}
	want := []string{"重复", "无效风景", "背景抢主体", "主体太小", "主体错误", "动作错误", "构图普通", "色彩失败", "国风不足", "风格漂移", "人物异常", "材质廉价", "缺视觉钩子", "留白不合格", "分辨率或画质不足", "平台安全风险"}
	if len(reasons.Reasons) != 16 {
		t.Fatalf("reason map has %d entries", len(reasons.Reasons))
	}
	for i, reason := range reasons.Reasons {
		if reason.Reason != want[i] || reason.Responsibility == "" || reason.Track == "" || reason.CountsAsCompiler != (reason.Responsibility == "compiler") {
			t.Fatalf("reason mapping mismatch at %d: %+v", i, reason)
		}
	}
}
