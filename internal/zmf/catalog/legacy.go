package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

)

const (
	LegacyTrackStyle     = "style"
	LegacyTrackColor     = "color"
	LegacyTrackLayout    = "layout"
	LegacyTrackScene     = "scene"
	LegacyTrackRecipe    = "recipe"
	LegacyTrackLAMP      = "lamp"
	LegacyTrackCompGuide = "compguide"
)

var legacyArrayTracks = []struct {
	track     string
	sourceKey string
	idField   string
}{
	{LegacyTrackStyle, "STYLES", "number"},
	{LegacyTrackColor, "COLORS", "id"},
	{LegacyTrackLayout, "LAYOUTS", "id"},
	{LegacyTrackScene, "SCENES", "id"},
	{LegacyTrackRecipe, "RECIPES", "id"},
}

// ImportLegacyResult describes one source import. Imported is the number of
// new immutable rows; Skipped is the number already present for the same
// source hash.
type ImportLegacyResult struct {
	SourceSHA256  string         `json:"sourceSha256"`
	SourceVersion string         `json:"sourceVersion"`
	Imported      int            `json:"imported"`
	Skipped       int            `json:"skipped"`
	Counts        map[string]int `json:"counts"`
}

// ImportLegacyFile reads and imports a legacy zmf-data.js file.
func ImportLegacyFile(db Store, path string) (ImportLegacyResult, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ImportLegacyResult{}, err
	}
	return ImportLegacy(db, raw)
}

// ImportLegacy imports raw zmf-data.js bytes. The raw byte hash identifies the
// source version; payloads are stored as key-sorted canonical JSON so they can
// be compared byte-for-byte with the parsed source entries.
func ImportLegacy(db Store, raw []byte) (ImportLegacyResult, error) {
	if db == nil {
		return ImportLegacyResult{}, fmt.Errorf("database is nil")
	}
	hub, err := ParseJS(raw)
	if err != nil {
		return ImportLegacyResult{}, err
	}
	if len(hub.Rows("RECIPES")) == 0 {
		return ImportLegacyResult{}, fmt.Errorf("legacy source RECIPES is empty")
	}

	sourceVersion := strings.TrimSpace(hub.String("VERSION"))
	if sourceVersion == "" {
		return ImportLegacyResult{}, fmt.Errorf("legacy source VERSION is empty")
	}
	sourceSHA256 := HashBytes(raw)
	importedAt := nowStamp()
	rows := make([]LegacyCatalogRow, 0)
	seen := map[string]map[string]bool{}
	appendRow := func(track, cardID string, payload any) error {
		if strings.TrimSpace(cardID) == "" {
			return fmt.Errorf("legacy source %s contains an empty card id", track)
		}
		if seen[track] == nil {
			seen[track] = map[string]bool{}
		}
		if seen[track][cardID] {
			return fmt.Errorf("legacy source %s contains duplicate card id %q", track, cardID)
		}
		seen[track][cardID] = true
		encoded, err := CanonicalJSON(payload, false)
		if err != nil {
			return fmt.Errorf("legacy source %s/%s: %w", track, cardID, err)
		}
		rows = append(rows, LegacyCatalogRow{
			CardID: cardID, Track: track, PayloadJSON: string(encoded),
			SourceSHA256: sourceSHA256, SourceVersion: sourceVersion, ImportedAt: importedAt,
		})
		return nil
	}

	for _, spec := range legacyArrayTracks {
		for index, value := range hub.Rows(spec.sourceKey) {
			row, ok := value.(map[string]any)
			if !ok {
				return ImportLegacyResult{}, fmt.Errorf("legacy source %s[%d] is not an object", spec.sourceKey, index)
			}
			cardID := text(row[spec.idField])
			if err := appendRow(spec.track, cardID, row); err != nil {
				return ImportLegacyResult{}, err
			}
		}
	}
	for _, spec := range []struct {
		track     string
		sourceKey string
	}{
		{LegacyTrackLAMP, "LAMP"},
		{LegacyTrackCompGuide, "COMPGUIDE"},
	} {
		values := hub.Data[spec.sourceKey].(map[string]any)
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, cardID := range keys {
			value := values[cardID]
			switch value.(type) {
			case []any, string:
			default:
				return ImportLegacyResult{}, fmt.Errorf("legacy source %s/%s must contain a list or string", spec.sourceKey, cardID)
			}
			if err := appendRow(spec.track, cardID, value); err != nil {
				return ImportLegacyResult{}, err
			}
		}
	}

	inserted, err := db.ImportLegacyCatalogRows(rows)
	if err != nil {
		return ImportLegacyResult{}, err
	}
	counts := map[string]int{
		LegacyTrackStyle:     len(seen[LegacyTrackStyle]),
		LegacyTrackColor:     len(seen[LegacyTrackColor]),
		LegacyTrackLayout:    len(seen[LegacyTrackLayout]),
		LegacyTrackScene:     len(seen[LegacyTrackScene]),
		LegacyTrackRecipe:    len(seen[LegacyTrackRecipe]),
		LegacyTrackLAMP:      len(seen[LegacyTrackLAMP]),
		LegacyTrackCompGuide: len(seen[LegacyTrackCompGuide]),
	}
	return ImportLegacyResult{
		SourceSHA256: sourceSHA256, SourceVersion: sourceVersion,
		Imported: inserted, Skipped: len(rows) - inserted, Counts: counts,
	}, nil
}

