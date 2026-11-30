package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// ZMFSpecV2 keeps the original ZMFSpec contract intact while adding the v2
// graph and provenance fields. Nil series/slot IDs represent historical or
// standalone evidence that has not been assembled into a series.
type ZMFSpecV2 struct {
	ZMFSpec
	SeriesID      *string `json:"seriesId,omitempty"`
	SlotID        *string `json:"slotId,omitempty"`
	Orientation   string  `json:"orientation"`
	RefImagePath  string  `json:"refImagePath,omitempty"`
	Scope         string  `json:"scope"`
	BatchID       string  `json:"batchId,omitempty"`
	PairID        string  `json:"pairId,omitempty"`
	SourceAssetID string  `json:"sourceAssetId,omitempty"`
	Imported      bool    `json:"imported"`
}

type ZMFEvidenceV2 struct {
	ZMFEvidence
	TriagePass  bool   `json:"triagePass"`
	BatchReason string `json:"batchReason,omitempty"`
	NullNote    string `json:"nullNote,omitempty"`
	SeriesCheck string `json:"seriesCheck,omitempty"`
	MotionCheck string `json:"motionCheck,omitempty"`
	MotionRisk  bool   `json:"motionRisk"`
}

const zmfSpecV2Cols = zmfSpecCols + `, series_id, slot_id, orientation, ref_image_path, scope,
batch_id, pair_id, source_asset_id, imported`

func normalizeZMFV2Defaults(s *ZMFSpecV2) error {
	if strings.TrimSpace(s.TaskID) == "" || strings.TrimSpace(s.RunID) == "" {
		return fmt.Errorf("ZMF taskId/runId 不能为空")
	}
	if len(s.Data) == 0 {
		s.Data = json.RawMessage(`{}`)
	}
	var verdict string
	var err error
	if strings.TrimSpace(strings.ToLower(s.Verdict)) == "null" {
		verdict = "null"
	} else {
		verdict, err = NormalizeZMFVerdict(s.Verdict)
		if err != nil {
			return err
		}
	}
	s.Verdict = verdict
	if s.Orientation == "" {
		s.Orientation = "landscape"
	}
	if s.Scope == "" {
		s.Scope = "production"
	}
	if !json.Valid(s.Data) {
		return fmt.Errorf("ZMF data 不是合法 JSON")
	}
	return nil
}

// PutZMFSpecV2 writes all v2 fields. A supplied human verdict/reject reason is
// used only on insert, so a compiler refresh cannot silently overwrite review.
func (d *DB) PutZMFSpecV2(spec ZMFSpecV2) error {
	if err := normalizeZMFV2Defaults(&spec); err != nil {
		return err
	}
	now := Now()
	if spec.CreatedAt == "" {
		spec.CreatedAt = now
	}
	spec.UpdatedAt = now
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`INSERT INTO zmf_spec
(task_id, run_id, theme_id, recipe_id, model_profile_hash, source_data_hash, compiler_version,
 semantic_signature, prompt, negative_prompt, data, auto_pass, verdict, reject_reason, created_at, updated_at,
 series_id, slot_id, orientation, ref_image_path, scope, batch_id, pair_id, source_asset_id, imported)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(task_id) DO UPDATE SET run_id=excluded.run_id, theme_id=excluded.theme_id,
 recipe_id=excluded.recipe_id, model_profile_hash=excluded.model_profile_hash,
 source_data_hash=excluded.source_data_hash, compiler_version=excluded.compiler_version,
 semantic_signature=excluded.semantic_signature, prompt=excluded.prompt,
 negative_prompt=excluded.negative_prompt, data=excluded.data, auto_pass=excluded.auto_pass,
 updated_at=excluded.updated_at, series_id=excluded.series_id, slot_id=excluded.slot_id,
 orientation=excluded.orientation, ref_image_path=excluded.ref_image_path, scope=excluded.scope,
 batch_id=excluded.batch_id, pair_id=excluded.pair_id, source_asset_id=excluded.source_asset_id,
 imported=excluded.imported`,
		spec.TaskID, spec.RunID, spec.ThemeID, spec.RecipeID, spec.ModelProfileHash,
		spec.SourceDataHash, spec.CompilerVersion, spec.SemanticSignature, spec.Prompt,
		spec.NegativePrompt, string(spec.Data), boolInt(spec.AutoPass), spec.Verdict,
		spec.RejectReason, spec.CreatedAt, now, nullString(spec.SeriesID), nullString(spec.SlotID),
		spec.Orientation, spec.RefImagePath, spec.Scope, spec.BatchID, spec.PairID,
		spec.SourceAssetID, boolInt(spec.Imported))
	if isDuplicateZMFSignature(err) {
		return ErrDuplicateZMFSignature
	}
	return err
}

