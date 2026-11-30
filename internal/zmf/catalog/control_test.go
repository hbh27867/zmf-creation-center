package catalog_test

import (
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile"
)

func TestControlPlanHas90DraftsInPairedArms(t *testing.T) {
	db, _ := transformV3Fixture(t)
	plan, err := catalog.BuildControlPlan(db, controlPlanFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Drafts) != 90 {
		t.Fatalf("drafts=%d want=90", len(plan.Drafts))
	}
	if plan.Arms[catalog.ControlArmLegacy] != 45 || plan.Arms[catalog.ControlArmV3] != 45 {
		t.Fatalf("arms=%v want 45/45", plan.Arms)
	}
	perSlot := map[string]map[string]int{}
	for _, draft := range plan.Drafts {
		key := draft.Arm
		if perSlot[key] == nil {
			perSlot[key] = map[string]int{}
		}
		perSlot[key][itoa(draft.Slot)]++
	}
	for _, arm := range []string{"A", "B"} {
		if len(perSlot[arm]) != 15 {
			t.Fatalf("arm %s slots=%d want=15", arm, len(perSlot[arm]))
		}
		for slot, count := range perSlot[arm] {
			if count != 3 {
				t.Fatalf("arm %s slot %s images=%d want=3", arm, slot, count)
			}
		}
	}
}

func TestControlPlanPairsShareReferenceAndSeed(t *testing.T) {
	db, _ := transformV3Fixture(t)
	plan, err := catalog.BuildControlPlan(db, controlPlanFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	type pair struct{ a, b *catalog.ControlDraft }
	pairs := map[string]*pair{}
	for index := range plan.Drafts {
		draft := &plan.Drafts[index]
		key := itoa(draft.Slot) + "/" + itoa(draft.Index)
		if pairs[key] == nil {
			pairs[key] = &pair{}
		}
		if draft.Arm == "A" {
			pairs[key].a = draft
		} else {
			pairs[key].b = draft
		}
	}
	if len(pairs) != 45 {
		t.Fatalf("pairs=%d want=45", len(pairs))
	}
	for key, p := range pairs {
		if p.a == nil || p.b == nil {
			t.Fatalf("pair %s missing an arm", key)
		}
		if p.a.ReferenceSHA != p.b.ReferenceSHA || p.a.Seed != p.b.Seed {
			t.Fatalf("pair %s mismatched reference/seed: %s/%d vs %s/%d", key, p.a.ReferenceSHA, p.a.Seed, p.b.ReferenceSHA, p.b.Seed)
		}
		if p.a.Spec["catalog_mode"] != catalog.ControlArmLegacy || p.b.Spec["catalog_mode"] != catalog.ControlArmV3 {
			t.Fatalf("pair %s catalog_mode wrong: %v vs %v", key, p.a.Spec["catalog_mode"], p.b.Spec["catalog_mode"])
		}
		for _, shared := range []string{"model_profile_hash", "source_data_hash", "compiler_version", "age_rule", "reference_sha256", "seed"} {
			if p.a.Spec[shared] != p.b.Spec[shared] {
				t.Fatalf("pair %s differs on %s: %v vs %v", key, shared, p.a.Spec[shared], p.b.Spec[shared])
			}
		}
	}
	if _, err := catalog.BuildControlPlan(db, catalog.ControlPlanInput{SeriesID: "ST-SG-01", ReferenceSHA: "x"}); err != catalog.ErrControlRecipeIDsEmpty {
		t.Fatalf("empty control_recipe_ids error=%v want ErrControlRecipeIDsEmpty", err)
	}
}

func TestControlPlanSharesTemplateAndSubjectAcrossArms(t *testing.T) {
	db, _ := transformV3Fixture(t)
	plan, err := catalog.BuildControlPlan(db, controlPlanFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := profile.DefaultWorkflow()
	if err != nil {
		t.Fatal(err)
	}
	wantTemplate, err := profile.TemplateSHA256(raw)
	if err != nil {
		t.Fatal(err)
	}
	if plan.WorkflowTemplateSHA256 == "" || plan.WorkflowTemplateSHA256 != wantTemplate {
		t.Fatalf("plan template hash=%q want=%q", plan.WorkflowTemplateSHA256, wantTemplate)
	}
	pairs := map[string]map[string]*catalog.ControlDraft{}
	for index := range plan.Drafts {
		draft := &plan.Drafts[index]
		if draft.WorkflowTemplateSHA256 != wantTemplate {
			t.Fatalf("%s slot %d draft template hash=%q", draft.Arm, draft.Slot, draft.WorkflowTemplateSHA256)
		}
		key := itoa(draft.Slot) + "/" + itoa(draft.Index)
		if pairs[key] == nil {
			pairs[key] = map[string]*catalog.ControlDraft{}
		}
		pairs[key][draft.Arm] = draft
	}
	if len(pairs) != 45 {
		t.Fatalf("pairs=%d want=45", len(pairs))
	}
	for key, pair := range pairs {
		a, b := pair["A"], pair["B"]
		if a == nil || b == nil {
			t.Fatalf("pair %s missing arm", key)
		}
		for _, field := range []string{"hero_subject", "hero_action", "hero_relation", "age_rule", "hero_appearance"} {
			if a.Spec[field] != b.Spec[field] {
				t.Fatalf("pair %s %s differs: %v vs %v", key, field, a.Spec[field], b.Spec[field])
			}
		}
	}
}

func TestControlPlanDraftsCarryExplicitCatalogMode(t *testing.T) {
	db, _ := transformV3Fixture(t)
	plan, err := catalog.BuildControlPlan(db, controlPlanFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, draft := range plan.Drafts {
		mode, _ := draft.Spec["catalog_mode"].(string)
		if mode == "" {
			t.Fatalf("%s slot %d has empty catalog_mode", draft.Arm, draft.Slot)
		}
		if mode != draft.CatalogMode {
			t.Fatalf("%s slot %d catalog_mode=%q draft=%q", draft.Arm, draft.Slot, mode, draft.CatalogMode)
		}
		if draft.Arm == "A" && mode != catalog.ControlArmLegacy {
			t.Fatalf("A arm mode=%q want=%q", mode, catalog.ControlArmLegacy)
		}
		if draft.Arm == "B" && mode != catalog.ControlArmV3 {
			t.Fatalf("B arm mode=%q want=%q", mode, catalog.ControlArmV3)
		}
	}
}
