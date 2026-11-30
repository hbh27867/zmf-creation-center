package catalog

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
)

const (
	ControlSlotsPerArm   = 15
	ControlImagesPerSlot = 3
	ControlArmLegacy     = "legacy_recipe"
	ControlArmV3         = "v3"
)

// ErrControlRecipeIDsEmpty marks an A arm that has no human-selected recipes.
// The HTTP layer maps it to 422 so the experiment never runs with a guessed arm.
var ErrControlRecipeIDsEmpty = errors.New("control_recipe_ids is empty")

type ControlDraft struct {
	Arm                    string         `json:"arm"`
	CatalogMode            string         `json:"catalog_mode"`
	Slot                   int            `json:"slot"`
	Index                  int            `json:"index"`
	Seed                   int64          `json:"seed"`
	ReferenceSHA           string         `json:"reference_sha256"`
	WorkflowTemplateSHA256 string         `json:"workflow_template_sha256"`
	Spec                   map[string]any `json:"spec"`
}

type ControlPlan struct {
	SeriesID               string         `json:"series_id"`
	ReferenceSHA           string         `json:"reference_sha256"`
	SeedBase               int64          `json:"seed_base"`
	WorkflowTemplateSHA256 string         `json:"workflow_template_sha256"`
	Arms                   map[string]int `json:"arms"`
	Slots                  map[string]int `json:"slots"`
	Drafts                 []ControlDraft `json:"drafts"`
}

type ControlPlanInput struct {
	SeriesID               string
	ReferenceSHA           string
	ControlRecipeIDs       []string
	SeedBase               int64
	ModelProfileHash       string
	SourceDataHash         string
	PoolRevision           string
	WorkflowTemplateSHA256 string
}

// controlSubject is the slot-level subject shared by both arms. Only the
// five-track derivation is allowed to differ between A and B.
type controlSubject struct {
	ID         string
	Name       string
	Appearance string
	Action     string
}

const controlRelation = "主体与场景形成稳定重心"

// BuildControlPlan emits a paired A/B plan: 15 slots x 3 images per arm, 90
// drafts total. Subject, appearance, action, relation and age_rule are
// allocated by slot and shared; paired drafts also share reference hash, seed
// and workflow template hash.
func BuildControlPlan(db Store, input ControlPlanInput) (*ControlPlan, error) {
	if db == nil {
		return nil, fmt.Errorf("database is nil")
	}
	recipes := make([]string, 0, len(input.ControlRecipeIDs))
	seen := map[string]bool{}
	for _, id := range input.ControlRecipeIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		recipes = append(recipes, id)
	}
	if len(recipes) == 0 {
		return nil, ErrControlRecipeIDsEmpty
	}
	if strings.TrimSpace(input.ReferenceSHA) == "" {
		return nil, fmt.Errorf("reference_sha256 is empty")
	}
	seriesID := strings.TrimSpace(input.SeriesID)
	if seriesID == "" {
		return nil, fmt.Errorf("series_id is empty")
	}
	templateHash := input.WorkflowTemplateSHA256
	if templateHash == "" {
		raw, err := profile.DefaultWorkflow()
		if err != nil {
			return nil, err
		}
		templateHash, err = profile.TemplateSHA256(raw)
		if err != nil {
			return nil, err
		}
	}
	plan := &ControlPlan{
		SeriesID: seriesID, ReferenceSHA: input.ReferenceSHA, SeedBase: input.SeedBase,
		WorkflowTemplateSHA256: templateHash,
		Arms:                   map[string]int{ControlArmLegacy: 0, ControlArmV3: 0},
		Slots:                  map[string]int{},
	}
	ids := sortedStrings(recipes)
	for slot := 1; slot <= ControlSlotsPerArm; slot++ {
		subject := controlSubjectForSlot(slot)
		for index := 0; index < ControlImagesPerSlot; index++ {
			seed := input.SeedBase + int64(slot*10+index)
			legacy, err := legacyControlSpec(db, ids[(slot-1+index)%len(ids)], subject, seed, templateHash, input)
			if err != nil {
				return nil, err
			}
			v3, err := v3ControlSpec(db, seriesID, slot, subject, seed, templateHash, input)
			if err != nil {
				return nil, err
			}
			plan.Drafts = append(plan.Drafts,
				ControlDraft{Arm: "A", CatalogMode: ControlArmLegacy, Slot: slot, Index: index, Seed: seed,
					ReferenceSHA: input.ReferenceSHA, WorkflowTemplateSHA256: templateHash, Spec: legacy},
				ControlDraft{Arm: "B", CatalogMode: ControlArmV3, Slot: slot, Index: index, Seed: seed,
					ReferenceSHA: input.ReferenceSHA, WorkflowTemplateSHA256: templateHash, Spec: v3},
			)
			plan.Arms[ControlArmLegacy]++
			plan.Arms[ControlArmV3]++
			plan.Slots[fmt.Sprintf("%02d", slot)] = ControlImagesPerSlot
		}
	}
	return plan, nil
}

