package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// AcceptanceSample mirrors one public acceptance-ledger row. PreviewPath is a
// locally resolved contact-sheet path; it is never represented as an original
// generated image.
type AcceptanceSample struct {
	Plan            string `json:"plan"`
	ID              string `json:"id"`
	Graph           string `json:"graph"`
	RunID           string `json:"run_id"`
	PairID          string `json:"pair_id"`
	Variant         string `json:"variant"`
	Verdict         string `json:"verdict"`
	VerdictZH       string `json:"verdict_zh"`
	Title           string `json:"title"`
	Seed            string `json:"seed"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	ContactSheet    string `json:"contact_sheet"`
	ContactSheetURL string `json:"contact_sheet_url"`
	SourceRef       string `json:"source_ref"`
	ImageFilename   string `json:"image_filename"`
	ImageSHA256     string `json:"image_sha256"`
	CompletedAt     string `json:"completed_at"`
	SourceImage     string `json:"source_image"`
	SourceAssetID   string `json:"source_asset_id"`
	PromptSHA256    string `json:"prompt_sha256"`
	PreviewPath     string `json:"preview_path,omitempty"`
	PreviewExists   bool   `json:"preview_exists,omitempty"`
}

type AcceptanceImportReport struct {
	BatchID        string         `json:"batchId"`
	Inserted       int            `json:"inserted"`
	Existing       int            `json:"existing"`
	PreviewOnly    int            `json:"previewOnly"`
	MissingPreview int            `json:"missingPreview"`
	Summary        ZMFBatchReport `json:"summary"`
}

// ImportAcceptanceBatch is atomic and idempotent. Existing imported task IDs
// are checked but never updated. Missing reject reasons stay empty, including
// for rejected rows; the source ledger does not contain that information.
func (d *DB) ImportAcceptanceBatch(batchID string, samples []AcceptanceSample) (AcceptanceImportReport, error) {
	report := AcceptanceImportReport{BatchID: batchID}
	if batchID == "" {
		return report, fmt.Errorf("batchId 不能为空")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	now := Now()
	for _, row := range samples {
		taskID := batchID + ":" + row.ID
		var imported int
		var existingBatch string
		err := tx.QueryRow(`SELECT imported, batch_id FROM zmf_spec WHERE task_id=?`, taskID).Scan(&imported, &existingBatch)
		if err == nil {
			if imported != 1 || existingBatch != batchID {
				return report, fmt.Errorf("task %s collides with a non-imported or different batch", taskID)
			}
			report.Existing++
			report.PreviewOnly++
			continue
		}
		if err != sql.ErrNoRows {
			return report, err
		}

		runID := batchID + ":run:" + row.RunID
		imageID := batchID + ":image:" + row.ID
		preview := ""
		report.PreviewOnly++
		if row.PreviewExists {
			preview = row.PreviewPath
		} else {
			report.MissingPreview++
		}
		createdAt := row.CompletedAt
		if createdAt == "" {
			createdAt = now
		}
		runMeta, _ := json.Marshal(map[string]any{
			"zmfImportedBatch": batchID, "sourceLedgerId": row.ID, "sourceRunId": row.RunID,
			"zmfVerdict": row.Verdict, "zmfRejectReason": "", "previewOnly": true,
		})
		imageMeta, _ := json.Marshal(map[string]any{
			"zmfImportedBatch": batchID, "sourceLedgerId": row.ID, "sourceAssetId": row.SourceAssetID,
			"originalFilename": row.ImageFilename, "originalSha256": row.ImageSHA256,
			"contactSheet": row.ContactSheet, "contactSheetUrl": row.ContactSheetURL,
			"previewOnly": true, "previewAvailable": row.PreviewExists,
		})
		result, err := tx.Exec(`INSERT OR IGNORE INTO runs
(id, created_at, updated_at, mode, title, original_request, recipe, source, status, group_id, remote_run_id, meta)
VALUES (?,?,?,'single',?,?,'{}','acceptance_ledger','done',?,?,?)`,
			runID, createdAt, now, row.Title, row.ID+" / "+row.Graph, row.Plan, row.RunID, string(runMeta))
		if err != nil {
			return report, err
		}
		inserted, _ := result.RowsAffected()
		if inserted == 0 {
			return report, fmt.Errorf("run id collision for %s", runID)
		}
		if _, err := tx.Exec(`INSERT INTO images
(id, run_id, idx, status, path, thumb, width, height, sha256, theme, prompt, remote_task_id, created_at, updated_at, meta)
VALUES (?,?,0,'done',?,?,?,?,?,?,?,?,?,?,?)`,
			imageID, runID, preview, preview, row.Width, row.Height, row.ImageSHA256, row.Title, "", row.RunID, createdAt, now, string(imageMeta)); err != nil {
			return report, err
		}
		evidenceRow := row
		evidenceRow.PreviewPath, evidenceRow.PreviewExists = "", false
		data, err := json.Marshal(evidenceRow)
		if err != nil {
			return report, err
		}
		if _, err := tx.Exec(`INSERT INTO zmf_spec
(task_id, run_id, theme_id, recipe_id, source_data_hash, compiler_version, semantic_signature,
 data, verdict, reject_reason, created_at, updated_at, orientation, scope, batch_id, pair_id,
 source_asset_id, imported)
VALUES (?,?,?,?,?,?,?,?,?,'',?,?,?,'experiment',?,?,?,1)`,
			taskID, runID, row.Title, row.Plan, row.ImageSHA256, "acceptance-ledger-20261129-v1",
			"acceptance:"+row.PromptSHA256, string(data), row.Verdict, createdAt, now, "landscape", batchID,
			row.PairID, row.SourceAssetID); err != nil {
			return report, err
		}
		if _, err := tx.Exec(`INSERT INTO zmf_evidence
(task_id, image_id, pass, sha256, width, height, backend, path, thumb)
VALUES (?,?,?,?,?,?,'acceptance_ledger',?,?)`,
			taskID, imageID, "acceptance_"+batchID, row.ImageSHA256, row.Width, row.Height, preview, preview); err != nil {
			return report, err
		}
		if _, err := tx.Exec(`INSERT INTO runs_fts(run_id, text) VALUES (?,?)`, runID, row.Title+"\n"+row.Plan+"\n"+row.ID); err != nil {
			return report, err
		}
		report.Inserted++
	}
	if err := tx.Commit(); err != nil {
		return report, err
	}
	report.Summary, err = d.ZMFBatchReport(batchID)
	return report, err
}
