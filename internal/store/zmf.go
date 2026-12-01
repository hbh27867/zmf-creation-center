package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

type ZMFSpec struct {
	TaskID            string          `json:"taskId"`
	RunID             string          `json:"runId"`
	ThemeID           string          `json:"themeId"`
	RecipeID          string          `json:"recipeId"`
	CatalogMode       string          `json:"catalogMode"`
	ModelProfileHash  string          `json:"modelProfileHash"`
	SourceDataHash    string          `json:"sourceDataHash"`
	CompilerVersion   string          `json:"compilerVersion"`
	SemanticSignature string          `json:"semanticSignature"`
	Prompt            string          `json:"prompt"`
	NegativePrompt    string          `json:"negativePrompt"`
	Data              json.RawMessage `json:"data"`
	AutoPass          bool            `json:"autoPass"`
	Verdict           string          `json:"verdict"`
	RejectReason      string          `json:"rejectReason"`
	CreatedAt         string          `json:"createdAt"`
	UpdatedAt         string          `json:"updatedAt"`
}

type ZMFEvidence struct {
	TaskID                 string `json:"taskId"`
	ImageID                string `json:"imageId"`
	Pass                   string `json:"pass"`
	SHA256                 string `json:"sha256"`
	Width                  int    `json:"width"`
	Height                 int    `json:"height"`
	PromptID               string `json:"promptId"`
	Backend                string `json:"backend"`
	Path                   string `json:"path,omitempty"`
	Thumb                  string `json:"thumb,omitempty"`
	WorkflowTemplateSHA256 string `json:"workflowTemplateSha256,omitempty"`
}

func NormalizeZMFVerdict(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "clear":
		return "", nil
	case "selected", "backup", "rejected":
		return strings.ToLower(strings.TrimSpace(v)), nil
	case "alternate":
		return "backup", nil
	default:
		return "", fmt.Errorf("未知人工裁决 %q", v)
	}
}

func (d *DB) InsertZMFTask(r *Run, images []Image, spec ZMFSpec) error {
	if strings.TrimSpace(spec.TaskID) == "" {
		return fmt.Errorf("ZMF taskId 不能为空")
	}
	return d.insertRun(r, images, []ZMFSpec{spec})
}

func (d *DB) InsertZMFTasks(r *Run, images []Image, specs []ZMFSpec) error {
	if len(specs) == 0 {
		return fmt.Errorf("ZMF 任务不能为空")
	}
	if len(images) != len(specs) {
		return fmt.Errorf("ZMF 图片与任务数量不一致")
	}
	for _, spec := range specs {
		if strings.TrimSpace(spec.TaskID) == "" {
			return fmt.Errorf("ZMF taskId 不能为空")
		}
	}
	return d.insertRun(r, images, specs)
}

func (d *DB) ZMFSpecBySignature(signature string) (ZMFSpec, error) {
	s, err := scanZMFSpec(d.sql.QueryRow(`SELECT `+zmfSpecCols+` FROM zmf_spec WHERE semantic_signature = ? ORDER BY created_at LIMIT 1`, signature))
	if err == sql.ErrNoRows {
		return s, ErrNotFound
	}
	return s, err
}

