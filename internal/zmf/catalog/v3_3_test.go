package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

func transformV33(t *testing.T) *store.DB {
	t.Helper()
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion3, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestV3_3MapAndDeterminism(t *testing.T) {
	db := transformV33(t)
	maps, err := db.ListCatalogMap()
	if err != nil {
		t.Fatal(err)
	}
	if len(maps) != 1083 {
		t.Fatalf("v3-3 map rows=%d want=1083", len(maps))
	}
	before, err := catalog.V3ContentHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion3, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}
	after, err := catalog.V3ContentHash(db)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("v3-3 transform is not deterministic: %s != %s", before, after)
	}
}

func TestV3_3StyleStatusUsesSourcesGate(t *testing.T) {
	db := transformV33(t)
	cards, err := db.ListV3CardsVersion("style", catalog.V3TransformVersion3)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 25 {
		t.Fatalf("v3-3 style cards=%d want=25", len(cards))
	}
	production := 0
	for _, card := range cards {
		if card.Status != "production" && card.Status != "probe" {
			t.Fatalf("%s status=%q, want production|probe", card.CardID, card.Status)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(card.PayloadJSON), &payload); err != nil {
			t.Fatal(err)
		}
		traits, _ := payload["traits"].(string)
		sources, _ := payload["sources"].([]any)
		for _, marker := range []string{"不", "无", "避免", "禁止"} {
			if strings.Contains(traits, marker) {
				t.Fatalf("%s cleaned traits still contain %q: %s", card.CardID, marker, traits)
			}
		}
		if card.Status == "production" {
			production++
			if strings.TrimSpace(traits) == "" || len(sources) < 2 {
				t.Fatalf("%s production without traits/sources: traits=%q sources=%d", card.CardID, traits, len(sources))
			}
		}
	}
	if production == 0 {
		t.Fatal("v3-3 produced no production style card; sources gate never fires")
	}
}

func TestV3_3TracksAndTemplate(t *testing.T) {
	db := transformV33(t)
	lamps, _ := db.ListV3CardsVersion("lamp", catalog.V3TransformVersion3)
	if len(lamps) != 6 {
		t.Fatalf("lamp=%d want 6", len(lamps))
	}
	layouts, _ := db.ListV3CardsVersion("layout", catalog.V3TransformVersion3)
	if len(layouts) != 10 {
		t.Fatalf("layout=%d want 10", len(layouts))
	}
	template, err := db.V3Card("series_template", "ST-SG-01", catalog.V3TransformVersion3)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(template.PayloadJSON), &payload); err != nil {
		t.Fatal(err)
	}
	slotLayouts, _ := payload["slot_layouts"].([]any)
	for _, value := range slotLayouts {
		if value == "ZL-007" {
			t.Fatal("default15 references ZL-007")
		}
	}
	subjects, _ := db.ListV3CardsVersion("subject", catalog.V3TransformVersion3)
	if len(subjects) != 5 {
		t.Fatalf("subjects=%d want 5", len(subjects))
	}
	for _, card := range subjects {
		if card.Origin != "manual" {
			t.Fatalf("%s origin=%s", card.CardID, card.Origin)
		}
	}
	var families int
	cards, _ := db.ListV3CardsVersion("scene_family", catalog.V3TransformVersion3)
	for _, card := range cards {
		if strings.HasPrefix(card.CardID, "SF-SG-") {
			families++
		}
	}
	if families != 5 {
		t.Fatalf("manual scene families=%d want 5", families)
	}
	for _, track := range []string{"style", "lamp", "layout", "subject", "scene_family", "series_template"} {
		all, _ := db.ListV3CardsVersion(track, catalog.V3TransformVersion3)
		for _, card := range all {
			if card.SelectedN > card.TotalN {
				t.Fatalf("%s/%s selected %d > total %d", track, card.CardID, card.SelectedN, card.TotalN)
			}
		}
	}
}
