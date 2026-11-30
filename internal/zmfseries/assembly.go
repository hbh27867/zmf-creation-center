package zmfseries

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// ConstraintWarning identifies an unmet hard shot constraint without blocking
// manual assembly. Slots 01/15 (and the 08 impact beat) must stay visible.
type ConstraintWarning struct {
	SlotNo  int    `json:"slot_no"`
	SlotID  string `json:"slot_id"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

func CheckSlotConstraints(slot *ShotSlot) []ConstraintWarning {
	warnings := []ConstraintWarning{}
	if slot == nil {
		return warnings
	}
	required := map[string]any{}
	switch slot.SlotNo {
	case 1:
		required = map[string]any{"subject_height_min": 0.30, "face_direction": "front_to_3q", "top_safe_area": 0.33, "contrast": "highest", "action_tension": true}
	case 8:
		required = map[string]any{"impact": true}
	case 15:
		required = map[string]any{"subject_height_max": 0.25, "bottom_safe_area": 0.33, "mood": "calm", "color_echo_slot_01": true}
	}
	allowBackView, _ := slot.Constraints["allow_back_view"].(bool)
	for key, expected := range required {
		// Delivery §3.2 allows either a small figure or a back view for slot 15.
		if slot.SlotNo == 15 && key == "subject_height_max" && allowBackView {
			continue
		}
		actual, exists := slot.Constraints[key]
		if !exists || fmt.Sprint(actual) != fmt.Sprint(expected) {
			warnings = append(warnings, ConstraintWarning{SlotNo: slot.SlotNo, SlotID: slot.ID, Key: key, Message: fmt.Sprintf("槽位 %02d 加严约束 %s 未满足", slot.SlotNo, key)})
		}
	}
	sort.Slice(warnings, func(i, j int) bool { return warnings[i].Key < warnings[j].Key })
	return warnings
}

// SelectPrimary chooses a selected candidate from the same slot.
func (s *Service) SelectPrimary(ctx context.Context, seriesID, slotID, candidateID string) (*ShotSlot, []ConstraintWarning, error) {
	slot, err := s.repo.GetSlot(ctx, slotID)
	if err != nil {
		return nil, nil, repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return nil, nil, missing("槽位", slotID)
	}
	candidate, err := s.repo.GetCandidate(ctx, candidateID)
	if err != nil {
		return nil, nil, repositoryError(err)
	}
	if candidate.SlotID != slotID || candidate.Verdict != VerdictSelected {
		return nil, nil, invalid("primary_not_selected", "candidate_id", "主图必须是同槽位的 selected 候选")
	}
	if warnings := CheckSlotConstraints(slot); (slot.SlotNo == 1 || slot.SlotNo == 15) && len(warnings) > 0 {
		keys := make([]string, 0, len(warnings))
		for _, warning := range warnings {
			keys = append(keys, warning.Key)
		}
		return nil, nil, invalid("slot_constraints_required", "constraints", fmt.Sprintf("槽位 %02d 加严约束未满足：%s", slot.SlotNo, strings.Join(keys, ", ")))
	}
	if err := s.repo.AssembleSlot(ctx, seriesID, slotID, candidateID); err != nil {
		return nil, nil, repositoryError(err)
	}
	slot.PrimaryImageID = candidate.ImageID
	return slot, CheckSlotConstraints(slot), nil
}

// SwapSlots exchanges only slot_no, preserving each shot's content and primary.
func (s *Service) SwapSlots(ctx context.Context, seriesID, firstSlotID, secondSlotID string) ([]*ShotSlot, []ConstraintWarning, error) {
	if firstSlotID == secondSlotID {
		return nil, nil, invalid("", "other_slot_id", "不能交换同一个槽位")
	}
	first, err := s.repo.GetSlot(ctx, firstSlotID)
	if err != nil {
		return nil, nil, repositoryError(err)
	}
	second, err := s.repo.GetSlot(ctx, secondSlotID)
	if err != nil {
		return nil, nil, repositoryError(err)
	}
	if first.SeriesID != seriesID || second.SeriesID != seriesID {
		return nil, nil, invalid("", "slot_id", "两个槽位必须属于同一系列")
	}
	if err := s.repo.SwapSlots(ctx, seriesID, firstSlotID, secondSlotID); err != nil {
		return nil, nil, repositoryError(err)
	}
	first.SlotNo, second.SlotNo = second.SlotNo, first.SlotNo
	warnings := append(CheckSlotConstraints(first), CheckSlotConstraints(second)...)
	slots, err := s.slots(ctx, seriesID)
	if err != nil {
		return nil, nil, err
	}
	return slots, warnings, nil
}

// BuildSlotSpec derives a draft from world locks and a slot. Compilation still
// requires the existing catalog/model contract; no hashes are invented here.
func BuildSlotSpec(series *Series, slot *ShotSlot, orientation string) map[string]any {
	if orientation == "" {
		orientation = OrientationLandscape
	}
	var lamp any
	if len(series.LampLock) == 3 {
		lamp = []any{series.LampLock[0], series.LampLock[1], series.LampLock[2]}
	}
	return map[string]any{
		"series_id": series.ID, "slot_id": slot.ID, "slot_no": slot.SlotNo,
		"orientation": orientation, "style_id": series.StyleID, "color_id": series.ColorID,
		"lamp_id": series.LampID, "lamp": lamp, "ref_image_path": series.RefImagePath, "scene": slot.Scene,
		"composition_id": slot.CompositionID, "role": slot.Role, "camera_move": slot.CameraMove,
		"motion_elements": append([]string(nil), slot.MotionElements...),
		"constraints":     cloneConstraints(slot.Constraints),
	}
}

// BuildPortraitSpec clones a landscape WallpaperSpec and reflows it. It never
// crops the landscape image and never hardcodes output resolution.
func BuildPortraitSpec(series *Series, slot *ShotSlot, source map[string]any) (map[string]any, error) {
	if series == nil || slot == nil {
		return nil, invalid("", "spec", "系列和槽位不能为空")
	}
	if source == nil {
		return nil, invalid("landscape_spec_required", "spec", "竖版必须从同槽位横版 WallpaperSpec 派生")
	}
	out := cloneJSONMap(source)
	if value := textValue(out["series_id"]); value != "" && value != series.ID {
		return nil, invalid("series_mismatch", "spec.series_id", "横版 Spec 不属于当前系列")
	}
	if value := textValue(out["slot_id"]); value != "" && value != slot.ID {
		return nil, invalid("slot_mismatch", "spec.slot_id", "横版 Spec 不属于当前槽位")
	}
	if value, exists := out["orientation"]; exists && textValue(value) != OrientationLandscape {
		return nil, invalid("landscape_spec_required", "spec.orientation", "竖版必须从横版 WallpaperSpec 派生")
	}
	if value := textValue(out["style_id"]); value != "" && value != series.StyleID {
		return nil, invalid("series_style_mismatch", "spec.style_id", "横版 Spec 与系列风格锁不一致")
	}
	if value := textValue(out["color_id"]); value != "" && value != series.ColorID {
		return nil, invalid("series_color_mismatch", "spec.color_id", "横版 Spec 与系列色光锁不一致")
	}
	if value := textValue(out["lamp_id"]); value != "" && value != series.LampID {
		return nil, invalid("series_lamp_mismatch", "spec.lamp_id", "横版 Spec 与系列灯锁不一致")
	}
	if value, exists := out["lamp"]; exists && !lampMatches(value, series) {
		return nil, invalid("series_lamp_mismatch", "spec.lamp", "横版 Spec 与系列灯锁不一致")
	}
	out["series_id"] = series.ID
	out["slot_id"] = slot.ID
	out["orientation"] = OrientationPortrait
	out["aspect_ratio"] = "9:16"
	out["focal_position"] = "top"
	out["ref_image_path"] = series.RefImagePath
	out["style_id"] = series.StyleID
	out["color_id"] = series.ColorID
	out["lamp_id"] = series.LampID
	if len(series.LampLock) == 3 {
		out["lamp"] = []any{series.LampLock[0], series.LampLock[1], series.LampLock[2]}
	} else if _, exists := out["lamp"]; !exists {
		out["lamp"] = nil
	}
	if slot.SlotNo == 1 {
		out["quiet_zone"] = "top"
	} else {
		out["quiet_zone"] = "bottom"
	}
	composition := map[string]any{}
	if existing, ok := out["composition"].(map[string]any); ok {
		composition = cloneJSONMap(existing)
	}
	safeAreas := map[string]any{}
	if existing, ok := composition["safe_areas"].(map[string]any); ok {
		safeAreas = cloneJSONMap(existing)
	}
	composition["layout_mode"] = "reflow_not_crop"
	composition["subject_position"] = "center_upper"
	composition["subject_anchor"] = map[string]any{"x": 0.50, "y": 0.45}
	safeAreas["top"], safeAreas["bottom"] = 0.15, 0.20
	composition["safe_areas"] = safeAreas
	composition["platform_ui_reserved"] = true
	out["composition"] = composition
	if slot.SlotNo == 1 {
		out["composition"].(map[string]any)["title_safe_area"] = 0.33
	}
	if slot.SlotNo == 15 {
		out["composition"].(map[string]any)["cta_safe_area"] = 0.33
	}
	return out, nil
}

func textValue(value any) string {
	text, _ := value.(string)
	return text
}

func lampMatches(value any, series *Series) bool {
	if value == nil {
		return len(series.LampLock) != 3
	}
	if text, ok := value.(string); ok {
		return text == series.LampID
	}
	if values, ok := value.([]string); ok {
		if len(values) != 3 {
			return false
		}
		if len(series.LampLock) != 3 {
			return true
		}
		for i, item := range values {
			if item != series.LampLock[i] {
				return false
			}
		}
		return true
	}
	values, ok := value.([]any)
	if !ok {
		return false
	}
	if len(series.LampLock) == 3 {
		if len(values) != 3 {
			return false
		}
		for i, item := range values {
			if textValue(item) != series.LampLock[i] {
				return false
			}
		}
		return true
	}
	return len(values) == 3
}

func cloneJSONMap(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = cloneJSONValue(value)
	}
	return out
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneJSONMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneJSONValue(item)
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}

// PortraitVariantsResult contains planned variants only; no image generation is
// performed. sourceSpecs may be keyed by slot ID when no landscape variant exists.
type PortraitVariantsResult struct {
	Variants []*Variant          `json:"variants"`
	Warnings []ConstraintWarning `json:"warnings"`
}

func (s *Service) CreatePortraitVariants(ctx context.Context, seriesID string, sourceSpecs map[string]map[string]any) (*PortraitVariantsResult, error) {
	series, slots, err := s.GetSeries(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	variants, err := s.repo.ListVariants(ctx, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	landscape := map[string]Variant{}
	portraitBySlot := map[string]*Variant{}
	for i := range variants {
		item := &variants[i]
		if item.Orientation == OrientationLandscape {
			if prior, exists := landscape[item.SlotID]; !exists || !prior.UpdatedAt.After(item.UpdatedAt) {
				landscape[item.SlotID] = *item
			}
		}
		if item.Orientation == OrientationPortrait {
			if prior := portraitBySlot[item.SlotID]; prior == nil || !prior.UpdatedAt.After(item.UpdatedAt) {
				portraitBySlot[item.SlotID] = item
			}
		}
	}
	result := &PortraitVariantsResult{Variants: []*Variant{}, Warnings: []ConstraintWarning{}}
	for _, slot := range slots {
		if slot.PrimaryImageID == "" {
			continue
		}
		source := sourceSpecs[slot.ID]
		if source == nil {
			if item, exists := landscape[slot.ID]; exists && item.ImageID == slot.PrimaryImageID {
				source = item.Spec
			}
		}
		portraitSpec, err := BuildPortraitSpec(series, slot, source)
		if err != nil {
			return nil, err
		}
		now := s.now().UTC()
		variant := portraitBySlot[slot.ID]
		if variant != nil && variant.ImageID != slot.PrimaryImageID {
			variant = nil
		}
		if variant == nil {
			variant = &Variant{ID: newID("variant"), SeriesID: seriesID, SlotID: slot.ID, ImageID: slot.PrimaryImageID, Status: "planned", CreatedAt: now}
		} else if variant.GeneratedImageID != "" || variant.Status == "generated" || variant.Status == "pass" {
			return nil, conflict("portrait_already_generated", "竖版已生成，不能覆盖其 Spec")
		}
		variant.Orientation = OrientationPortrait
		variant.Spec = portraitSpec
		variant.ImageID = slot.PrimaryImageID
		variant.Status = "planned"
		variant.UpdatedAt = now
		result.Variants = append(result.Variants, variant)
		result.Warnings = append(result.Warnings, CheckSlotConstraints(slot)...)
	}
	if len(result.Variants) == 0 {
		return nil, invalid("primary_required", "primary_image_id", "至少为一个槽位选择主图后才能生成竖版 Spec")
	}
	for _, variant := range result.Variants {
		if err := s.repo.PutVariant(ctx, variant); err != nil {
			return nil, repositoryError(err)
		}
	}
	return result, nil
}

// GenerateSlotSpec exposes landscape derivation for the night-run compiler.
func (s *Service) GenerateSlotSpec(ctx context.Context, seriesID, slotID string) (map[string]any, error) {
	series, err := s.repo.GetSeries(ctx, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	slot, err := s.repo.GetSlot(ctx, slotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return nil, missing("槽位", slotID)
	}
	return BuildSlotSpec(series, slot, OrientationLandscape), nil
}
