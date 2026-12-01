package catalog_test

import (
	"errors"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

// (d) read paths resolve the active transform version, and switching the
// active version switches the payload they return.
func TestV3CardResolvesOnlyActiveVersion(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion2, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}

	if err := db.SetCatalogActiveVersion(catalog.V3TransformVersion2, "切换到 v3-2 读取"); err != nil {
		t.Fatal(err)
	}
	active, err := db.CatalogActiveVersion()
	if err != nil || active != catalog.V3TransformVersion2 {
		t.Fatalf("active=%q err=%v want %q", active, err, catalog.V3TransformVersion2)
	}
	got, err := db.V3Card("style", "ZM-R2-J", active)
	if err != nil {
		t.Fatal(err)
	}
	wantV32 := findV3Card(t, db, catalog.V3TransformVersion2, "style", "ZM-R2-J")
	if got.TransformVersion != catalog.V3TransformVersion2 || got.PayloadJSON != wantV32.PayloadJSON {
		t.Fatalf("active v3-2 card version=%q payload differs from v3-2 row", got.TransformVersion)
	}

	if err := db.SetCatalogActiveVersion(catalog.V3TransformVersion, "切回 v3-1 读取"); err != nil {
		t.Fatal(err)
	}
	active, err = db.CatalogActiveVersion()
	if err != nil || active != catalog.V3TransformVersion {
		t.Fatalf("active=%q err=%v want %q", active, err, catalog.V3TransformVersion)
	}
	got, err = db.V3Card("style", "ZM-R2-J", active)
	if err != nil {
		t.Fatal(err)
	}
	wantV31 := findV3Card(t, db, catalog.V3TransformVersion, "style", "ZM-R2-J")
	if got.TransformVersion != catalog.V3TransformVersion || got.PayloadJSON != wantV31.PayloadJSON {
		t.Fatalf("active v3-1 card version=%q payload differs from v3-1 row", got.TransformVersion)
	}
	if wantV31.PayloadJSON == wantV32.PayloadJSON {
		t.Fatal("fixture cannot distinguish v3-1 from v3-2 for ZM-R2-J")
	}

	cards, err := db.ListV3CardsLatest("style")
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) == 0 {
		t.Fatal("ListV3CardsLatest returned no card after activation")
	}
	for _, card := range cards {
		if card.TransformVersion != catalog.V3TransformVersion {
			t.Fatalf("ListV3CardsLatest returned %s from %q", card.CardID, card.TransformVersion)
		}
	}
}

// (e) with no active version, ResolveV3 must fail instead of guessing.
func TestResolveV3RequiresActiveVersion(t *testing.T) {
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.TransformV3(db, catalog.V3TransformVersion, loadAttributionFixture(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.ResolveV3(db, "ST-SG-01", 1); !errors.Is(err, catalog.ErrCatalogNoActiveVersion) {
		t.Fatalf("ResolveV3 without active version error=%v want E_CATALOG_NO_ACTIVE_VERSION", err)
	}
	cards, err := db.ListV3CardsLatest("style")
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 0 {
		t.Fatalf("ListV3CardsLatest without active version returned %d cards", len(cards))
	}
	if err := db.SetCatalogActiveVersion(catalog.V3TransformVersion, "激活后重新解析"); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.ResolveV3(db, "ST-SG-01", 1); err != nil {
		t.Fatalf("ResolveV3 after activation: %v", err)
	}
}

func findV3Card(t *testing.T, db *store.DB, version, track, cardID string) catalog.V3Card {
	t.Helper()
	cards, err := db.ListV3CardsVersion(track, version)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range cards {
		if card.CardID == cardID {
			return card
		}
	}
	t.Fatalf("%s/%s missing from transform version %s", track, cardID, version)
	return catalog.V3Card{}
}
