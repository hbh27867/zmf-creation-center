package compile

import (
	"fmt"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

type Request struct {
	Body             map[string]any
	Hub              *catalog.Hub
	ModelProfileHash string
	CheckContract    bool
}

func Do(request Request) (spec.Result, error) {
	body := request.Body
	if body == nil {
		return spec.Result{}, requestError("请求体必须是 JSON 对象", "", nil)
	}
	if legacy, _ := body["legacy_prompt"].(bool); legacy {
		return spec.Result{}, migrationError("legacy_prompt 旁路已关闭；旧文本必须先迁移为 WallpaperSpec", "legacy_prompt", nil)
	}
	if raw, exists := body["spec"]; exists && raw != nil {
		input, ok := raw.(map[string]any)
		if !ok {
			return spec.Result{}, requestError("WallpaperSpec 必须是 JSON 对象", "", nil)
		}
		return spec.Compile(input, request.Hub, request.ModelProfileHash, text(body["output_mode"]), request.CheckContract)
	}
	prompt, ok := body["prompt"].(string)
	if !ok || strings.TrimSpace(prompt) == "" {
		return spec.Result{}, requestError("提示词为空", "", nil)
	}
	input, err := Normalize(NormalizeOptions{
		Prompt: prompt, Hub: request.Hub,
		RecipeID:         stringOr(body["recipe"], "manual"),
		PoolRevision:     stringOr(body["pool_revision"], request.Hub.String("POOL_REVISION")),
		ModelProfileHash: request.ModelProfileHash,
		SourceAssetID:    text(body["source_asset_id"]),
		ThemeID:          optionalText(body["theme_id"]), Fields: body,
	})
	if err != nil {
		return spec.Result{}, err
	}
	return spec.Compile(input, request.Hub, request.ModelProfileHash, text(body["output_mode"]), request.CheckContract)
}

type NormalizeOptions struct {
	Prompt           string
	Hub              *catalog.Hub
	RecipeID         string
	PoolRevision     string
	ModelProfileHash string
	SourceAssetID    string
	ThemeID          string
	Fields           map[string]any
}

func Normalize(options NormalizeOptions) (map[string]any, error) {
	textPrompt, err := spec.CleanText(options.Prompt, "prompt", 4000)
	if err != nil {
		return nil, err
	}
	fields := options.Fields
	if fields == nil {
		fields = map[string]any{}
	}
	recipeID := options.RecipeID
	if recipeID == "" {
		recipeID = "manual"
	}
	recipe := findRecipe(options.Hub, recipeID)
	if recipeID != "manual" && (recipe == nil || !boolean(recipe["auto"])) {
		return nil, migrationError("配方不存在、已暂停或已移出生产池："+recipeID, "recipe_id", nil)
	}
	var subjectDefault, appearanceDefault, actionDefault, relationDefault, hookDefault string
	var styleDefault, colorDefault, layoutDefault string
	var scaleDefault any = 60
	sourceDefault := []any{}
	themeDefault := recipeID
	if recipe != nil {
		missing := make([]string, 0)
		for _, field := range []string{"hero_subject", "hero_action", "hero_relation", "visual_hook"} {
			value, ok := fields[field].(string)
			if !ok || strings.TrimSpace(value) == "" {
				missing = append(missing, field)
			}
		}
		if len(missing) > 0 {
			sources := suppliedSources(fields)
			if len(sources) == 0 {
				sources = sourceTexts(recipeSources(recipe))
			}
			return nil, migrationError("旧文本缺少结构化字段，标记 migration_review_required："+strings.Join(missing, ", "), missing[0], sources)
		}
		subjectDefault = text(recipe["title"])
		if subjectDefault == "" {
			subjectDefault = textPrompt
		}
		appearanceDefault = textPrompt
		actionDefault, relationDefault = "静立", "主体与场景形成稳定重心"
		hookDefault = subjectDefault + "的独特轮廓作为唯一视觉焦点"
		styleDefault, colorDefault, layoutDefault = text(recipe["style"]), text(recipe["color"]), text(recipe["layout"])
		if layoutDefault == "ZL-003" {
			scaleDefault = 10
		}
		sourceDefault = recipeSources(recipe)
		themeDefault = text(recipe["series"])
		if themeDefault == "" {
			themeDefault = recipeID
		}
	} else {
		for _, field := range []string{
			"hero_subject", "hero_appearance", "hero_action", "hero_relation", "visual_hook",
			"style_id", "color_id", "layout_id", "focal_scale", "focal_position", "quiet_zone", "source_asset_ids",
		} {
			if _, exists := fields[field]; !exists {
				return nil, migrationError("旧文本缺少结构化字段，标记 migration_review_required："+field, field, suppliedSources(fields))
			}
		}
		subjectDefault, appearanceDefault = text(fields["hero_subject"]), text(fields["hero_appearance"])
		actionDefault, relationDefault = text(fields["hero_action"]), text(fields["hero_relation"])
		hookDefault = text(fields["visual_hook"])
		styleDefault, colorDefault, layoutDefault = text(fields["style_id"]), text(fields["color_id"]), text(fields["layout_id"])
		scaleDefault = fields["focal_scale"]
		sourceDefault, _ = fields["source_asset_ids"].([]any)
		themeDefault = options.ThemeID
		if themeDefault == "" {
			themeDefault = text(fields["theme_id"])
		}
		if themeDefault == "" {
			themeDefault = recipeID
		}
	}
	sourceIDs := append([]any{}, sourceDefault...)
	if supplied, ok := fields["source_asset_ids"].([]any); ok && len(supplied) > 0 {
		sourceIDs = append([]any{}, supplied...)
	}
	if options.SourceAssetID != "" && !containsString(sourceIDs, options.SourceAssetID) {
		sourceIDs = append(sourceIDs, options.SourceAssetID)
	}
	colorID := valueOr(fields["color_id"], colorDefault)
	sourceHash, err := options.Hub.SourceDataHash()
	if err != nil {
		return nil, err
	}
	poolRevision := options.PoolRevision
	if poolRevision == "" {
		poolRevision = "manual"
	}
	cleanField := func(field string, fallback any, limit int) (string, error) {
		value := fields[field]
		if value == nil || value == "" {
			value = fallback
		}
		return spec.CleanText(value, field, limit)
	}
	heroSubject, err := cleanField("hero_subject", subjectDefault, 160)
	if err != nil {
		return nil, err
	}
	heroAppearance, err := cleanField("hero_appearance", appearanceDefault, 300)
	if err != nil {
		return nil, err
	}
	heroAction, err := cleanField("hero_action", actionDefault, 160)
	if err != nil {
		return nil, err
	}
	heroRelation, err := cleanField("hero_relation", relationDefault, 160)
	if err != nil {
		return nil, err
	}
	visualHook, err := cleanField("visual_hook", hookDefault, 300)
	if err != nil {
		return nil, err
	}
	themeID := options.ThemeID
	if themeID == "" {
		themeID = text(fields["theme_id"])
	}
	if themeID == "" {
		themeID = themeDefault
	}
	result := map[string]any{
		"theme_id":     themeID,
		"hero_subject": heroSubject, "hero_appearance": heroAppearance,
		"hero_action": heroAction, "hero_relation": heroRelation,
		"focal_scale":            valueOr(fields["focal_scale"], scaleDefault),
		"focal_position":         valueOr(fields["focal_position"], "center"),
		"visual_hook":            visualHook,
		"layout_id":              valueOr(fields["layout_id"], layoutDefault),
		"color_id":               colorID,
		"lamp":                   fields["lamp"],
		"style_id":               valueOr(fields["style_id"], styleDefault),
		"quiet_zone":             valueOr(fields["quiet_zone"], "top"),
		"supporting_environment": valueOr(fields["supporting_environment"], []any{}),
		"conditional_avoid":      valueOr(fields["conditional_avoid"], []any{}),
		"recipe_id":              recipeID, "pool_revision": poolRevision,
		"compiler_version": spec.CompilerVersion, "model_profile_hash": options.ModelProfileHash,
		"source_data_hash": sourceHash, "source_asset_ids": sourceIDs,
	}
	for _, optional := range []string{"output_mode", "subject_type"} {
		if value, exists := fields[optional]; exists {
			result[optional] = value
		}
	}
	return result, nil
}

func FromRecipe(hub *catalog.Hub, recipe map[string]any, theme, modelProfileHash string) (map[string]any, error) {
	if recipe == nil {
		return nil, fmt.Errorf("配方不能为空")
	}
	styleID, colorID, layoutID := text(recipe["style"]), text(recipe["color"]), text(recipe["layout"])
	if catalog.IsBlockedStyle(styleID) {
		return nil, fmt.Errorf("配方 %s 使用已停产风格 %s", text(recipe["id"]), styleID)
	}
	subject, err := spec.CleanText(valueOr(recipe["title"], theme), "hero_subject", 160)
	if err != nil {
		return nil, err
	}
	appearance, err := spec.CleanText(theme, "hero_appearance", 300)
	if err != nil {
		return nil, err
	}
	scale := any(60)
	if layoutID == "ZL-003" {
		scale = 10
	}
	sourceHash, err := hub.SourceDataHash()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"theme_id":     valueOr(recipe["series"], text(recipe["id"])),
		"hero_subject": subject, "hero_appearance": appearance,
		"hero_action": "静立", "hero_relation": "主体与场景形成稳定重心",
		"focal_scale": scale, "focal_position": "center",
		"visual_hook": subject + "的独特轮廓作为唯一视觉焦点",
		"layout_id":   layoutID, "color_id": colorID, "lamp": nil, "style_id": styleID,
		"quiet_zone": "top", "supporting_environment": []any{}, "conditional_avoid": []any{},
		"recipe_id": recipe["id"], "pool_revision": valueOr(hub.Data["POOL_REVISION"], "manual"),
		"compiler_version": spec.CompilerVersion, "model_profile_hash": modelProfileHash,
		"source_data_hash": sourceHash, "source_asset_ids": recipeSources(recipe),
	}, nil
}

