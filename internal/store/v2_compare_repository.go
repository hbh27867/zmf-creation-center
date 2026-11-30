package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// EnsureReviewAnnotations adds the JSON column in place without rewriting any
// existing evidence or verdict. Existing databases retain all review data.
func (d *DB) EnsureReviewAnnotations(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT name FROM pragma_table_info('zmf_evidence')`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		if strings.EqualFold(name, "annotations") {
			found = true
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if !found {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE zmf_evidence ADD COLUMN annotations TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CreateReviewDoc inserts a new local review draft atomically. Unlike PutDoc it
// never overwrites an existing draft when two windows race to write a plan.
func (d *DB) CreateReviewDoc(ctx context.Context, doc *Doc) error {
	if doc == nil || doc.Kind == "" || doc.ID == "" {
		return fmt.Errorf("review document kind/id required")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := Now()
	if doc.CreatedAt == "" {
		doc.CreatedAt = now
	}
	doc.UpdatedAt = now
	_, err := d.sql.ExecContext(ctx, `INSERT INTO docs (kind,id,name,data,created_at,updated_at,remote_id,remote_rev,dirty,deleted)
VALUES (?,?,?,?,?,?,?,?,?,?)`, doc.Kind, doc.ID, doc.Name, rawOr(doc.Data, "{}"), doc.CreatedAt, doc.UpdatedAt, doc.RemoteID, doc.RemoteRev, boolInt(doc.Dirty), boolInt(doc.Deleted))
	return err
}

// SaveReviewAnnotations is a compare-and-swap on the previous JSON. It writes
// only annotations; no provider, job, verdict or automatic reviewer is touched.
func (d *DB) SaveReviewAnnotations(ctx context.Context, taskID, pass, previous string, annotations []zmfseries.Annotation) (string, error) {
	raw, err := json.Marshal(annotations)
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	result, err := d.sql.ExecContext(ctx, `UPDATE zmf_evidence SET annotations=? WHERE task_id=? AND pass=? AND annotations=?`, string(raw), taskID, pass, previous)
	if err != nil {
		return "", err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if count != 1 {
		return "", fmt.Errorf("%w: annotations changed concurrently", ErrConflict)
	}
	return string(raw), nil
}

func (d *DB) ReviewAnnotations(ctx context.Context, taskID, pass string) (string, error) {
	var raw string
	err := d.sql.QueryRowContext(ctx, `SELECT annotations FROM zmf_evidence WHERE task_id=? AND pass=?`, taskID, pass).Scan(&raw)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return raw, err
}

// AnnotationTarget resolves the candidate/evidence/spec/file tuple before any
// write. A supplied SHA-256 is rechecked on disk; missing evidence is not a
// license to create a synthetic review record.
func (d *DB) AnnotationTarget(ctx context.Context, taskID, imageID string) (pass, sha, path string, err error) {
	err = d.sql.QueryRowContext(ctx, `SELECT pass,COALESCE(sha256,''),COALESCE(path,'') FROM zmf_evidence WHERE task_id=? AND image_id=? ORDER BY pass LIMIT 1`, taskID, imageID).Scan(&pass, &sha, &path)
	if err == sql.ErrNoRows {
		return "", "", "", ErrNotFound
	}
	if err != nil {
		return "", "", "", err
	}
	if _, err := d.GetZMFSpec(taskID); err != nil {
		return "", "", "", err
	}
	if sha != "" {
		if path == "" {
			return "", "", "", fmt.Errorf("%w: evidence path missing", ErrConflict)
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", "", "", fmt.Errorf("%w: image unreadable", ErrConflict)
		}
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), sha) {
			return "", "", "", fmt.Errorf("%w: image sha256 mismatch", ErrConflict)
		}
	}
	return pass, sha, path, nil
}

// CandidateAnnotationTarget resolves the candidate's own slot and image to an
// evidence/spec row; image IDs are never used to guess another slot's mapping.
func (d *DB) CandidateAnnotationTarget(ctx context.Context, slotID, imageID string) (taskID, pass, sha, path string, err error) {
	err = d.sql.QueryRowContext(ctx, `SELECT s.task_id,e.pass,COALESCE(e.sha256,''),COALESCE(e.path,'') FROM zmf_evidence e JOIN zmf_spec s ON s.task_id=e.task_id WHERE s.slot_id=? AND e.image_id=? AND s.imported=0 ORDER BY s.created_at DESC,e.pass LIMIT 1`, slotID, imageID).Scan(&taskID, &pass, &sha, &path)
	if err == sql.ErrNoRows {
		return "", "", "", "", ErrNotFound
	}
	return taskID, pass, sha, path, err
}

// ReviewTimeline returns evidence-backed runs for one series/slot, oldest first.
// Rows without outputs are omitted rather than presented as completed reruns.
func (d *DB) ReviewTimeline(ctx context.Context, seriesID, slotID, specHash string) ([]zmfseries.TimelineRun, error) {
	query := `SELECT s.task_id,s.run_id,s.semantic_signature,s.created_at,e.image_id,COALESCE(e.path,''),COALESCE(s.scope,'production'),e.pass,COALESCE(e.sha256,''),COALESCE(s.verdict,'')
FROM zmf_spec s JOIN zmf_evidence e ON e.task_id=s.task_id WHERE s.series_id=? AND s.slot_id=? AND s.imported=0`
	args := []any{seriesID, slotID}
	if specHash != "" {
		query += ` AND s.semantic_signature=?`
		args = append(args, specHash)
	}
	query += ` ORDER BY s.created_at,s.task_id,e.pass`
	rows, err := d.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []zmfseries.TimelineRun{}
	for rows.Next() {
		var run zmfseries.TimelineRun
		if err := rows.Scan(&run.TaskID, &run.RunID, &run.SpecHash, &run.CreatedAt, &run.ImageID, &run.Image, &run.Scope, &run.Pass, &run.SHA256, &run.Verdict); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}