// LegacyResolution is the complete set of legacy cards bound by one recipe.
// Missing recipe references stay nil; ResolveLegacy never invents an id.
type LegacyResolution struct {
	SourceSHA256  string         `json:"sourceSha256"`
	SourceVersion string         `json:"sourceVersion"`
	Recipe        map[string]any `json:"recipe"`
	Style         map[string]any `json:"style,omitempty"`
	Color         map[string]any `json:"color,omitempty"`
	Layout        map[string]any `json:"layout,omitempty"`
	Scene         map[string]any `json:"scene,omitempty"`
	LAMP          any            `json:"lamp,omitempty"`
	CompGuide     any            `json:"compguide,omitempty"`
}

// ResolveLegacy resolves a recipe from the latest imported source version and
// returns only explicitly bound cards. In particular, a missing scene_id is
// not inferred from the recipe id.
func ResolveLegacy(db Store, recipeID string) (*LegacyResolution, error) {
	if db == nil {
		return nil, fmt.Errorf("database is nil")
	}
	recipeID = strings.TrimSpace(recipeID)
	if recipeID == "" {
		return nil, fmt.Errorf("recipe_id is empty")
	}
	recipeRow, err := db.LatestLegacyCatalogRow(LegacyTrackRecipe, recipeID)
	if err != nil {
		return nil, err
	}
	recipe, err := decodeLegacyObject(recipeRow.PayloadJSON)
	if err != nil {
		return nil, fmt.Errorf("decode legacy recipe %s: %w", recipeID, err)
	}
	resolution := &LegacyResolution{
		SourceSHA256: recipeRow.SourceSHA256, SourceVersion: recipeRow.SourceVersion, Recipe: recipe,
	}
	for _, binding := range []struct {
		field string
		track string
		out   *map[string]any
	}{
		{"style", LegacyTrackStyle, &resolution.Style},
		{"color", LegacyTrackColor, &resolution.Color},
		{"layout", LegacyTrackLayout, &resolution.Layout},
		{"scene_id", LegacyTrackScene, &resolution.Scene},
	} {
		cardID, err := legacyRecipeReference(recipe, binding.field)
		if err != nil {
			return nil, err
		}
		if cardID == "" {
			continue
		}
		row, err := db.LegacyCatalogRowBySource(binding.track, cardID, recipeRow.SourceSHA256)
		if err != nil {
			return nil, fmt.Errorf("resolve legacy recipe %s %s=%s: %w", recipeID, binding.field, cardID, err)
		}
		card, err := decodeLegacyObject(row.PayloadJSON)
		if err != nil {
			return nil, fmt.Errorf("decode legacy %s %s: %w", binding.track, cardID, err)
		}
		*binding.out = card
	}

	colorID, _ := legacyRecipeReference(recipe, "color")
	if colorID != "" && resolution.Color != nil {
		row, err := db.LegacyCatalogRowBySource(LegacyTrackLAMP, colorID, recipeRow.SourceSHA256)
		if err != nil {
			return nil, fmt.Errorf("resolve legacy recipe %s lamp=%s: %w", recipeID, colorID, err)
		}
		if resolution.LAMP, err = decodeLegacyValue(row.PayloadJSON); err != nil {
			return nil, fmt.Errorf("decode legacy lamp %s: %w", colorID, err)
		}
	}
	layoutID, _ := legacyRecipeReference(recipe, "layout")
	if layoutID != "" && resolution.Layout != nil {
		row, err := db.LegacyCatalogRowBySource(LegacyTrackCompGuide, layoutID, recipeRow.SourceSHA256)
		if err != nil {
			return nil, fmt.Errorf("resolve legacy recipe %s compguide=%s: %w", recipeID, layoutID, err)
		}
		if resolution.CompGuide, err = decodeLegacyValue(row.PayloadJSON); err != nil {
			return nil, fmt.Errorf("decode legacy compguide %s: %w", layoutID, err)
		}
	}
	return resolution, nil
}

func legacyRecipeReference(recipe map[string]any, field string) (string, error) {
	value, exists := recipe[field]
	if !exists || value == nil {
		return "", nil
	}
	cardID, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("legacy recipe %s field %s must be a string", text(recipe["id"]), field)
	}
	return cardID, nil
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
		return nil, fmt.Errorf("JSON is not an object")
	}
	return object, nil
}

func decodeLegacyValue(raw string) (any, error) {
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("JSON contains trailing content")
	}
	return value, nil
}