func findRecipe(hub *catalog.Hub, id string) map[string]any {
	for _, value := range hub.Rows("RECIPES") {
		if recipe, ok := value.(map[string]any); ok && text(recipe["id"]) == id {
			return recipe
		}
	}
	return nil
}

func recipeSources(recipe map[string]any) []any {
	if sources, ok := recipe["sources"].([]any); ok && len(sources) > 0 {
		return append([]any{}, sources...)
	}
	if source := text(recipe["source"]); source != "" {
		return []any{source}
	}
	return []any{}
}

func containsString(values []any, wanted string) bool {
	for _, value := range values {
		if text(value) == wanted {
			return true
		}
	}
	return false
}

func boolean(value any) bool {
	result, _ := value.(bool)
	return result
}

func text(value any) string {
	result, _ := value.(string)
	return result
}

func optionalText(value any) string {
	if value == nil {
		return ""
	}
	return text(value)
}

func valueOr(value, fallback any) any {
	if value == nil || value == "" {
		return fallback
	}
	return value
}

func stringOr(value any, fallback string) string {
	if text(value) != "" {
		return text(value)
	}
	return fallback
}

func requestError(message, field string, sources []string) error {
	if sources == nil {
		sources = []string{}
	}
	return &spec.Error{Message: message, Code: "invalid_spec", Field: field, SourceIDs: sources}
}

func migrationError(message, field string, sources []string) error {
	if sources == nil {
		sources = []string{}
	}
	return &spec.Error{Message: message, Code: "migration_review_required", Field: field, SourceIDs: sources}
}

func suppliedSources(fields map[string]any) []string {
	rows, _ := fields["source_asset_ids"].([]any)
	if len(rows) > 0 {
		return sourceTexts(rows)
	}
	if source := text(fields["source_asset_id"]); source != "" {
		return []string{source}
	}
	return []string{}
}

func sourceTexts(rows []any) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if value := text(row); value != "" {
			out = append(out, value)
		}
	}
	return out
}