func nullString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func scanZMFSpecV2(row interface{ Scan(...any) error }) (ZMFSpecV2, error) {
	var s ZMFSpecV2
	var data string
	var seriesID, slotID sql.NullString
	var auto, imported int
	err := row.Scan(&s.TaskID, &s.RunID, &s.ThemeID, &s.RecipeID, &s.CatalogMode, &s.ModelProfileHash,
		&s.SourceDataHash, &s.CompilerVersion, &s.SemanticSignature, &s.Prompt,
		&s.NegativePrompt, &data, &auto, &s.Verdict, &s.RejectReason, &s.CreatedAt, &s.UpdatedAt,
		&seriesID, &slotID, &s.Orientation, &s.RefImagePath, &s.Scope, &s.BatchID, &s.PairID,
		&s.SourceAssetID, &imported)
	if err != nil {
		return s, err
	}
	s.Data = json.RawMessage(data)
	s.AutoPass, s.Imported = auto == 1, imported == 1
	if seriesID.Valid && seriesID.String != "" {
		value := seriesID.String
		s.SeriesID = &value
	}
	if slotID.Valid && slotID.String != "" {
		value := slotID.String
		s.SlotID = &value
	}
	return s, nil
}

func (d *DB) GetZMFSpecV2(taskID string) (ZMFSpecV2, error) {
	s, err := scanZMFSpecV2(d.sql.QueryRow(`SELECT `+zmfSpecV2Cols+` FROM zmf_spec WHERE task_id=?`, taskID))
	if err == sql.ErrNoRows {
		return s, ErrNotFound
	}
	return s, err
}

const zmfEvidenceV2Cols = `task_id, image_id, pass, sha256, width, height, prompt_id, backend, path, thumb,
triage_pass, batch_reason, null_note, series_check, motion_check, motion_risk`

func (d *DB) PutZMFEvidenceV2(e ZMFEvidenceV2) error {
	if strings.TrimSpace(e.TaskID) == "" || strings.TrimSpace(e.ImageID) == "" {
		return fmt.Errorf("ZMF evidence taskId/imageId 不能为空")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`INSERT INTO zmf_evidence
(task_id, image_id, pass, sha256, width, height, prompt_id, backend, path, thumb,
 triage_pass, batch_reason, null_note, series_check, motion_check, motion_risk)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(task_id, pass) DO UPDATE SET image_id=excluded.image_id, sha256=excluded.sha256,
 width=excluded.width, height=excluded.height, prompt_id=excluded.prompt_id,
 backend=excluded.backend, path=excluded.path, thumb=excluded.thumb,
 triage_pass=excluded.triage_pass, batch_reason=excluded.batch_reason, null_note=excluded.null_note,
 series_check=excluded.series_check, motion_check=excluded.motion_check, motion_risk=excluded.motion_risk`,
		e.TaskID, e.ImageID, e.Pass, e.SHA256, e.Width, e.Height, e.PromptID, e.Backend,
		e.Path, e.Thumb, boolInt(e.TriagePass), e.BatchReason, e.NullNote, e.SeriesCheck,
		e.MotionCheck, boolInt(e.MotionRisk))
	return err
}

