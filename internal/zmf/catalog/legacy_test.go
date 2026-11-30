package catalog_test

import (
	"reflect"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

func TestLegacyCatalogTrackCountsMatchStage0(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	got, err := db.LegacyCatalogCounts()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"style": 63, "color": 170, "layout": 123, "scene": 175,
		"recipe": 259, "lamp": 170, "compguide": 123,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy counts=%v want=%v", got, want)
	}
}

func TestLegacyCatalogPayloadsMatchSourceCanonicalJSON(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	for _, track := range []string{"style", "color", "layout", "scene", "recipe", "lamp", "compguide"} {
		rows, err := db.ListLegacyCatalog(track)
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]store.LegacyCatalogRow, len(rows))
		for _, row := range rows {
			byID[row.CardID] = row
		}
		ids := fixture.ids[track]
		for _, index := range []int{0, len(ids) / 2, len(ids) - 1} {
			id := ids[index]
			want, err := catalog.CanonicalJSON(fixture.values[track][id], false)
			if err != nil {
				t.Fatal(err)
			}
			if got := byID[id].PayloadJSON; got != string(want) {
				t.Fatalf("%s/%s payload mismatch\n got: %s\nwant: %s", track, id, got, want)
			}
		}
	}
}

func TestLegacyCatalogImportIsIdempotent(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	before := legacyCatalogTotal(t, db)
	first, err := catalog.ImportLegacy(db, fixture.raw)
	if err != nil {
		t.Fatal(err)
	}
	afterFirst := legacyCatalogTotal(t, db)
	second, err := catalog.ImportLegacy(db, fixture.raw)
	if err != nil {
		t.Fatal(err)
	}
	afterSecond := legacyCatalogTotal(t, db)
	if before != 0 || afterFirst != 1083 || afterSecond != afterFirst {
		t.Fatalf("row totals before=%d first=%d second=%d", before, afterFirst, afterSecond)
	}
	if first.Imported != 1083 || first.Skipped != 0 || second.Imported != 0 || second.Skipped != 1083 {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
}
