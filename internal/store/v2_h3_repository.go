package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// H3Repository adapts the v2 clip graph to h3.Repository. It only performs
// local SQLite operations: constructing or using it never creates an H3 client
// and cannot submit a paid task.
type H3Repository struct{ db *DB }

func NewH3Repository(db *DB) *H3Repository { return &H3Repository{db: db} }

var _ h3.Repository = (*H3Repository)(nil)

const h3ClipColumns = `c.clip_id,c.slot_id,c.image_id,c.orientation,c.h3_prompt,c.h3_task_id,
c.resolution,c.duration,c.status,c.retry_count,c.cost_usd,c.file_path,c.verdict,
c.verdict_reason,c.error_code,c.error_message,c.created_at,s.series_id`

var errH3RepositoryNotConfigured = errors.New("H3 repository is not configured")
var errH3ClipSeriesMismatch = errors.New("clip slot does not belong to the supplied series")

func (r *H3Repository) Create(clip h3.Clip) error {
	if r == nil || r.db == nil {
		return errH3RepositoryNotConfigured
	}
	if err := validateH3ClipWrite(clip); err != nil {
		return err
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()

	created := timeText(clip.CreatedAt, Now())
	updated := Now()
	// The INSERT is a single SQLite statement. clip_id's PRIMARY KEY is the
	// cross-process uniqueness boundary; no read-then-insert check is used.
	result, err := r.db.sql.Exec(`INSERT INTO zmf_clip
(clip_id,slot_id,image_id,orientation,h3_prompt,h3_task_id,resolution,duration,status,
 retry_count,cost_usd,file_path,verdict,verdict_reason,error_code,error_message,created_at,updated_at)
SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?
WHERE EXISTS (SELECT 1 FROM zmf_shot_slot WHERE slot_id=? AND series_id=?)`,
		clip.ID, clip.SlotID, clip.ImageID, clip.Orientation, clip.H3Prompt, clip.H3TaskID,
		clip.Resolution, clip.Duration, clip.Status, clip.RetryCount, clip.CostUSD, clip.FilePath,
		clip.Verdict, clip.VerdictReason, clip.ErrorCode, clip.ErrorMessage, created, updated,
		clip.SlotID, clip.SeriesID)
	if err != nil {
		return h3WriteError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: slot %q series %q", errH3ClipSeriesMismatch, clip.SlotID, clip.SeriesID)
	}
	return nil
}

func (r *H3Repository) Get(id string) (h3.Clip, error) {
	if r == nil || r.db == nil {
		return h3.Clip{}, errH3RepositoryNotConfigured
	}
	clip, err := scanH3Clip(r.db.sql.QueryRow(`SELECT `+h3ClipColumns+
		` FROM zmf_clip c JOIN zmf_shot_slot s ON s.slot_id=c.slot_id WHERE c.clip_id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return h3.Clip{}, h3.ErrNotFound
	}
	return clip, err
}

func (r *H3Repository) Update(clip h3.Clip) error {
	if r == nil || r.db == nil {
		return errH3RepositoryNotConfigured
	}
	if err := validateH3ClipWrite(clip); err != nil {
		return err
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()

	var exists int
	if err := r.db.sql.QueryRow(`SELECT 1 FROM zmf_clip WHERE clip_id=?`, clip.ID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return h3.ErrNotFound
		}
		return err
	}
	result, err := r.db.sql.Exec(`UPDATE zmf_clip SET
slot_id=?,image_id=?,orientation=?,h3_prompt=?,h3_task_id=?,resolution=?,duration=?,status=?,
retry_count=?,cost_usd=?,file_path=?,verdict=?,verdict_reason=?,error_code=?,error_message=?,updated_at=?
WHERE clip_id=? AND EXISTS (SELECT 1 FROM zmf_shot_slot WHERE slot_id=? AND series_id=?)`,
		clip.SlotID, clip.ImageID, clip.Orientation, clip.H3Prompt, clip.H3TaskID,
		clip.Resolution, clip.Duration, clip.Status, clip.RetryCount, clip.CostUSD, clip.FilePath,
		clip.Verdict, clip.VerdictReason, clip.ErrorCode, clip.ErrorMessage, Now(), clip.ID,
		clip.SlotID, clip.SeriesID)
	if err != nil {
		return h3WriteError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: clip %q slot %q series %q", errH3ClipSeriesMismatch, clip.ID, clip.SlotID, clip.SeriesID)
	}
	return nil
}

func (r *H3Repository) RecoverSubmitting() (int, error) {
	if r == nil || r.db == nil {
		return 0, errH3RepositoryNotConfigured
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	result, err := r.db.sql.Exec(`UPDATE zmf_clip SET status='unknown', error_code='WORKER_CRASH', error_message='提交中重启；禁止重复提交，等待人工对账', updated_at=? WHERE status='submitting'`, Now())
	if err != nil {
		return 0, h3WriteError(err)
	}
	count, err := result.RowsAffected()
	return int(count), err
}

func (r *H3Repository) ListBySeries(seriesID string) ([]h3.Clip, error) {
	if r == nil || r.db == nil {
		return nil, errH3RepositoryNotConfigured
	}
	rows, err := r.db.sql.Query(`SELECT `+h3ClipColumns+
		` FROM zmf_clip c JOIN zmf_shot_slot s ON s.slot_id=c.slot_id
WHERE s.series_id=? ORDER BY c.created_at DESC,c.clip_id`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []h3.Clip{}
	for rows.Next() {
		clip, err := scanH3Clip(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, clip)
	}
	return out, rows.Err()
}

func validateH3ClipWrite(clip h3.Clip) error {
	if strings.TrimSpace(clip.ID) == "" || strings.TrimSpace(clip.SlotID) == "" || strings.TrimSpace(clip.ImageID) == "" {
		return errors.New("H3 clip id, slot_id and image_id are required")
	}
	switch clip.Status {
	case h3.StatusSubmitting, h3.StatusSubmitted, h3.StatusRunning, h3.StatusSucceeded,
		h3.StatusFailed, h3.StatusCancelled, h3.StatusUnknown:
	default:
		return fmt.Errorf("invalid H3 clip status %q", clip.Status)
	}
	// Selection vocabulary belongs to zmf_slot_candidate, not H3 review. Empty
	// and pending are accepted for compatibility with interrupted local writes.
	switch clip.Verdict {
	case "", h3.VerdictPending, h3.VerdictPass, h3.VerdictReject:
	default:
		return fmt.Errorf("invalid H3 clip verdict %q", clip.Verdict)
	}
	return nil
}

func h3WriteError(err error) error {
	if err == nil {
		return nil
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		switch sqliteErr.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
			return h3.ErrDuplicate
		}
	}
	// Keep a message fallback for driver versions that expose only the base
	// SQLITE_CONSTRAINT code.
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "unique constraint failed") || strings.Contains(message, "primary key constraint failed") {
		return h3.ErrDuplicate
	}
	return err
}

func scanH3Clip(row interface{ Scan(...any) error }) (h3.Clip, error) {
	var clip h3.Clip
	var orientation, status, verdict, reason, created string
	err := row.Scan(&clip.ID, &clip.SlotID, &clip.ImageID, &orientation, &clip.H3Prompt, &clip.H3TaskID,
		&clip.Resolution, &clip.Duration, &status, &clip.RetryCount, &clip.CostUSD, &clip.FilePath,
		&verdict, &reason, &clip.ErrorCode, &clip.ErrorMessage, &created, &clip.SeriesID)
	if err != nil {
		return h3.Clip{}, err
	}
	clip.Orientation = h3.Orientation(orientation)
	clip.Status = h3.Status(status)
	clip.Verdict = h3.Verdict(verdict)
	clip.VerdictReason = h3.VerdictReason(reason)
	clip.CreatedAt, err = parseH3ClipTime(created)
	if err != nil {
		return h3.Clip{}, fmt.Errorf("parse zmf_clip.created_at for %q: %w", clip.ID, err)
	}
	// DownloadURL is intentionally absent: h3.Clip documents it as transient.
	return clip, nil
}

func parseH3ClipTime(value string) (time.Time, error) {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
		"2006-01-02",
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, errors.New("invalid timestamp")
}