func scanZMFEvidenceV2(row interface{ Scan(...any) error }) (ZMFEvidenceV2, error) {
	var e ZMFEvidenceV2
	var triage, risk int
	err := row.Scan(&e.TaskID, &e.ImageID, &e.Pass, &e.SHA256, &e.Width, &e.Height,
		&e.PromptID, &e.Backend, &e.Path, &e.Thumb, &triage, &e.BatchReason, &e.NullNote,
		&e.SeriesCheck, &e.MotionCheck, &risk)
	e.TriagePass, e.MotionRisk = triage == 1, risk == 1
	return e, err
}

func (d *DB) GetZMFEvidenceV2(taskID, pass string) (ZMFEvidenceV2, error) {
	e, err := scanZMFEvidenceV2(d.sql.QueryRow(`SELECT `+zmfEvidenceV2Cols+` FROM zmf_evidence WHERE task_id=? AND pass=?`, taskID, pass))
	if err == sql.ErrNoRows {
		return e, ErrNotFound
	}
	return e, err
}

// BatchPlanCount is the four-state distribution for one immutable batch plan.
type BatchPlanCount struct {
	Total    int `json:"total"`
	Selected int `json:"selected"`
	Backup   int `json:"backup"`
	Rejected int `json:"rejected"`
	Null     int `json:"null"`
}

type ZMFBatchReport struct {
	BatchID string                    `json:"batchId"`
	Total   int                       `json:"total"`
	Rated   int                       `json:"rated"`
	Plans   map[string]BatchPlanCount `json:"plans"`
}

// ZMFBatchReport derives rates from the stored ledger without inferring any
// missing reject reason or changing a null verdict.
func (d *DB) ZMFBatchReport(batchID string) (ZMFBatchReport, error) {
	report := ZMFBatchReport{BatchID: batchID, Plans: map[string]BatchPlanCount{}}
	rows, err := d.sql.Query(`SELECT recipe_id, verdict, COUNT(*) FROM zmf_spec WHERE imported=1 AND batch_id=? GROUP BY recipe_id, verdict`, batchID)
	if err != nil {
		return report, err
	}
	for rows.Next() {
		var plan, verdict string
		var count int
		if err := rows.Scan(&plan, &verdict, &count); err != nil {
			rows.Close()
			return report, err
		}
		p := report.Plans[plan]
		p.Total += count
		switch verdict {
		case "selected":
			p.Selected += count
		case "backup":
			p.Backup += count
		case "rejected":
			p.Rejected += count
		case "null":
			p.Null += count
		default:
			rows.Close()
			return report, fmt.Errorf("unexpected imported verdict %q", verdict)
		}
		report.Plans[plan] = p
	}
	if err := rows.Close(); err != nil {
		return report, err
	}
	for _, p := range report.Plans {
		report.Total += p.Total
		report.Rated += p.Total - p.Null
	}
	return report, rows.Err()
}

// TransitionNightRun enforces the delivery state machine. A terminal result is
// recorded only on the run row; it never assembles a slot or changes a verdict.
func (d *DB) TransitionNightRun(runID, target, remoteTaskID, runError string) error {
	target = strings.ToLower(strings.TrimSpace(target))
	allowed := map[string]map[string]bool{
		"planned":    {"compiled": true, "failed": true},
		"compiled":   {"submitting": true, "failed": true},
		"submitting": {"submitted": true, "unknown": true},
		"submitted":  {"running": true, "failed": true},
		"running":    {"succeeded": true, "failed": true},
		"unknown":    {"submitted": true, "running": true, "succeeded": true, "failed": true},
	}
	if target == "" || len(allowed) == 0 {
		return fmt.Errorf("invalid night-run target %q", target)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRow(`SELECT status FROM zmf_night_run WHERE run_id=?`, runID).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if !allowed[current][target] {
		return fmt.Errorf("night-run cannot transition %s -> %s", current, target)
	}
	if _, err := tx.Exec(`UPDATE zmf_night_run SET status=?, remote_task_id=CASE WHEN ?<>'' THEN ? ELSE remote_task_id END, error=?, updated_at=? WHERE run_id=?`,
		target, remoteTaskID, remoteTaskID, runError, Now(), runID); err != nil {
		return err
	}
	return tx.Commit()
}
