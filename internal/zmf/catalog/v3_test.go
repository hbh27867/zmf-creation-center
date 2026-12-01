package catalog_test

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

func TestV3EveryLegacyEntryHasMapRow(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListCatalogMap()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1083 {
		t.Fatalf("map rows=%d want=1083", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.LegacyTrack+"\x00"+row.LegacyCardID] = true
	}
	missing := 0
	for _, track := range []string{"style", "color", "layout", "scene", "recipe", "lamp", "compguide"} {
		for _, id := range fixture.ids[track] {
			if !seen[track+"\x00"+id] {
				missing++
			}
		}
	}
	if missing != 0 {
		t.Fatalf("legacy entries missing a map row=%d", missing)
	}
}

func TestV3TransformIsDeterministic(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	attr := loadAttributionFixture(t)
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion, attr); err != nil {
		t.Fatal(err)
	}
	first, err := catalog.V3ContentHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion, attr); err != nil {
		t.Fatal(err)
	}
	second, err := catalog.V3ContentHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("content hash drifted: %s != %s", first, second)
	}
}

func TestV3StyleTraitsExcludeNegativeMarkers(t *testing.T) {
	db, _ := transformV3Fixture(t)
	cards, err := db.ListV3Cards("style")
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) == 0 {
		t.Fatal("no style cards")
	}
	for _, card := range cards {
		payload, err := decodeLegacyObject(card.PayloadJSON)
		if err != nil {
			t.Fatal(err)
		}
		traits := text(payload["traits"])
		for _, marker := range v3StyleAvoidMarkers {
			if strings.Contains(traits, marker) {
				t.Fatalf("style %s cleaned traits contains %q: %s", card.CardID, marker, traits)
			}
		}
	}
}

func TestV3LampCardsAreExactlyC37toC42(t *testing.T) {
	db, _ := transformV3Fixture(t)
	cards, err := db.ListV3Cards("lamp")
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(cards))
	for _, card := range cards {
		got = append(got, card.CardID)
	}
	sort.Strings(got)
	want := []string{"C-37", "C-38", "C-39", "C-40", "C-41", "C-42"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lamp cards=%v want=%v", got, want)
	}
}

func TestV3TenLayoutsDefault15ExcludesZL007(t *testing.T) {
	db, _ := transformV3Fixture(t)
	cards, err := db.ListV3Cards("layout")
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 10 {
		t.Fatalf("layout cards=%d want=10", len(cards))
	}
	template, err := db.V3Card("series_template", "ST-SG-01", catalog.V3TransformVersion)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := decodeLegacyObject(template.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	slots := stringSlice(payload["slot_layouts"])
	if len(slots) != 15 {
		t.Fatalf("default15 slot_layouts=%d want=15", len(slots))
	}
	for _, id := range slots {
		if id == "ZL-007" || id == "ZL-001" || id == "ZL-005" {
			t.Fatalf("default15 must not contain reserved/excluded layout %s", id)
		}
	}
}

func TestV3ManualSubjectsAndSceneFamilies(t *testing.T) {
	db, _ := transformV3Fixture(t)
	subjects, err := db.ListV3Cards("subject")
	if err != nil {
		t.Fatal(err)
	}
	manualSubjects := 0
	for _, card := range subjects {
		if card.Origin == "manual" {
			manualSubjects++
		}
	}
	if len(subjects) != 5 || manualSubjects != 5 {
		t.Fatalf("subjects total=%d manual=%d want=5/5", len(subjects), manualSubjects)
	}
	families, err := db.ListV3Cards("scene_family")
	if err != nil {
		t.Fatal(err)
	}
	manualFamilies := 0
	for _, card := range families {
		if card.Origin == "manual" {
			manualFamilies++
		}
	}
	if manualFamilies != 5 {
		t.Fatalf("manual scene families=%d want=5", manualFamilies)
	}
	resolution, err := catalog.ResolveV3(db, "ST-SG-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	if text(resolution.Subject["id"]) != "SUB-SG-01" || text(resolution.SceneFamily["id"]) != "SF-SG-01" ||
		text(resolution.Layout["id"]) != "ZL-004" || text(resolution.Lamp["id"]) != "C-40" || text(resolution.Style["id"]) != "ZM-R2-C" {
		t.Fatalf("unexpected ResolveV3 slot1: %+v", resolution)
	}
	if _, err := catalog.ResolveV3(db, "ST-SG-01", 0); err == nil {
		t.Fatal("slot 0 must fail")
	}
	if _, err := catalog.ResolveV3(db, "ST-NOT-FOUND", 1); !errors.Is(err, catalog.ErrCatalogNotProduction) {
		t.Fatalf("missing template error=%v want E_CATALOG_NOT_PRODUCTION", err)
	}
}

func TestV3_2StylesNeverReachProduction(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion2, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}
	cards, err := db.ListV3CardsVersion("style", catalog.V3TransformVersion2)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) == 0 {
		t.Fatal("no v3-2 style cards")
	}
	for _, card := range cards {
		if card.Status == "production" {
			t.Fatalf("v3-2 style %s must never be production", card.CardID)
		}
		payload, err := decodeLegacyObject(card.PayloadJSON)
		if err != nil {
			t.Fatal(err)
		}
		if text(payload["traits"]) != "" && card.Status != "review_pending" {
			t.Fatalf("v3-2 style %s with non-empty traits status=%q want review_pending", card.CardID, card.Status)
		}
	}
	template, err := db.V3Card("series_template", "ST-SG-01", catalog.V3TransformVersion2)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := decodeLegacyObject(template.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	if text(payload["style_id"]) != "ZM-R2-C" {
		t.Fatalf("v3-2 template style_id=%q want ZM-R2-C", text(payload["style_id"]))
	}
}

func TestV3SelectedNeverExceedsTotal(t *testing.T) {
	db, _ := transformV3Fixture(t)
	for _, track := range []string{"subject", "style", "lamp", "layout", "scene_family", "series_template"} {
		cards, err := db.ListV3Cards(track)
		if err != nil {
			t.Fatal(err)
		}
		for _, card := range cards {
			if card.SelectedN > card.TotalN {
				t.Fatalf("%s/%s selected=%d > total=%d", track, card.CardID, card.SelectedN, card.TotalN)
			}
		}
	}
}
