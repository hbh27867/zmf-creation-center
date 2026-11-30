package resolve

import (
	"fmt"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/compile"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
)

func Item(item map[string]any, hub *catalog.Hub, modelHash, outputMode string, index int) (map[string]any, error) {
	prefix := fmt.Sprintf("items[%d].", index)
	if item == nil {
		return nil, invalid("生成主题必须是对象", prefix)
	}
	if value, exists := item["directPrompt"]; exists && value != nil && value != false {
		return nil, invalid("directPrompt 旁路已关闭；请提交原始创作字段", prefix+"directPrompt")
	}
	if _, exists := item["prompt"]; exists {
		return nil, invalid("prompt 旁路已关闭；请将创作描述放入 theme", prefix+"prompt")
	}
	if raw, exists := item["spec"]; exists && raw != nil {
		input, ok := raw.(map[string]any)
		if !ok {
			return nil, invalid("spec 必须是对象", prefix+"spec")
		}
		return input, nil
	}
	theme, err := spec.CleanText(item["theme"], prefix+"theme", 300)
	if err != nil {
		return nil, fieldError(err, prefix)
	}
	recipeID := text(item["recipe_id"])
	if recipeID == "" {
		recipeID = text(item["recipeId"])
	}
	recipe := findRecipe(hub, recipeID)
	if recipeID != "" && recipe == nil {
		return nil, invalid("配方不存在、已暂停或已移出生产池："+recipeID, prefix+"recipe_id")
	}
	if recipeID == "" && text(item["style"]) != "" {
		matches := recipesForStyle(hub, text(item["style"]))
		if len(matches) > 1 {
			return nil, invalid("该风格对应多个生产配方，请显式指定 recipe_id", prefix+"recipe_id")
		}
		if len(matches) == 1 {
			recipe = matches[0]
		}
	}
	if recipe == nil && recipeID == "" && text(item["style"]) == "" {
		recipe = defaultRecipe(hub)
	}
	if recipe != nil {
		input, err := compile.FromRecipe(hub, recipe, theme, modelHash)
		if err != nil {
			return nil, fieldError(err, prefix)
		}
		applyOverrides(input, item)
		return input, nil
	}
	missing := make([]string, 0)
	for _, field := range []string{"hero_subject", "hero_appearance", "hero_action", "hero_relation", "visual_hook", "style_id", "color_id", "layout_id", "source_asset_ids"} {
		if _, exists := item[field]; !exists {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		sources := sourceIDs(item)
		return nil, &spec.Error{Code: "migration_review_required", Message: "原始创作缺少结构化字段或唯一生产配方：" + strings.Join(missing, ", "), Field: prefix + missing[0], SourceIDs: sources}
	}
	input := map[string]any{
		"theme_id": first(item["theme_id"], theme), "hero_subject": item["hero_subject"],
		"hero_appearance": item["hero_appearance"], "hero_action": item["hero_action"],
		"hero_relation": item["hero_relation"], "focal_scale": first(item["focal_scale"], 60),
		"focal_position": first(item["focal_position"], "center"), "visual_hook": item["visual_hook"],
		"layout_id": item["layout_id"], "color_id": item["color_id"], "lamp": item["lamp"],
		"style_id": item["style_id"], "quiet_zone": first(item["quiet_zone"], "top"),
		"supporting_environment": first(item["supporting_environment"], []any{}),
		"conditional_avoid":      first(item["conditional_avoid"], []any{}), "recipe_id": first(item["recipe_id"], "manual"),
		"pool_revision": hub.String("POOL_REVISION"), "compiler_version": spec.CompilerVersion,
		"model_profile_hash": modelHash, "source_asset_ids": item["source_asset_ids"],
	}
	hash, err := hub.SourceDataHash()
	if err != nil {
		return nil, err
	}
	input["source_data_hash"] = hash
	if outputMode != "" {
		input["output_mode"] = outputMode
	}
	if value, exists := item["output_mode"]; exists {
		input["output_mode"] = value
	}
	return input, nil
}

func applyOverrides(input, item map[string]any) {
	for _, field := range []string{"hero_subject", "hero_appearance", "hero_action", "hero_relation", "visual_hook", "focal_scale", "focal_position", "quiet_zone", "supporting_environment", "conditional_avoid", "source_asset_ids"} {
		if value, exists := item[field]; exists {
			input[field] = value
		}
	}
	if value := first(item["layout_id"], item["layout"]); value != nil {
		input["layout_id"] = value
		if _, exists := item["focal_scale"]; !exists {
			if text(value) == "ZL-003" {
				input["focal_scale"] = 10
			} else {
				input["focal_scale"] = 60
			}
		}
	}
	if value := first(item["color_id"], item["color"]); value != nil {
		input["color_id"] = value
	}
	if value := text(item["theme_id"]); value != "" {
		input["theme_id"] = value
	}
}

func defaultRecipe(hub *catalog.Hub) map[string]any {
	if id := text(hub.Data["DEFAULT_RECIPE_ID"]); id != "" {
		return findRecipe(hub, id)
	}
	for _, value := range hub.Rows("RECIPES") {
		recipe := value.(map[string]any)
		if boolean(recipe["auto"]) {
			return recipe
		}
	}
	return nil
}

func recipesForStyle(hub *catalog.Hub, style string) []map[string]any {
	out := []map[string]any{}
	for _, value := range hub.Rows("RECIPES") {
		recipe := value.(map[string]any)
		if text(recipe["style"]) == style && boolean(recipe["auto"]) {
			out = append(out, recipe)
		}
	}
	return out
}

func findRecipe(hub *catalog.Hub, id string) map[string]any {
	if id == "" {
		return nil
	}
	for _, value := range hub.Rows("RECIPES") {
		recipe := value.(map[string]any)
		if text(recipe["id"]) == id && boolean(recipe["auto"]) {
			return recipe
		}
	}
	return nil
}

func sourceIDs(item map[string]any) []string {
	out := []string{}
	if values, ok := item["source_asset_ids"].([]any); ok {
		for _, value := range values {
			if id := text(value); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

func invalid(message, field string) error {
	return &spec.Error{Code: "invalid_spec", Message: message, Field: field, SourceIDs: []string{}}
}

func fieldError(err error, prefix string) error {
	if se, ok := err.(*spec.Error); ok {
		copy := *se
		copy.Field = prefix + copy.Field
		return &copy
	}
	return err
}

func text(value any) string {
	result, _ := value.(string)
	return strings.TrimSpace(result)
}

func boolean(value any) bool {
	result, _ := value.(bool)
	return result
}

func first(value, fallback any) any {
	if value == nil || value == "" {
		return fallback
	}
	return value
}
