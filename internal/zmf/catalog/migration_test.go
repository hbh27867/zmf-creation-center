package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func migrationFixture(t *testing.T) []byte {
	t.Helper()
	style := func(id, name, traits string) map[string]any {
		return map[string]any{"number": id, "generation_name": name, "traits": traits, "curation_notes": []any{"保留原句：不新增人物"}}
	}
	recipe := func(id, style, color, layout string, sources ...string) map[string]any {
		sourceValues := make([]any, len(sources))
		for i, source := range sources {
			sourceValues[i] = source
		}
		return map[string]any{"id": id, "style": style, "color": color, "layout": layout, "sources": sourceValues, "auto": true, "status": "候选"}
	}
	data := map[string]any{
		"VERSION": "test-R4",
		"STYLES": []any{
			style("S-1", "生产国风", "保留笔触，不新增人物"),
			style("S-PHOTO", "Sci-fi photography", "photographic rendering"),
			style("ST-002", "blocked", "style"),
		},
		"COLORS": []any{
			map[string]any{"id": "C-1", "name_zh": "青", "prompt_zh": "不要整片染金"},
			map[string]any{"id": "CR-1", "name_zh": " retired"},
		},
		"LAYOUTS": []any{
			map[string]any{"id": "L-1", "name": "中轴", "full_prompt": "避免主体压脸"},
			map[string]any{"id": "LR-1", "name": "retired"},
		},
		"SCENES": []any{
			map[string]any{"id": "Z-1", "pal": "C-1", "prompt": "云层缓慢流动"},
			map[string]any{"id": "Z-CR", "pal": "CR-1"},
			map[string]any{"id": "Z-DESC", "pal": "CC-C009 实测调色板 S11"},
		},
		"RECIPES": []any{
			recipe("Z-1", "S-1", "C-1", "L-1", "good"),
			recipe("Z-P", "S-PHOTO", "C-1", "L-1", "good"),
			recipe("Z-B", "ST-002", "C-1", "L-1", "good"),
			recipe("Z-CR", "S-1", "CR-1", "L-1", "good"),
			recipe("Z-LR", "S-1", "C-1", "LR-1", "good"),
			recipe("Z-DENIED", "S-1", "C-1", "L-1", "bad"),
		},
		"LAMP":             map[string]any{"C-1": map[string]any{"name": "灯"}, "CR-1": map[string]any{"name": "retired"}},
		"COMPGUIDE":        map[string]any{"L-1": map[string]any{"name": "构图"}, "LR-1": map[string]any{"name": "retired"}},
		"EXCLUDED_SOURCES": []any{"bad"},
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte("\xef\xbb\xbfconst ZMF_DATA = "), raw...)
}

func TestMigrateJSPreservesNegativeTextAndFiltersRetiredReferences(t *testing.T) {
	hub, err := MigrateJS(migrationFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(hub.Rows("STYLES")) != 3 || len(hub.Rows("COLORS")) != 1 || len(hub.Rows("LAYOUTS")) != 1 || len(hub.Rows("SCENES")) != 2 || len(hub.Rows("RECIPES")) != 1 {
		t.Fatalf("unexpected migrated counts: styles=%d colors=%d layouts=%d scenes=%d recipes=%d", len(hub.Rows("STYLES")), len(hub.Rows("COLORS")), len(hub.Rows("LAYOUTS")), len(hub.Rows("SCENES")), len(hub.Rows("RECIPES")))
	}
	styles := map[string]map[string]any{}
	for _, value := range hub.Rows("STYLES") {
		row := value.(map[string]any)
		styles[text(row["number"])] = row
	}
	if styles["S-1"]["traits"] != "保留笔触，不新增人物" {
		t.Fatalf("negative source sentence changed: %v", styles["S-1"]["traits"])
	}
	if styles["S-PHOTO"]["inProduction"] != false || styles["ST-002"]["inProduction"] != false || styles["S-1"]["inProduction"] != true {
		t.Fatalf("production flags incorrect: %+v", styles)
	}
	for _, row := range styles {
		for _, field := range []string{"status", "representative_image_id", "motion_pass_rate"} {
			value, exists := row[field]
			if !exists || value != nil {
				t.Fatalf("card field %s must initially be null: %+v", field, row)
			}
		}
	}
	if len(styles["S-1"]["curation_notes"].([]any)) != 1 {
		t.Fatal("curation notes were not kept in an independent field")
	}
	lamps := hub.Data["LAMP"].(map[string]any)
	guides := hub.Data["COMPGUIDE"].(map[string]any)
	if len(lamps) != 1 || len(guides) != 1 {
		t.Fatalf("retired LAMP/COMPGUIDE references remain: %v %v", lamps, guides)
	}
	production, err := hub.ProductionReady()
	if err != nil || len(production.Rows("RECIPES")) != 1 {
		t.Fatalf("production readiness failed: %v", err)
	}
	encoded, err := CanonicalJSON(hub.Data, false)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip, err := Parse(encoded)
	if err != nil || len(roundTrip.Rows("RECIPES")) != 1 {
		t.Fatalf("migrated hub is not round-trippable: %v", err)
	}
}

func TestProductionReadyRejectsNonProductionStyleReference(t *testing.T) {
	source, err := ParseJS(migrationFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range source.Rows("STYLES") {
		row := value.(map[string]any)
		if text(row["number"]) == "S-PHOTO" {
			row["inProduction"] = false
		}
	}
	source.Data["RECIPES"] = []any{source.Rows("RECIPES")[1]}
	if _, err := source.ProductionReady(); err == nil || !strings.Contains(err.Error(), "非生产风格") {
		t.Fatalf("non-production recipe passed readiness: %v", err)
	}
}
