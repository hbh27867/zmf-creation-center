package catalog

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type NegativeTextEntry struct {
	Collection string `json:"collection"`
	ID         string `json:"id"`
	Field      string `json:"field"`
	Text       string `json:"text"`
}

type MigrationReport struct {
	SourceVersion          string              `json:"sourceVersion"`
	SchemaVersion          int                 `json:"schemaVersion"`
	SourceCounts           map[string]int      `json:"sourceCounts"`
	MigratedCounts         map[string]int      `json:"migratedCounts"`
	ExcludedColorIDs       []string            `json:"excludedColorIds"`
	ExcludedLayoutIDs      []string            `json:"excludedLayoutIds"`
	NonProductionStyleIDs  []string            `json:"nonProductionStyleIds"`
	BlockedStyleIDs        []string            `json:"blockedStyleIds"`
	RemovedRecipeIDs       []string            `json:"removedRecipeIds"`
	RemovedSceneIDs        []string            `json:"removedSceneIds"`
	NegativeTextEntryCount int                 `json:"negativeTextEntryCount"`
	NegativeTextEntries    []NegativeTextEntry `json:"negativeTextEntries"`
}

var negativeMarkers = []string{"不", "无", "避免", "禁止", "不能", "不要", "去掉", "而非", "并非"}

// MigrateJS converts the real R4 gallery assignment into the v2 JSON hub. It
// preserves source text verbatim (including negative constraints), filters the
// explicitly retired CR*/LR* families, and marks non-production styles rather
// than silently presenting them as usable production references.
func MigrateJS(raw []byte) (*Hub, error) {
	source, err := ParseJS(raw)
	if err != nil {
		return nil, err
	}
	return MigrateHub(source)
}

func MigrateHub(source *Hub) (*Hub, error) {
	if source == nil {
		return nil, fmt.Errorf("目录为空")
	}
	data := deepCloneMap(source.Data)
	report := MigrationReport{
		SourceVersion: text(data["VERSION"]), SchemaVersion: 2,
		SourceCounts: map[string]int{}, MigratedCounts: map[string]int{},
		ExcludedColorIDs: []string{}, ExcludedLayoutIDs: []string{},
		NonProductionStyleIDs: []string{}, BlockedStyleIDs: []string{},
		RemovedRecipeIDs: []string{}, RemovedSceneIDs: []string{}, NegativeTextEntries: []NegativeTextEntry{},
	}
	for _, key := range []string{"STYLES", "COLORS", "LAYOUTS", "SCENES", "RECIPES"} {
		report.SourceCounts[key] = len(source.Rows(key))
	}

	colorIDs := map[string]bool{}
	colors := make([]any, 0)
	for _, value := range data["COLORS"].([]any) {
		row := value.(map[string]any)
		id := text(row["id"])
		if strings.HasPrefix(strings.ToUpper(id), "CR") {
			report.ExcludedColorIDs = append(report.ExcludedColorIDs, id)
			continue
		}
		prepareCard(row, "COLORS", id)
		colors = append(colors, row)
		colorIDs[id] = true
	}
	data["COLORS"] = colors

	layoutIDs := map[string]bool{}
	layouts := make([]any, 0)
	for _, value := range data["LAYOUTS"].([]any) {
		row := value.(map[string]any)
		id := text(row["id"])
		if strings.HasPrefix(strings.ToUpper(id), "LR") {
			report.ExcludedLayoutIDs = append(report.ExcludedLayoutIDs, id)
			continue
		}
		prepareCard(row, "LAYOUTS", id)
		layouts = append(layouts, row)
		layoutIDs[id] = true
	}
	data["LAYOUTS"] = layouts

	styleIDs := map[string]bool{}
	productionStyles := map[string]bool{}
	styles := make([]any, 0, len(data["STYLES"].([]any)))
	for _, value := range data["STYLES"].([]any) {
		row := value.(map[string]any)
		id := text(row["number"])
		prepareCard(row, "STYLES", id)
		notes, ok := row["curation_notes"].([]any)
		if !ok {
			notes = []any{}
			row["curation_notes"] = notes
		}
		nonProduction := IsBlockedStyle(id) || isNonProductionStyle(row)
		row["inProduction"] = !nonProduction
		if nonProduction {
			report.NonProductionStyleIDs = append(report.NonProductionStyleIDs, id)
		} else {
			productionStyles[id] = true
		}
		if IsBlockedStyle(id) {
			report.BlockedStyleIDs = append(report.BlockedStyleIDs, id)
		}
		styleIDs[id] = true
		styles = append(styles, row)
	}
	data["STYLES"] = styles

	sceneIDs := map[string]bool{}
	scenes := make([]any, 0)
	for _, value := range data["SCENES"].([]any) {
		row := value.(map[string]any)
		id := text(row["id"])
		palette := text(row["pal"])
		// Some scene palettes are descriptive prose rather than IDs. Only the
		// retired CR family is removed; prose such as "CC-C009 实测调色板" stays.
		if strings.HasPrefix(strings.ToUpper(palette), "CR") && !colorIDs[palette] {
			report.RemovedSceneIDs = append(report.RemovedSceneIDs, id)
			continue
		}
		prepareCard(row, "SCENES", id)
		scenes = append(scenes, row)
		sceneIDs[id] = true
	}
	data["SCENES"] = scenes

	denied := map[string]bool{}
	for _, sourceID := range stringSlice(data["EXCLUDED_SOURCES"]) {
		denied[sourceID] = true
	}
	recipes := make([]any, 0)
	for _, value := range data["RECIPES"].([]any) {
		row := value.(map[string]any)
		id := text(row["id"])
		valid := productionStyles[text(row["style"])] && colorIDs[text(row["color"])] && layoutIDs[text(row["layout"])]
		scene := text(row["scene_id"])
		if scene == "" {
			scene = id
		}
		valid = valid && (scene == "" || sceneIDs[scene])
		for _, sourceID := range stringSlice(row["sources"]) {
			if denied[sourceID] {
				valid = false
			}
		}
		if !valid {
			report.RemovedRecipeIDs = append(report.RemovedRecipeIDs, id)
			continue
		}
		row["inProduction"] = true
		recipes = append(recipes, row)
	}
	data["RECIPES"] = recipes

	lamps := map[string]any{}
	for id, value := range data["LAMP"].(map[string]any) {
		if colorIDs[id] {
			lamps[id] = value
		}
	}
	data["LAMP"] = lamps
	guides := map[string]any{}
	for id, value := range data["COMPGUIDE"].(map[string]any) {
		if layoutIDs[id] {
			guides[id] = value
		}
	}
	data["COMPGUIDE"] = guides

	for _, key := range []string{"STYLES", "COLORS", "LAYOUTS", "SCENES", "RECIPES"} {
		report.MigratedCounts[key] = len(data[key].([]any))
	}
	for _, key := range []string{"STYLES", "COLORS", "LAYOUTS", "SCENES", "RECIPES"} {
		for _, value := range data[key].([]any) {
			row := value.(map[string]any)
			id := text(row["number"])
			if key != "STYLES" {
				id = text(row["id"])
			}
			keys := make([]string, 0, len(row))
			for field := range row {
				if field != "MIGRATION_REPORT" && field != "NEGATIVE_TEXT_ENTRIES" {
					keys = append(keys, field)
				}
			}
			sort.Strings(keys)
			for _, field := range keys {
				value, ok := row[field].(string)
				if ok && containsNegativeText(value) {
					report.NegativeTextEntries = append(report.NegativeTextEntries, NegativeTextEntry{Collection: key, ID: id, Field: field, Text: value})
				}
			}
		}
	}
	report.NegativeTextEntryCount = len(report.NegativeTextEntries)
	reportValue, err := jsonCompatible(report)
	if err != nil {
		return nil, err
	}
	entriesValue, err := jsonCompatible(report.NegativeTextEntries)
	if err != nil {
		return nil, err
	}
	data["SCHEMA_VERSION"] = 2
	data["MIGRATION_REPORT"] = reportValue
	data["NEGATIVE_TEXT_ENTRIES"] = entriesValue
	return New(data)
}