func controlSubjectForSlot(slot int) controlSubject {
	subject := manualSubjects[(slot-1)%len(manualSubjects)]
	action := "静立"
	if len(subject.Poses) > 0 {
		action = subject.Poses[(slot-1)%len(subject.Poses)]
	}
	return controlSubject{ID: subject.ID, Name: subject.Name, Appearance: manualCostumeFamily, Action: action}
}

func sharedControlSpec(subject controlSubject, seriesID string, seed int64, templateHash string, input ControlPlanInput) map[string]any {
	return map[string]any{
		"theme_id": seriesID,
		"hero_subject": subject.Name, "hero_appearance": subject.Appearance,
		"hero_action": subject.Action, "hero_relation": controlRelation,
		"visual_hook": subject.Name + "的独特轮廓作为唯一视觉焦点",
		"focal_position": "center", "quiet_zone": "top",
		"conditional_avoid": []any{}, "age_rule": "adult",
		"pool_revision": valueOrDefault(input.PoolRevision, "manual"),
		"compiler_version": "ZMF-WPS-2.0.1", "model_profile_hash": input.ModelProfileHash,
		"source_data_hash": input.SourceDataHash, "reference_sha256": input.ReferenceSHA, "seed": seed,
		"workflow_template_sha256": templateHash,
	}
}

func legacyControlSpec(db Store, recipeID string, subject controlSubject, seed int64, templateHash string, input ControlPlanInput) (map[string]any, error) {
	resolution, err := ResolveLegacy(db, recipeID)
	if err != nil {
		return nil, fmt.Errorf("control recipe %s: %w", recipeID, err)
	}
	recipe := resolution.Recipe
	out := sharedControlSpec(subject, input.SeriesID, seed, templateHash, input)
	out["catalog_mode"] = ControlArmLegacy
	out["focal_scale"] = focalScaleFor(text(recipe["layout"]))
	out["style_id"] = text(recipe["style"])
	out["color_id"] = text(recipe["color"])
	out["layout_id"] = text(recipe["layout"])
	out["lamp"] = nil
	out["recipe_id"] = recipeID
	out["supporting_environment"] = []any{}
	out["source_asset_ids"] = sourceIDs(resolution)
	out["legacy_scene_id"] = text(recipe["scene_id"])
	return out, nil
}

func v3ControlSpec(db Store, seriesID string, slot int, subject controlSubject, seed int64, templateHash string, input ControlPlanInput) (map[string]any, error) {
	resolution, err := ResolveV3(db, seriesID, slot)
	if err != nil {
		return nil, err
	}
	scene := text(resolution.SceneFamily["name"])
	out := sharedControlSpec(subject, seriesID, seed, templateHash, input)
	out["catalog_mode"] = ControlArmV3
	out["focal_scale"] = focalScaleFor(text(resolution.Layout["id"]))
	out["style_id"] = text(resolution.Style["id"])
	out["color_id"] = text(resolution.Lamp["id"])
	out["layout_id"] = text(resolution.Layout["id"])
	out["lamp"] = nil
	out["recipe_id"] = "manual"
	out["supporting_environment"] = environmentOf(resolution.SceneFamily)
	out["source_asset_ids"] = []any{input.ReferenceSHA}
	out["v3_style_id"] = text(resolution.Style["id"])
	out["v3_lamp_id"] = text(resolution.Lamp["id"])
	out["v3_layout_id"] = text(resolution.Layout["id"])
	out["v3_scene_family_id"] = text(resolution.SceneFamily["id"])
	out["v3_subject_id"] = subject.ID
	out["visual_hook"] = subject.Name + "在" + scene + "的独特轮廓作为唯一视觉焦点"
	return out, nil
}

func environmentOf(family map[string]any) []any {
	pool := stringSlice(family["supporting_environment_pool"])
	if len(pool) > 3 {
		pool = pool[:3]
	}
	out := make([]any, 0, len(pool))
	for _, item := range pool {
		out = append(out, item)
	}
	return out
}

func focalScaleFor(layoutID string) any {
	if layoutID == "ZL-003" {
		return 10
	}
	return 60
}

func sourceIDs(resolution *LegacyResolution) []any {
	if resolution == nil {
		return []any{}
	}
	sources := stringSlice(resolution.Recipe["sources"])
	if len(sources) == 0 {
		if source := text(resolution.Recipe["source"]); source != "" {
			sources = []string{source}
		}
	}
	out := make([]any, 0, len(sources))
	for _, source := range sources {
		out = append(out, source)
	}
	return out
}

func valueOrDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func sortedStrings(values []string) []string {
	out := append([]string{}, values...)
	sort.Strings(out)
	return out
}