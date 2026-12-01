package catalog

import "time"

// The persistence types and the narrow store surface live in catalog so that
// catalog never imports internal/store: store imports spec, spec imports
// catalog, so a catalog → store edge would close an import cycle. store keeps
// these card types as aliases and its *store.DB implements Store, which lets
// callers keep passing *store.DB into the legacy/v3/control helpers.

// LegacyCatalogRow is one immutable legacy catalog card version. The primary
// key is (card_id, track, source_sha256), so importing the same source twice is
// idempotent while a changed source creates a new version without deleting the
// previous one.
type LegacyCatalogRow struct {
	CardID        string `json:"cardId"`
	Track         string `json:"track"`
	PayloadJSON   string `json:"-"`
	SourceSHA256  string `json:"sourceSha256"`
	SourceVersion string `json:"sourceVersion"`
	ImportedAt    string `json:"importedAt"`
}

// V3Card is one derived v3 catalog card.
type V3Card struct {
	CardID              string   `json:"cardId"`
	Track               string   `json:"track"`
	PayloadJSON         string   `json:"-"`
	Status              string   `json:"status"`
	Origin              string   `json:"origin"`
	TransformVersion    string   `json:"transformVersion"`
	SelectedN           int      `json:"selectedN"`
	TotalN              int      `json:"totalN"`
	MotionPassRate      *float64 `json:"motionPassRate,omitempty"`
	WorkflowHashSegment string   `json:"workflowHashSegment"`
	UpdatedAt           string   `json:"updatedAt"`
}

// CatalogMapRow is one legacy → v3 lineage edge.
type CatalogMapRow struct {
	LegacyCardID     string `json:"legacyCardId"`
	LegacyTrack      string `json:"legacyTrack"`
	V3CardID         string `json:"v3CardId"`
	V3Track          string `json:"v3Track"`
	Action           string `json:"action"`
	Reason           string `json:"reason"`
	TransformVersion string `json:"transformVersion"`
}

// Store is the persistence surface the catalog pipeline needs. *store.DB
// implements it; tests may pass any implementation with the same methods.
type Store interface {
	ImportLegacyCatalogRows(rows []LegacyCatalogRow) (int, error)
	LatestLegacyCatalogRow(track, cardID string) (LegacyCatalogRow, error)
	LegacyCatalogRowBySource(track, cardID, sourceSHA256 string) (LegacyCatalogRow, error)
	LatestLegacySourceHash() (string, error)
	ListLegacyCatalogBySource(track, sourceSHA256 string) ([]LegacyCatalogRow, error)
	ReplaceV3Catalog(cards []V3Card, maps []CatalogMapRow) error
	ListV3Cards(track string) ([]V3Card, error)
	V3Card(track, cardID, version string) (V3Card, error)
	CatalogActiveVersion() (string, error)
	ListCatalogMap() ([]CatalogMapRow, error)
	PutLedgerTemplateHash(recordID, hash, segment string) error
}

// nowStamp matches store.Now so imported_at/template hashes keep the same
// timestamp shape after the type move.
func nowStamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }
