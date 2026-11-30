package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

// LegacyCatalogRow is one immutable legacy catalog card version. The primary
// key is (card_id, track, source_sha256), so importing the same source twice is
// idempotent while a changed source creates a new version without deleting the
// previous one. The type lives in internal/zmf/catalog so catalog can persist
// cards without importing store.
type LegacyCatalogRow = catalog.LegacyCatalogRow

var legacyCatalogTracks = []string{"style", "color", "layout", "scene", "recipe", "lamp", "compguide"}

func ValidLegacyCatalogTrack(track string) bool {
	for _, candidate := range legacyCatalogTracks {
		if track == candidate {
			return true
		}
	}
	return false
}

// ImportLegacyCatalogRows appends legacy card versions. It is the only store
// operation that writes zmf_catalog_legacy.
func (d *DB) ImportLegacyCatalogRows(rows []LegacyCatalogRow) (int, error) {
	if d == nil {
		return 0, fmt.Errorf("database is nil")
	}
	for _, row := range rows {
		if strings.TrimSpace(row.CardID) == "" {
			return 0, fmt.Errorf("legacy catalog card_id is empty")
		}
		if !ValidLegacyCatalogTrack(row.Track) {
			return 0, fmt.Errorf("invalid legacy catalog track %q", row.Track)
		}
		if !json.Valid([]byte(row.PayloadJSON)) {
			return 0, fmt.Errorf("legacy catalog %s/%s payload is not valid JSON", row.Track, row.CardID)
		}
		if strings.TrimSpace(row.SourceSHA256) == "" || strings.TrimSpace(row.SourceVersion) == "" || strings.TrimSpace(row.ImportedAt) == "" {
			return 0, fmt.Errorf("legacy catalog %s/%s source metadata is incomplete", row.Track, row.CardID)
		}
	}
	if len(rows) == 0 {
		return 0, nil
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO zmf_catalog_legacy
(card_id, track, payload_json, source_sha256, source_version, imported_at)
VALUES (?,?,?,?,?,?)
ON CONFLICT(card_id, track, source_sha256) DO NOTHING`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	inserted := 0
	for _, row := range rows {
		result, err := stmt.Exec(row.CardID, row.Track, row.PayloadJSON, row.SourceSHA256, row.SourceVersion, row.ImportedAt)
		if err != nil {
			return 0, err
		}
		if affected, err := result.RowsAffected(); err == nil {
			inserted += int(affected)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

func (d *DB) LegacyCatalogCounts() (map[string]int, error) {
	counts := make(map[string]int, len(legacyCatalogTracks))
	for _, track := range legacyCatalogTracks {
		counts[track] = 0
	}
	rows, err := d.sql.Query(`SELECT track, COUNT(*) FROM zmf_catalog_legacy GROUP BY track`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var track string
		var count int
		if err := rows.Scan(&track, &count); err != nil {
			return nil, err
		}
		counts[track] = count
	}
	return counts, rows.Err()
}

func (d *DB) ListLegacyCatalog(track string) ([]LegacyCatalogRow, error) {
	if !ValidLegacyCatalogTrack(track) {
		return nil, fmt.Errorf("invalid legacy catalog track %q", track)
	}
	rows, err := d.sql.Query(`SELECT card_id, track, payload_json, source_sha256, source_version, imported_at
FROM zmf_catalog_legacy WHERE track = ? ORDER BY card_id, rowid DESC`, track)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LegacyCatalogRow{}
	for rows.Next() {
		row, err := scanLegacyCatalogRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (d *DB) LatestLegacyCatalogRow(track, cardID string) (LegacyCatalogRow, error) {
	if !ValidLegacyCatalogTrack(track) {
		return LegacyCatalogRow{}, fmt.Errorf("invalid legacy catalog track %q", track)
	}
	// imported_at is generated before the write lock, so rowid (the append
	// order of committed imports) is the only reliable version ordering.
	row, err := scanLegacyCatalogRow(d.sql.QueryRow(`SELECT card_id, track, payload_json, source_sha256, source_version, imported_at
FROM zmf_catalog_legacy WHERE track = ? AND card_id = ? ORDER BY rowid DESC LIMIT 1`, track, cardID))
	if errors.Is(err, sql.ErrNoRows) {
		return LegacyCatalogRow{}, ErrNotFound
	}
	return row, err
}

func (d *DB) LegacyCatalogRowBySource(track, cardID, sourceSHA256 string) (LegacyCatalogRow, error) {
	if !ValidLegacyCatalogTrack(track) {
		return LegacyCatalogRow{}, fmt.Errorf("invalid legacy catalog track %q", track)
	}
	row, err := scanLegacyCatalogRow(d.sql.QueryRow(`SELECT card_id, track, payload_json, source_sha256, source_version, imported_at
FROM zmf_catalog_legacy WHERE track = ? AND card_id = ? AND source_sha256 = ?`, track, cardID, sourceSHA256))
	if errors.Is(err, sql.ErrNoRows) {
		return LegacyCatalogRow{}, ErrNotFound
	}
	return row, err
}

func scanLegacyCatalogRow(scanner interface{ Scan(...any) error }) (LegacyCatalogRow, error) {
	var row LegacyCatalogRow
	err := scanner.Scan(&row.CardID, &row.Track, &row.PayloadJSON, &row.SourceSHA256, &row.SourceVersion, &row.ImportedAt)
	return row, err
}
