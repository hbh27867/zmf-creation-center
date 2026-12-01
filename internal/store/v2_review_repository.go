package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func (r *SeriesRepository) AppendReview(ctx context.Context, review zmfseries.ReviewHistory) error {
	_, err := r.db.sql.ExecContext(ctx, `INSERT INTO zmf_review_history(review_id,candidate_id,action,before_json,after_json,reviewer_type,created_at) VALUES(?,?,?,?,?,?,?)`, review.ID, review.CandidateID, review.Action, review.BeforeJSON, review.AfterJSON, review.ReviewerType, timeText(review.CreatedAt, Now()))
	return repositoryError(err)
}

// SlotQuotaOverride implements zmfseries.QuotaOverrideSource: it reads the
// manual per-slot quota override written by the PATCH quota endpoint. A missing
// key is reported as found=false rather than an error.
func (r *SeriesRepository) SlotQuotaOverride(_ context.Context, seriesID string, slotNo int) (int, string, bool, error) {
	var stored struct {
		Need   int    `json:"need"`
		Reason string `json:"reason"`
	}
	err := r.db.GetKV(zmfseries.SlotQuotaOverrideKey(seriesID, slotNo), &stored)
	if errors.Is(err, ErrNotFound) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return stored.Need, stored.Reason, true, nil
}

func (r *SeriesRepository) LatestReview(ctx context.Context, candidateID string) (zmfseries.ReviewHistory, error) {
	var out zmfseries.ReviewHistory
	var created string
	err := r.db.sql.QueryRowContext(ctx, `SELECT review_id,candidate_id,action,before_json,after_json,reviewer_type,created_at FROM zmf_review_history WHERE candidate_id=? ORDER BY review_seq DESC LIMIT 1`, candidateID).Scan(&out.ID, &out.CandidateID, &out.Action, &out.BeforeJSON, &out.AfterJSON, &out.ReviewerType, &created)
	out.CreatedAt = parseTime(created)
	return out, repositoryError(err)
}

func (r *SeriesRepository) SaveSampleReport(ctx context.Context, report zmfseries.SampleReport) error {
	_, err := r.db.sql.ExecContext(ctx, `INSERT INTO zmf_review_sample_report(batch_id,sample_count,overturned,overturn_rate,warning,updated_at) VALUES(?,?,?,?,?,?)
ON CONFLICT(batch_id) DO UPDATE SET sample_count=excluded.sample_count,overturned=excluded.overturned,overturn_rate=excluded.overturn_rate,warning=excluded.warning,updated_at=excluded.updated_at`, report.BatchID, report.SampleCount, report.Overturned, report.OverturnRate, report.Warning, Now())
	return repositoryError(err)
}

func (r *SeriesRepository) ReviewBatch(ctx context.Context, batchID string) ([]zmfseries.SlotCandidate, error) {
	query := `SELECT ` + candidateColumns + ` FROM zmf_slot_candidate`
	args := []any{}
	if batchID != "" {
		query += ` WHERE batch_id=?`
		args = append(args, batchID)
	}
	rows, err := r.db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, repositoryError(err)
	}
	out := []zmfseries.SlotCandidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			rows.Close()
			return nil, repositoryError(err)
		}
		out = append(out, c)
	}
	if err := rows.Close(); err != nil {
		return nil, repositoryError(err)
	}
	for i := range out {
		scope, orientation, batch, path, sha, err := r.ReviewImageMetadata(ctx, out[i].ImageID)
		if err != nil {
			return nil, err
		}
		out[i].Scope, out[i].Orientation, out[i].BatchID, out[i].File, out[i].ImageSHA256 = scope, orientation, batch, path, sha
		if batch != "" {
			if _, err := r.db.sql.ExecContext(ctx, `INSERT OR IGNORE INTO zmf_review_candidate_batch(batch_id,candidate_id) VALUES(?,?)`, batch, out[i].ID); err != nil {
				return nil, repositoryError(err)
			}
		}
	}
	return out, nil
}

