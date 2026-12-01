package catalog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

// The legacy/v3/control tests live in the external test package so they can
// open a real store database: store imports catalog (type aliases), so an
// in-package test would close an import cycle.

type legacyTestFixture struct {
	raw    []byte
	hub    *catalog.Hub
	values map[string]map[string]any
	ids    map[string][]string
}

// legacyArrayTracks mirrors the import table for array-shaped source tracks.
var legacyArrayTracks = []struct {
	track     string
	sourceKey string
	idField   string
}{
	{catalog.LegacyTrackStyle, "STYLES", "number"},
	{catalog.LegacyTrackColor, "COLORS", "id"},
	{catalog.LegacyTrackLayout, "LAYOUTS", "id"},
	{catalog.LegacyTrackScene, "SCENES", "id"},
	{catalog.LegacyTrackRecipe, "RECIPES", "id"},
}

// v3StyleAvoidMarkers mirrors catalog.v3StyleAvoidMarkers for the traits check.
var v3StyleAvoidMarkers = []string{"不", "无", "避免", "禁止"}

func text(value any) string {
	text, _ := value.(string)
	return text
}

func stringSlice(value any) []string {
	rows, _ := value.([]any)
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if text, ok := row.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func decodeLegacyObject(raw string) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("JSON contains trailing content")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("legacy payload is not a JSON object")
	}
	return object, nil
}

func itoa(value int) string {
	return fmt.Sprintf("%02d", value)
}

// legacyCatalogSource resolves the immutable ZMF data file. The ported archive
// under docs/zmf-ported is byte-identical to the source repository file
// (sha256 04b90f96…), so the tests stay self-contained.
func legacyCatalogSource(t *testing.T) string {
	t.Helper()
	if root := os.Getenv("ZMF_SOURCE_REPO"); root != "" {
		candidate := filepath.Join(root, "handraw-skill", "gallery", "zmf-data.js")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return filepath.Join("..", "..", "..", "docs", "zmf-ported", "zmf-data.js")
}

func loadLegacyTestFixture(t *testing.T) legacyTestFixture {
	t.Helper()
	raw, err := os.ReadFile(legacyCatalogSource(t))
	if err != nil {
		t.Fatal(err)
	}
	hub, err := catalog.ParseJS(raw)
	if err != nil {
		t.Fatal(err)
	}
	fixture := legacyTestFixture{
		raw: raw, hub: hub,
		values: map[string]map[string]any{},
		ids:    map[string][]string{},
	}
	for _, spec := range legacyArrayTracks {
		fixture.values[spec.track] = map[string]any{}
		for _, value := range hub.Rows(spec.sourceKey) {
			row := value.(map[string]any)
			id := text(row[spec.idField])
			fixture.values[spec.track][id] = row
			fixture.ids[spec.track] = append(fixture.ids[spec.track], id)
		}
	}
	for _, spec := range []struct {
		track     string
		sourceKey string
	}{
		{catalog.LegacyTrackLAMP, "LAMP"},
		{catalog.LegacyTrackCompGuide, "COMPGUIDE"},
	} {
		values := hub.Data[spec.sourceKey].(map[string]any)
		fixture.values[spec.track] = values
		for id := range values {
			fixture.ids[spec.track] = append(fixture.ids[spec.track], id)
		}
		sort.Strings(fixture.ids[spec.track])
	}
	return fixture
}

func openLegacyTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func legacyCatalogTotal(t *testing.T, db *store.DB) int {
	t.Helper()
	counts, err := db.LegacyCatalogCounts()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, count := range counts {
		total += count
	}
	return total
}

func loadAttributionFixture(t *testing.T) catalog.Attribution {
	t.Helper()
	root := t.TempDir()
	writePlan := func(plan string, records []any) {
		dir := filepath.Join(root, plan)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(records)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "ledger.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	record := func(style, color, layout, selection string, skipSpec bool) map[string]any {
		fixed := map[string]any{}
		if !skipSpec {
			fixed["spec"] = map[string]any{"style_id": style, "color_id": color, "layout_id": layout}
		}
		return map[string]any{
			"fixed_parameters":      fixed,
			"human_review":          map[string]any{"selection": selection},
			"workflow_graph_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}
	}
	writePlan("A", []any{
		record("ZM-R2-J", "C-40", "ZL-004", "selected", false),
		record("ZM-R2-J", "C-40", "ZL-004", "backup", false),
		record("", "", "", "rejected", true),
	})
	writePlan("B", []any{
		record("ZM-R2-C", "C-38", "ZL-006", "selected", false),
	})
	attr, err := catalog.LoadLedgerAttribution(root)
	if err != nil {
		t.Fatal(err)
	}
	return attr
}

func transformV3Fixture(t *testing.T) (*store.DB, catalog.TransformStats) {
	t.Helper()
	fixture := loadLegacyTestFixture(t)
	db := openLegacyTestDB(t)
	if _, err := catalog.ImportLegacy(db, fixture.raw); err != nil {
		t.Fatal(err)
	}
	stats, err := catalog.TransformV3(db, catalog.V3TransformVersion, loadAttributionFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetCatalogActiveVersion(catalog.V3TransformVersion, "测试激活"); err != nil {
		t.Fatal(err)
	}
	return db, stats
}

func controlPlanFixture(t *testing.T) catalog.ControlPlanInput {
	t.Helper()
	return catalog.ControlPlanInput{
		SeriesID: "ST-SG-01", ReferenceSHA: "ref-sha-0001",
		ControlRecipeIDs: []string{"ZR2-J01"}, SeedBase: 1000,
		ModelProfileHash: "0000000000000000000000000000000000000000000000000000000000000000",
		SourceDataHash:   "1111111111111111111111111111111111111111111111111111111111111111",
	}
}