func (d *DB) PutZMFSpec(spec ZMFSpec) error {
	if strings.TrimSpace(spec.TaskID) == "" || strings.TrimSpace(spec.RunID) == "" {
		return fmt.Errorf("ZMF taskId/runId 不能为空")
	}
	if len(spec.Data) == 0 {
		spec.Data = json.RawMessage(`{}`)
	}
	spec.CatalogMode = strings.TrimSpace(spec.CatalogMode)
	if spec.CatalogMode == "" {
		return fmt.Errorf("catalog_mode 不能为空")
	}
	verdict, err := NormalizeZMFVerdict(spec.Verdict)
	if err != nil {
		return err
	}
	spec.Verdict = verdict
	now := Now()
	if spec.CreatedAt == "" {
		spec.CreatedAt = now
	}
	spec.UpdatedAt = now
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO zmf_spec
(task_id, run_id, theme_id, recipe_id, model_profile_hash, source_data_hash, compiler_version,
 semantic_signature, prompt, negative_prompt, data, auto_pass, verdict, reject_reason, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(task_id) DO UPDATE SET run_id=excluded.run_id, theme_id=excluded.theme_id,
 recipe_id=excluded.recipe_id, model_profile_hash=excluded.model_profile_hash,
 source_data_hash=excluded.source_data_hash, compiler_version=excluded.compiler_version,
 semantic_signature=excluded.semantic_signature, prompt=excluded.prompt,
 negative_prompt=excluded.negative_prompt, data=excluded.data, auto_pass=excluded.auto_pass,
 updated_at=excluded.updated_at`,
		spec.TaskID, spec.RunID, spec.ThemeID, spec.RecipeID, spec.ModelProfileHash,
		spec.SourceDataHash, spec.CompilerVersion, spec.SemanticSignature, spec.Prompt,
		spec.NegativePrompt, string(spec.Data), boolInt(spec.AutoPass), spec.Verdict,
		spec.RejectReason, spec.CreatedAt, spec.UpdatedAt); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO zmf_spec_catalog(task_id, mode) VALUES(?,?)
ON CONFLICT(task_id) DO UPDATE SET mode=excluded.mode`, spec.TaskID, spec.CatalogMode); err != nil {
		return err
	}
	return tx.Commit()
}

func scanZMFSpec(row interface{ Scan(...any) error }) (ZMFSpec, error) {
	var s ZMFSpec
	var data string
	var auto int
	err := row.Scan(&s.TaskID, &s.RunID, &s.ThemeID, &s.RecipeID, &s.CatalogMode, &s.ModelProfileHash,
		&s.SourceDataHash, &s.CompilerVersion, &s.SemanticSignature, &s.Prompt,
		&s.NegativePrompt, &data, &auto, &s.Verdict, &s.RejectReason, &s.CreatedAt, &s.UpdatedAt)
	s.Data = json.RawMessage(data)
	s.AutoPass = auto == 1
	return s, err
}

const zmfSpecCols = `task_id, run_id, theme_id, recipe_id,
COALESCE((SELECT c.mode FROM zmf_spec_catalog c WHERE c.task_id = zmf_spec.task_id),
         json_extract(zmf_spec.data, '$.spec.catalog_mode'), 'unknown'),
model_profile_hash, source_data_hash,
compiler_version, semantic_signature, prompt, negative_prompt, data, auto_pass, verdict,
reject_reason, created_at, updated_at`

func (d *DB) GetZMFSpec(taskID string) (ZMFSpec, error) {
	s, err := scanZMFSpec(d.sql.QueryRow(`SELECT `+zmfSpecCols+` FROM zmf_spec WHERE task_id = ?`, taskID))
	if err == sql.ErrNoRows {
		return s, ErrNotFound
	}
	return s, err
}