func (r *SeriesRepository) ReviewImageMetadata(ctx context.Context, imageID string) (scope, orientation, batch, path, sha string, err error) {
	scope, orientation, batch = "production", "landscape", ""
	err = r.db.sql.QueryRowContext(ctx, `SELECT COALESCE(s.scope,'production'),COALESCE(s.orientation,'landscape'),COALESCE(s.batch_id,''),COALESCE(e.path,''),COALESCE(e.sha256,'') FROM zmf_evidence e JOIN zmf_spec s ON s.task_id=e.task_id WHERE e.image_id=? AND s.imported=0 LIMIT 1`, imageID).Scan(&scope, &orientation, &batch, &path, &sha)
	if err == nil {
		return
	}
	if err != sql.ErrNoRows {
		var nightScope, nightOrientation, nightBatch, nightPath, nightSHA string
		nightErr := r.db.sql.QueryRowContext(ctx, `SELECT COALESCE(json_extract(i.generate_request_json,'$.scope'),'production'),COALESCE(json_extract(i.generate_request_json,'$.orientation'),'landscape'),COALESCE(json_extract(i.generate_request_json,'$.batch_id'),''),COALESCE(e.path,''),COALESCE(e.sha256,'') FROM zmf_v2_night_evidence e JOIN zmf_v2_night_spec s ON s.task_id=e.task_id AND s.item_id=e.item_id JOIN zmf_v2_night_item i ON i.item_id=s.item_id WHERE e.image_id=? ORDER BY CASE WHEN e.pass_name='krea2_refine' THEN 0 ELSE 1 END LIMIT 1`, imageID).Scan(&nightScope, &nightOrientation, &nightBatch, &nightPath, &nightSHA)
		if nightErr == nil {
			return nightScope, nightOrientation, nightBatch, nightPath, nightSHA, nil
		}
	}
	path, sha = "", ""
	err = r.db.sql.QueryRowContext(ctx, `SELECT COALESCE(path,''),COALESCE(sha256,'') FROM images WHERE id=?`, imageID).Scan(&path, &sha)
	if err == sql.ErrNoRows {
		err = nil
	}
	return
}

func (r *SeriesRepository) SaveReviewBatchMetadata(ctx context.Context, candidate zmfseries.SlotCandidate) error {
	if candidate.BatchID == "" {
		return nil
	}
	_, err := r.db.sql.ExecContext(ctx, `INSERT OR IGNORE INTO zmf_review_candidate_batch(batch_id,candidate_id) VALUES(?,?)`, candidate.BatchID, candidate.ID)
	if err != nil {
		return repositoryError(err)
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return err
	}
	_, err = r.db.sql.ExecContext(ctx, `INSERT INTO zmf_review_candidate_snapshot(candidate_id,batch_id,snapshot_json) VALUES(?,?,?) ON CONFLICT(candidate_id) DO UPDATE SET batch_id=excluded.batch_id,snapshot_json=excluded.snapshot_json`, candidate.ID, candidate.BatchID, string(raw))
	return repositoryError(err)
}

func (r *SeriesRepository) ReviewBatchWarning(ctx context.Context, batchID string) (string, error) {
	var warning string
	err := r.db.sql.QueryRowContext(ctx, `SELECT warning FROM zmf_review_sample_report WHERE batch_id=?`, batchID).Scan(&warning)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return warning, repositoryError(err)
}

func (r *SeriesRepository) ReviewBatchWarnings(ctx context.Context) (map[string]string, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT batch_id,warning FROM zmf_review_sample_report WHERE warning IN ('yellow','red')`)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var batch, warning string
		if err := rows.Scan(&batch, &warning); err != nil {
			return nil, repositoryError(err)
		}
		out[batch] = warning
	}
	return out, repositoryError(rows.Err())
}

func (r *SeriesRepository) String() string { return fmt.Sprintf("SeriesRepository(%p)", r) }