func jsonCompatible(value any) (any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var out any
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func prepareCard(row map[string]any, collection, id string) {
	row["status"] = nil
	row["representative_image_id"] = nil
	row["motion_pass_rate"] = nil
	row["catalog_collection"] = collection
	row["catalog_id"] = id
}

func isNonProductionStyle(row map[string]any) bool {
	for _, field := range []string{"number", "generation_name", "name", "traits", "traits_raw", "description", "production_status", "status"} {
		value := strings.ToLower(text(row[field]))
		for _, marker := range []string{"摄影", "数字合成", "数字绘景", "科幻", "无笔触", "photograph", "photoreal", "photo-real", "digital matte", "digital composit", "sci-fi", "science fiction", "realistic", "realism", "non-production", "nonproduction", "disabled", "retired"} {
			if strings.Contains(value, marker) {
				return true
			}
		}
	}
	if value, ok := row["inProduction"].(bool); ok && !value {
		return true
	}
	return false
}

func containsNegativeText(value string) bool {
	for _, marker := range negativeMarkers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func deepCloneMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = deepCloneValue(value)
	}
	return out
}

func deepCloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return deepCloneMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = deepCloneValue(item)
		}
		return out
	default:
		return value
	}
}

// ProductionReady returns the filtered production pool only when every
// recipe resolves to a production style, retained color/layout/scene, and an
// allowed source. It never upgrades a candidate recipe's auto flag.
func (h *Hub) ProductionReady() (*Hub, error) {
	if h == nil {
		return nil, fmt.Errorf("目录为空")
	}
	active, err := h.Active(nil)
	if err != nil {
		return nil, err
	}
	if len(active.Rows("RECIPES")) == 0 {
		return nil, fmt.Errorf("生产图鉴没有可用配方")
	}
	styles, colors, layouts, scenes := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, value := range active.Rows("STYLES") {
		row := value.(map[string]any)
		id := text(row["number"])
		if ready, exists := row["inProduction"].(bool); exists && !ready {
			return nil, fmt.Errorf("生产配方引用非生产风格 %s", id)
		}
		styles[id] = true
	}
	for _, value := range active.Rows("COLORS") {
		colors[text(value.(map[string]any)["id"])] = true
	}
	for _, value := range active.Rows("LAYOUTS") {
		layouts[text(value.(map[string]any)["id"])] = true
	}
	for _, value := range active.Rows("SCENES") {
		scenes[text(value.(map[string]any)["id"])] = true
	}
	for _, value := range active.Rows("RECIPES") {
		row := value.(map[string]any)
		id := text(row["id"])
		if !styles[text(row["style"])] || !colors[text(row["color"])] || !layouts[text(row["layout"])] {
			return nil, fmt.Errorf("生产配方 %s 含悬空四库引用", id)
		}
		scene := text(row["scene_id"])
		if scene == "" {
			scene = id
		}
		if !scenes[scene] {
			return nil, fmt.Errorf("生产配方 %s 含悬空场景引用", id)
		}
	}
	return active, nil
}