func (d *DB) ZMFSpecs(runID string) ([]ZMFSpec, error) {
	rows, err := d.sql.Query(`SELECT `+zmfSpecCols+` FROM zmf_spec WHERE run_id = ? ORDER BY created_at`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ZMFSpec{}
	for rows.Next() {
		s, err := scanZMFSpec(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) PutZMFEvidence(e ZMFEvidence) error {
	if strings.TrimSpace(e.TaskID) == "" || strings.TrimSpace(e.ImageID) == "" {
		return fmt.Errorf("ZMF evidence taskId/imageId 不能为空")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO zmf_evidence
(task_id, image_id, pass, sha256, width, height, prompt_id, backend, path, thumb)
VALUES (?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(task_id, pass) DO UPDATE SET image_id=excluded.image_id, sha256=excluded.sha256,
 width=excluded.width, height=excluded.height, prompt_id=excluded.prompt_id,
 backend=excluded.backend, path=excluded.path, thumb=excluded.thumb`,
		e.TaskID, e.ImageID, e.Pass, e.SHA256, e.Width, e.Height, e.PromptID, e.Backend, e.Path, e.Thumb); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO zmf_evidence_template(task_id, pass, template_sha256) VALUES(?,?,?)
ON CONFLICT(task_id, pass) DO UPDATE SET template_sha256=excluded.template_sha256`,
		e.TaskID, e.Pass, e.WorkflowTemplateSHA256); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) ZMFEvidence(taskID string) ([]ZMFEvidence, error) {
	rows, err := d.sql.Query(`SELECT task_id, image_id, pass, sha256, width, height, prompt_id, backend, path, thumb,
COALESCE((SELECT t.template_sha256 FROM zmf_evidence_template t
          WHERE t.task_id = zmf_evidence.task_id AND t.pass = zmf_evidence.pass), '')
FROM zmf_evidence WHERE task_id = ? ORDER BY pass`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ZMFEvidence{}
	for rows.Next() {
		var e ZMFEvidence
		if err := rows.Scan(&e.TaskID, &e.ImageID, &e.Pass, &e.SHA256, &e.Width, &e.Height, &e.PromptID, &e.Backend, &e.Path, &e.Thumb, &e.WorkflowTemplateSHA256); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) ZMFEvidenceForPass(taskID, pass string) (ZMFEvidence, error) {
	var e ZMFEvidence
	err := d.sql.QueryRow(`SELECT task_id, image_id, pass, sha256, width, height, prompt_id, backend, path, thumb,
COALESCE((SELECT t.template_sha256 FROM zmf_evidence_template t
          WHERE t.task_id = zmf_evidence.task_id AND t.pass = zmf_evidence.pass), '')
FROM zmf_evidence WHERE task_id = ? AND pass = ?`, taskID, pass).
		Scan(&e.TaskID, &e.ImageID, &e.Pass, &e.SHA256, &e.Width, &e.Height, &e.PromptID, &e.Backend, &e.Path, &e.Thumb, &e.WorkflowTemplateSHA256)
	if err == sql.ErrNoRows {
		return e, ErrNotFound
	}
	return e, err
}

func (d *DB) SetZMFVerdict(taskID, verdict, reason string) (ZMFSpec, error) {
	verdict, err := NormalizeZMFVerdict(verdict)
	if err != nil {
		return ZMFSpec{}, err
	}
	reason = strings.TrimSpace(reason)
	if verdict == "rejected" && reason == "" {
		return ZMFSpec{}, fmt.Errorf("淘汰必须填写原因")
	}
	if reason != "" && !isValidRejectReason(reason) {
		return ZMFSpec{}, fmt.Errorf("淘汰原因 %q 不在允许的枚举内", reason)
	}
	if verdict != "rejected" {
		reason = ""
	}
	now := Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return ZMFSpec{}, err
	}
	defer tx.Rollback()
	spec, err := scanZMFSpec(tx.QueryRow(`SELECT `+zmfSpecCols+` FROM zmf_spec WHERE task_id = ?`, taskID))
	if err == sql.ErrNoRows {
		return spec, ErrNotFound
	}
	if err != nil {
		return spec, err
	}
	if _, err := tx.Exec(`UPDATE zmf_spec SET verdict=?, reject_reason=?, updated_at=? WHERE task_id=?`,
		verdict, strings.TrimSpace(reason), now, taskID); err != nil {
		return spec, err
	}
	meta := map[string]any{"zmfVerdict": verdict, "zmfRejectReason": strings.TrimSpace(reason), "zmfUpdatedAt": now}
	var runMeta string
	if err := tx.QueryRow(`SELECT meta FROM runs WHERE id=?`, spec.RunID).Scan(&runMeta); err != nil {
		return spec, err
	}
	mergedRunMeta := map[string]any{}
	if json.Unmarshal([]byte(runMeta), &mergedRunMeta) != nil {
		mergedRunMeta = map[string]any{}
	}
	for key, value := range meta {
		mergedRunMeta[key] = value
	}
	encoded, _ := json.Marshal(mergedRunMeta)
	if _, err := tx.Exec(`UPDATE runs SET meta=?, updated_at=? WHERE id=?`, string(encoded), now, spec.RunID); err != nil {
		return spec, err
	}
	rows, err := tx.Query(`SELECT id, meta FROM images WHERE run_id=? ORDER BY idx`, spec.RunID)
	if err != nil {
		return spec, err
	}
	type imageMeta struct{ id, data string }
	var images []imageMeta
	for rows.Next() {
		var im imageMeta
		if err := rows.Scan(&im.id, &im.data); err != nil {
			rows.Close()
			return spec, err
		}
		images = append(images, im)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return spec, err
	}
	for _, im := range images {
		merged := map[string]any{}
		if json.Unmarshal([]byte(im.data), &merged) == nil {
			for k, v := range meta {
				merged[k] = v
			}
		}
		encoded, _ := json.Marshal(merged)
		if _, err := tx.Exec(`UPDATE images SET meta=?, updated_at=? WHERE id=?`, string(encoded), now, im.id); err != nil {
			return spec, err
		}
	}
	if err := tx.Commit(); err != nil {
		return spec, err
	}
	spec.Verdict, spec.RejectReason, spec.UpdatedAt = verdict, strings.TrimSpace(reason), now
	return spec, nil
}

func ZMFRejectReasons() []string {
	return []string{"重复", "无效风景", "背景抢主体", "主体太小", "主体错误", "动作错误", "构图普通", "色彩失败", "国风不足", "风格漂移", "人物异常", "材质廉价", "缺视觉钩子", "留白不合格", "分辨率或画质不足"}
}

// isValidRejectReason checks membership against ZMFRejectReasons; the allowed
// set itself is owned by that function and is not extended here.
func isValidRejectReason(reason string) bool {
	for _, allowed := range ZMFRejectReasons() {
		if allowed == reason {
			return true
		}
	}
	return false
}

// ZMFVerdictsByCatalogModeAndTemplate returns verdict counts keyed by
// catalog_mode + workflow_template_sha256. A task with no evidence row falls
// back to pre_template_hash; denominators are never merged across segments.
func (d *DB) ZMFVerdictsByCatalogModeAndTemplate() (map[string]map[string]int, error) {
	rows, err := d.sql.Query(`SELECT
  COALESCE((SELECT c.mode FROM zmf_spec_catalog c WHERE c.task_id = s.task_id),
           json_extract(s.data, '$.spec.catalog_mode'), 'unknown'),
  COALESCE((SELECT t.template_sha256 FROM zmf_evidence_template t
            WHERE t.task_id = s.task_id AND t.template_sha256 <> '' ORDER BY t.pass LIMIT 1), 'pre_template_hash'),
  s.verdict, COUNT(*)
FROM zmf_spec s GROUP BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var mode, template, verdict string
		var count int
		if err := rows.Scan(&mode, &template, &verdict, &count); err != nil {
			return nil, err
		}
		key := mode + "|" + template
		if out[key] == nil {
			out[key] = map[string]int{"selected": 0, "backup": 0, "rejected": 0, "null": 0, "total": 0}
		}
		if verdict == "" {
			verdict = "null"
		}
		out[key][verdict] += count
		out[key]["total"] += count
	}
	return out, rows.Err()
}

// ZMFRejectReasonsByCatalogModeAndTemplate returns rejection-reason counts per
// catalog_mode + workflow_template_sha256 segment.
func (d *DB) ZMFRejectReasonsByCatalogModeAndTemplate() (map[string]map[string]int, error) {
	rows, err := d.sql.Query(`SELECT
  COALESCE((SELECT c.mode FROM zmf_spec_catalog c WHERE c.task_id = s.task_id),
           json_extract(s.data, '$.spec.catalog_mode'), 'unknown'),
  COALESCE((SELECT t.template_sha256 FROM zmf_evidence_template t
            WHERE t.task_id = s.task_id AND t.template_sha256 <> '' ORDER BY t.pass LIMIT 1), 'pre_template_hash'),
  s.reject_reason, COUNT(*)
FROM zmf_spec s
WHERE s.verdict='rejected' AND s.reject_reason <> '' GROUP BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var mode, template, reason string
		var count int
		if err := rows.Scan(&mode, &template, &reason, &count); err != nil {
			return nil, err
		}
		key := mode + "|" + template
		if out[key] == nil {
			out[key] = map[string]int{}
		}
		out[key][reason] = count
	}
	return out, rows.Err()
}
