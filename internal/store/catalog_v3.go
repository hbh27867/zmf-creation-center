package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

var v3CatalogTracks = []string{"subject", "style", "lamp", "layout", "scene_family", "series_template"}

// V3Card and CatalogMapRow live in internal/zmf/catalog (see catalog_legacy.go
// for the import-cycle rationale); store re-exports them for existing callers.
type V3Card = catalog.V3Card

type CatalogMapRow = catalog.CatalogMapRow

func ValidV3CatalogTrack(track string) bool {
	for _, candidate := range v3CatalogTracks {
		if track == candidate {
			return true
		}
	}
	return false
}

func validMapAction(action string) bool {
	switch action {
	case "kept", "cleaned", "merged", "dropped":
		return true
	default:
		return false
	}
}

// LatestLegacySourceHash returns the source version imported last.
func (d *DB) LatestLegacySourceHash() (string, error) {
	var hash string
	err := d.sql.QueryRow(`SELECT source_sha256 FROM zmf_catalog_legacy ORDER BY rowid DESC LIMIT 1`).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return hash, err
}

func (d *DB) ListLegacyCatalogBySource(track, sourceSHA256 string) ([]LegacyCatalogRow, error) {
	if !ValidLegacyCatalogTrack(track) {
		return nil, fmt.Errorf("invalid legacy catalog track %q", track)
	}
	rows, err := d.sql.Query(`SELECT card_id, track, payload_json, source_sha256, source_version, imported_at
FROM zmf_catalog_legacy WHERE track = ? AND source_sha256 = ? ORDER BY card_id`, track, sourceSHA256)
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

// ReplaceV3Catalog atomically replaces one transform version of the derived
// catalog. Other transform versions are preserved so v3-1 stays auditable
// after v3-2 is generated.
func (d *DB) ReplaceV3Catalog(cards []V3Card, maps []CatalogMapRow) error {
	if d == nil {
		return fmt.Errorf("database is nil")
	}
	version := ""
	for _, card := range cards {
		if strings.TrimSpace(card.CardID) == "" || !ValidV3CatalogTrack(card.Track) {
			return fmt.Errorf("invalid v3 card %s/%s", card.Track, card.CardID)
		}
		switch card.Status {
		case "production", "probe", "retired", "review_pending":
		default:
			return fmt.Errorf("invalid v3 status %q for %s/%s", card.Status, card.Track, card.CardID)
		}
		if strings.TrimSpace(card.TransformVersion) == "" {
			return fmt.Errorf("v3 card %s/%s has empty transform_version", card.Track, card.CardID)
		}
		if version == "" {
			version = card.TransformVersion
		} else if version != card.TransformVersion {
			return fmt.Errorf("v3 cards mix transform versions %s and %s", version, card.TransformVersion)
		}
		switch card.Origin {
		case "derived", "manual":
		default:
			return fmt.Errorf("invalid v3 origin %q for %s/%s", card.Origin, card.Track, card.CardID)
		}
		if !json.Valid([]byte(card.PayloadJSON)) {
			return fmt.Errorf("v3 card %s/%s payload is not valid JSON", card.Track, card.CardID)
		}
		if card.SelectedN < 0 || card.TotalN < 0 || card.SelectedN > card.TotalN {
			return fmt.Errorf("v3 card %s/%s has invalid stats %d/%d", card.Track, card.CardID, card.SelectedN, card.TotalN)
		}
	}
	for _, row := range maps {
		if strings.TrimSpace(row.LegacyCardID) == "" || !ValidLegacyCatalogTrack(row.LegacyTrack) {
			return fmt.Errorf("invalid catalog map legacy key %s/%s", row.LegacyTrack, row.LegacyCardID)
		}
		if !validMapAction(row.Action) {
			return fmt.Errorf("invalid catalog map action %q", row.Action)
		}
		if row.TransformVersion != version {
			return fmt.Errorf("catalog map %s/%s has transform_version %q want %q",
				row.LegacyTrack, row.LegacyCardID, row.TransformVersion, version)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM zmf_catalog_map WHERE transform_version = ?`, version); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM zmf_catalog_v3 WHERE transform_version = ?`, version); err != nil {
		return err
	}
	cardStmt, err := tx.Prepare(`INSERT INTO zmf_catalog_v3
(card_id, track, payload_json, status, origin, transform_version, selected_n, total_n, motion_pass_rate, workflow_hash_segment, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer cardStmt.Close()
	for _, card := range cards {
		if _, err := cardStmt.Exec(card.CardID, card.Track, card.PayloadJSON, card.Status, card.Origin,
			card.TransformVersion, card.SelectedN, card.TotalN, card.MotionPassRate, card.WorkflowHashSegment, card.UpdatedAt); err != nil {
			return err
		}
	}
	mapStmt, err := tx.Prepare(`INSERT INTO zmf_catalog_map
(legacy_card_id, legacy_track, v3_card_id, v3_track, action, reason, transform_version)
VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer mapStmt.Close()
	for _, row := range maps {
		if _, err := mapStmt.Exec(row.LegacyCardID, row.LegacyTrack, row.V3CardID, row.V3Track, row.Action, row.Reason, row.TransformVersion); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) ListV3Cards(track string) ([]V3Card, error) {
	return d.listV3Cards(track, "")
}

func (d *DB) ListV3CardsVersion(track, transformVersion string) ([]V3Card, error) {
	if strings.TrimSpace(transformVersion) == "" {
		return nil, fmt.Errorf("transform_version is empty")
	}
	return d.listV3Cards(track, transformVersion)
}

func (d *DB) listV3Cards(track, transformVersion string) ([]V3Card, error) {
	if track != "" && !ValidV3CatalogTrack(track) {
		return nil, fmt.Errorf("invalid v3 catalog track %q", track)
	}
	query := `SELECT card_id, track, payload_json, status, origin, transform_version, selected_n, total_n, motion_pass_rate, workflow_hash_segment, updated_at FROM zmf_catalog_v3`
	args := []any{}
	clauses := []string{}
	if track != "" {
		clauses = append(clauses, `track = ?`)
		args = append(args, track)
	}
	if transformVersion != "" {
		clauses = append(clauses, `transform_version = ?`)
		args = append(args, transformVersion)
	}
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, ` AND `)
	}
	query += ` ORDER BY track, card_id`
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []V3Card{}
	for rows.Next() {
		var card V3Card
		var rate sql.NullFloat64
		if err := rows.Scan(&card.CardID, &card.Track, &card.PayloadJSON, &card.Status, &card.Origin,
			&card.TransformVersion, &card.SelectedN, &card.TotalN, &rate, &card.WorkflowHashSegment, &card.UpdatedAt); err != nil {
			return nil, err
		}
		if rate.Valid {
			value := rate.Float64
			card.MotionPassRate = &value
		}
		out = append(out, card)
	}
	return out, rows.Err()
}

// ListV3CardsLatest returns the cards of the transform version currently
// activated for reads. With no active version it returns an empty list instead
// of guessing the newest stored version.
func (d *DB) ListV3CardsLatest(track string) ([]V3Card, error) {
	version, err := d.CatalogActiveVersion()
	if err != nil {
		return nil, err
	}
	if version == "" {
		return []V3Card{}, nil
	}
	return d.ListV3CardsVersion(track, version)
}

// V3VersionSummary is one stored transform version with its card count.
type V3VersionSummary struct {
	Version string `json:"version"`
	Cards   int    `json:"cards"`
}

// ListV3Versions aggregates every stored transform version and its card count.
// It is read-only: no version is activated as a side effect.
func (d *DB) ListV3Versions() ([]V3VersionSummary, error) {
	rows, err := d.sql.Query(`SELECT transform_version, COUNT(*) FROM zmf_catalog_v3 GROUP BY transform_version ORDER BY transform_version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []V3VersionSummary{}
	for rows.Next() {
		var row V3VersionSummary
		if err := rows.Scan(&row.Version, &row.Cards); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AppendCatalogStatusLog writes one audit row to the existing status log. It
// does not create a new table; callers reuse the existing columns and actor
// convention established by SetCatalogActiveVersion.
func (d *DB) AppendCatalogStatusLog(cardID, track, fromStatus, toStatus, reason, actor string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`INSERT INTO zmf_catalog_status_log
	(card_id, track, from_status, to_status, reason, actor, created_at) VALUES (?,?,?,?,?,?,?)`,
		cardID, track, fromStatus, toStatus, reason, actor, Now())
	return err
}

const catalogActiveVersionKey = "zmf_catalog_active_version"

// CatalogActiveVersion reports the transform version the catalog serves.
// An empty string means nothing has been activated; readers must not guess.
func (d *DB) CatalogActiveVersion() (string, error) {
	var version string
	if err := d.GetKV(catalogActiveVersionKey, &version); err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(version), nil
}

// SetCatalogActiveVersion pins which transform version every read path
// resolves, and records one audit row. Catalog rows themselves are untouched.
func (d *DB) SetCatalogActiveVersion(version, reason string) error {
	version = strings.TrimSpace(version)
	reason = strings.TrimSpace(reason)
	if version == "" {
		return fmt.Errorf("active version 不能为空")
	}
	if utf8.RuneCountInString(reason) < 4 {
		return fmt.Errorf("active version change requires a reason of at least 4 characters")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	previous := ""
	var raw string
	if err := tx.QueryRow(`SELECT value FROM kv WHERE key=?`, catalogActiveVersionKey).Scan(&raw); err == nil {
		_ = json.Unmarshal([]byte(raw), &previous)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	encoded, err := json.Marshal(version)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO kv(key, value) VALUES(?,?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value`, catalogActiveVersionKey, string(encoded)); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO zmf_catalog_status_log
(card_id, track, from_status, to_status, reason, actor, created_at) VALUES (?,?,?,?,?,?,?)`,
		"active_version", "", previous, version, reason, "human", Now()); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) V3Card(track, cardID, version string) (V3Card, error) {
	if !ValidV3CatalogTrack(track) {
		return V3Card{}, fmt.Errorf("invalid v3 catalog track %q", track)
	}
	version = strings.TrimSpace(version)
	if version == "" {
		return V3Card{}, fmt.Errorf("transform_version is empty")
	}
	var card V3Card
	var rate sql.NullFloat64
	err := d.sql.QueryRow(`SELECT card_id, track, payload_json, status, origin, transform_version, selected_n, total_n, motion_pass_rate, workflow_hash_segment, updated_at
FROM zmf_catalog_v3 WHERE track = ? AND card_id = ? AND transform_version = ?`, track, cardID, version).
		Scan(&card.CardID, &card.Track, &card.PayloadJSON, &card.Status, &card.Origin,
			&card.TransformVersion, &card.SelectedN, &card.TotalN, &rate, &card.WorkflowHashSegment, &card.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return V3Card{}, ErrNotFound
	}
	if rate.Valid {
		value := rate.Float64
		card.MotionPassRate = &value
	}
	return card, err
}

func (d *DB) ListCatalogMap() ([]CatalogMapRow, error) {
	rows, err := d.sql.Query(`SELECT legacy_card_id, legacy_track, v3_card_id, v3_track, action, reason, transform_version
FROM zmf_catalog_map ORDER BY transform_version, legacy_track, legacy_card_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CatalogMapRow{}
	for rows.Next() {
		var row CatalogMapRow
		if err := rows.Scan(&row.LegacyCardID, &row.LegacyTrack, &row.V3CardID, &row.V3Track, &row.Action, &row.Reason, &row.TransformVersion); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// V3StyleImage resolves the legacy still mapped to a v3 style card, so the
// catalog grid can show a real screenshot for derived style entries.
func (d *DB) V3StyleImage(v3CardID string) (string, error) {
	var payload string
	err := d.sql.QueryRow(`SELECT l.payload_json FROM zmf_catalog_map m
JOIN zmf_catalog_legacy l ON l.card_id = m.legacy_card_id AND l.track = m.legacy_track
WHERE m.v3_card_id = ? AND m.v3_track = 'style' LIMIT 1`, v3CardID).Scan(&payload)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", err
	}
	var row map[string]any
	if json.Unmarshal([]byte(payload), &row) != nil {
		return "", nil
	}
	for _, key := range []string{"img", "image"} {
		if value, ok := row[key].(string); ok && strings.TrimSpace(value) != "" {
			return value, nil
		}
	}
	return "", nil
}

func (d *DB) V3Counts() (map[string]int, error) {
	counts := make(map[string]int, len(v3CatalogTracks))
	for _, track := range v3CatalogTracks {
		counts[track] = 0
	}
	rows, err := d.sql.Query(`SELECT track, COUNT(*) FROM zmf_catalog_v3 GROUP BY track`)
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

// SetV3CardStatus is the human-review override for a derived card's status.
// The status change and its audit log commit in one transaction; the reason is
// mandatory and must be at least four characters. It never touches
// reviewer_type or any acceptance ledger.
func (d *DB) SetV3CardStatus(track, cardID, status, reason string) (V3Card, error) {
	if !ValidV3CatalogTrack(track) {
		return V3Card{}, fmt.Errorf("invalid v3 catalog track %q", track)
	}
	switch status {
	case "production", "probe", "retired", "review_pending":
	default:
		return V3Card{}, fmt.Errorf("invalid v3 status %q", status)
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) < 4 {
		return V3Card{}, fmt.Errorf("status change requires a reason of at least 4 characters")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return V3Card{}, err
	}
	defer tx.Rollback()
	var raw string
	if err := tx.QueryRow(`SELECT value FROM kv WHERE key=?`, catalogActiveVersionKey).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return V3Card{}, ErrNotFound
		}
		return V3Card{}, err
	}
	var version string
	_ = json.Unmarshal([]byte(raw), &version)
	version = strings.TrimSpace(version)
	if version == "" {
		return V3Card{}, ErrNotFound
	}
	var fromStatus string
	if err := tx.QueryRow(`SELECT status FROM zmf_catalog_v3
WHERE track=? AND card_id=? AND transform_version=?`, track, cardID, version).Scan(&fromStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return V3Card{}, ErrNotFound
		}
		return V3Card{}, err
	}
	now := Now()
	if _, err := tx.Exec(`UPDATE zmf_catalog_v3 SET status=?, updated_at=? WHERE track=? AND card_id=? AND transform_version=?`,
		status, now, track, cardID, version); err != nil {
		return V3Card{}, err
	}
	if _, err := tx.Exec(`INSERT INTO zmf_catalog_status_log
(card_id, track, from_status, to_status, reason, actor, created_at) VALUES (?,?,?,?,?,?,?)`,
		cardID, track, fromStatus, status, reason, "human", now); err != nil {
		return V3Card{}, err
	}
	if err := tx.Commit(); err != nil {
		return V3Card{}, err
	}
	return d.V3Card(track, cardID, version)
}

// PutLedgerTemplateHash records the template hash (or pre_template_hash) for a
// ledger record without ever modifying the ledger itself.
func (d *DB) PutLedgerTemplateHash(recordID, hash, segment string) error {
	if strings.TrimSpace(recordID) == "" || strings.TrimSpace(hash) == "" {
		return fmt.Errorf("ledger template hash requires record_id and hash")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`INSERT INTO zmf_ledger_template_hash
(record_id, workflow_template_sha256, segment) VALUES (?,?,?)
ON CONFLICT(record_id) DO UPDATE SET workflow_template_sha256=excluded.workflow_template_sha256,
 segment=excluded.segment`, recordID, hash, segment)
	return err
}

func (d *DB) LedgerTemplateHashCounts() (computed, preTemplate int, err error) {
	rows, err := d.sql.Query(`SELECT segment, COUNT(*) FROM zmf_ledger_template_hash GROUP BY segment`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var segment string
		var count int
		if err := rows.Scan(&segment, &count); err != nil {
			return 0, 0, err
		}
		if segment == "pre_template_hash" {
			preTemplate += count
		} else {
			computed += count
		}
	}
	return computed, preTemplate, rows.Err()
}

type StatusLog struct {
	CardID     string `json:"cardId"`
	Track      string `json:"track"`
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	Reason     string `json:"reason"`
	Actor      string `json:"actor"`
	CreatedAt  string `json:"createdAt"`
}

// V3StatusLogs returns the most recent status changes for one card in one
// track; the same card id may appear in several tracks.
func (d *DB) V3StatusLogs(track, cardID string, limit int) ([]StatusLog, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := d.sql.Query(`SELECT card_id, track, from_status, to_status, reason, actor, created_at
FROM zmf_catalog_status_log WHERE card_id=? AND track=? ORDER BY id DESC LIMIT ?`, cardID, track, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusLog{}
	for rows.Next() {
		var item StatusLog
		if err := rows.Scan(&item.CardID, &item.Track, &item.FromStatus, &item.ToStatus, &item.Reason, &item.Actor, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
