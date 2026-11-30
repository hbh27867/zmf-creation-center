package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// ErrConflict is the package-wide sentinel for optimistic-concurrency and
// "state on disk no longer matches the ledger" failures. HTTP maps it to 409.
var ErrConflict = errors.New("zmf: conflict")

var (
	ErrImageMappingMissing     = errors.New("zmf: image mapping missing")
	ErrImageFileChanged        = fmt.Errorf("%w: image file changed since evidence was recorded", ErrConflict)
	ErrImageNotDone            = fmt.Errorf("%w: image is not done", ErrConflict)
	ErrSpecMismatch            = fmt.Errorf("%w: evidence row belongs to another spec", ErrImageMappingMissing)
	ErrRejectReasonRequired    = errors.New("zmf: reject reason required")
	ErrRejectReasonNotAllowed  = errors.New("zmf: reject reason not allowed")
	ErrInvalidRejectReason     = errors.New("zmf: invalid reject reason")
	ErrAutomaticReviewSelected = errors.New("zmf: automatic review can never select or set a verdict")
	ErrUnknownAutomaticCheck   = errors.New("zmf: unknown automatic check")
)

const (
	// ZMFReviewerTypeHuman is written only by SetZMFVerdictHuman.
	ZMFReviewerTypeHuman = "human"
	// ZMFReviewerTypeAutomatic is the only reviewer type an automatic check may carry.
	ZMFReviewerTypeAutomatic = "automatic"

	ZMFCheckPromptPrecheck     = "prompt_precheck"
	ZMFCheckVisualConstraint   = "visual_constraint_check"
	ZMFSubjectThinCode         = spec.WarningSubjectThin
	ZMFAttributionUnknownLabel = "unknown"
)

var zmfAutomaticChecks = []string{ZMFCheckPromptPrecheck, ZMFCheckVisualConstraint}

// ZMFIntegrityStatus maps integrity errors to the HTTP contract: 409 for
// "the file/state changed under you", 422 for "this request cannot be
// verified or is malformed", 0 for errors that are not integrity errors.
func ZMFIntegrityStatus(err error) (int, string) {
	switch {
	case err == nil:
		return 0, ""
	case errors.Is(err, ErrImageFileChanged):
		return 409, "image_file_changed"
	case errors.Is(err, ErrImageNotDone):
		return 409, "image_not_done"
	case errors.Is(err, ErrSpecMismatch):
		return 422, "image_mapping_missing"
	case errors.Is(err, ErrImageMappingMissing):
		return 422, "image_mapping_missing"
	case errors.Is(err, ErrRejectReasonRequired):
		return 422, "reject_reason_required"
	case errors.Is(err, ErrRejectReasonNotAllowed):
		return 422, "reject_reason_not_allowed"
	case errors.Is(err, ErrInvalidRejectReason):
		return 422, "invalid_reject_reason"
	case errors.Is(err, ErrAutomaticReviewSelected), errors.Is(err, ErrUnknownAutomaticCheck):
		return 422, "automatic_review_invalid"
	default:
		return 0, ""
	}
}

var nightLedgerFilename = regexp.MustCompile(`^[A-Za-z0-9_-]+\.png$`)
var nightLedgerSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NightLedgerFile is one immutable output in the legacy night-run ledger.
type NightLedgerFile struct {
	Stage    string `json:"stage"`
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
}

// NightLedgerHumanReview preserves the legacy three-state selection contract.
type NightLedgerHumanReview struct {
	Selection *string `json:"selection"`
	Selected  bool    `json:"selected"`
}

// NightLedgerRow is the validated subset of a legacy ledger row. Additional
// source fields remain accepted so historical ledgers can be checked without
// rewriting them.
type NightLedgerRow struct {
	ID           string                 `json:"id"`
	Status       string                 `json:"status"`
	OutputStages []string               `json:"output_stages"`
	Files        []NightLedgerFile      `json:"files"`
	HumanReview  NightLedgerHumanReview `json:"human_review"`
}

type NightLedgerError struct {
	Line   int
	Reason string
}

func (e *NightLedgerError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("台账第 %d 行：%s", e.Line, e.Reason)
	}
	return "台账：" + e.Reason
}

// ParseNightLedgerJSON validates a complete ledger before any row is loaded.
// Validation is deliberately all-or-nothing: callers must not import a prefix
// of a ledger when a later row is invalid.
func ParseNightLedgerJSON(raw []byte) ([]NightLedgerRow, error) {
	raw = []byte(strings.TrimPrefix(string(raw), "\ufeff"))
	var rows []json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		line := jsonErrorLine(raw, err)
		return nil, &NightLedgerError{Line: line, Reason: "JSON 格式错误：" + err.Error()}
	}
	if len(rows) == 0 {
		return nil, &NightLedgerError{Reason: "台账不能为空"}
	}
	out := make([]NightLedgerRow, 0, len(rows))
	seenIDs := map[string]int{}
	seenFiles := map[string]int{}
	for index, encoded := range rows {
		line := index + 1
		var row NightLedgerRow
		if err := json.Unmarshal(encoded, &row); err != nil {
			return nil, &NightLedgerError{Line: line, Reason: "行格式错误：" + err.Error()}
		}
		row.ID = strings.TrimSpace(row.ID)
		row.Status = strings.TrimSpace(row.Status)
		if row.ID == "" {
			return nil, &NightLedgerError{Line: line, Reason: "id 不能为空"}
		}
		if previous, exists := seenIDs[row.ID]; exists {
			return nil, &NightLedgerError{Line: line, Reason: fmt.Sprintf("id 与第 %d 行重复", previous)}
		}
		seenIDs[row.ID] = line
		switch row.Status {
		case "submitting", "accepted", "done":
		default:
			return nil, &NightLedgerError{Line: line, Reason: "status 仅允许 submitting/accepted/done"}
		}
		if !validOutputStages(row.OutputStages) {
			return nil, &NightLedgerError{Line: line, Reason: "output_stages 仅允许 [M1]、[M2]、[M1,M2]"}
		}
		if row.Status == "done" && len(row.Files) != len(row.OutputStages) {
			return nil, &NightLedgerError{Line: line, Reason: "done 行文件数必须等于 output_stages 数"}
		}
		allowedStages := map[string]bool{}
		for _, stage := range row.OutputStages {
			allowedStages[stage] = true
		}
		seenRowStages := map[string]bool{}
		for _, file := range row.Files {
			if !allowedStages[file.Stage] {
				return nil, &NightLedgerError{Line: line, Reason: fmt.Sprintf("文件 stage %q 不在 output_stages 中", file.Stage)}
			}
			if seenRowStages[file.Stage] {
				return nil, &NightLedgerError{Line: line, Reason: fmt.Sprintf("同一行 stage %q 重复", file.Stage)}
			}
			seenRowStages[file.Stage] = true
			if !nightLedgerFilename.MatchString(file.Filename) {
				return nil, &NightLedgerError{Line: line, Reason: fmt.Sprintf("文件名 %q 不合法", file.Filename)}
			}
			if previous, exists := seenFiles[file.Filename]; exists {
				return nil, &NightLedgerError{Line: line, Reason: fmt.Sprintf("文件名与第 %d 行全局重复", previous)}
			}
			seenFiles[file.Filename] = line
			if !nightLedgerSHA256.MatchString(file.SHA256) {
				return nil, &NightLedgerError{Line: line, Reason: fmt.Sprintf("文件 %q 的 sha256 必须是 64 位小写十六进制", file.Filename)}
			}
		}
		selection := ""
		if row.HumanReview.Selection != nil {
			selection = strings.TrimSpace(*row.HumanReview.Selection)
		}
		if selection != "" && selection != "selected" && selection != "backup" && selection != "rejected" {
			return nil, &NightLedgerError{Line: line, Reason: "human_review.selection 仅允许 null/selected/backup/rejected"}
		}
		if row.HumanReview.Selected != (selection == "selected") {
			return nil, &NightLedgerError{Line: line, Reason: `human_review.selected 必须等于 selection=="selected"`}
		}
		out = append(out, row)
	}
	return out, nil
}

func validOutputStages(stages []string) bool {
	if len(stages) == 1 && (stages[0] == "M1" || stages[0] == "M2") {
		return true
	}
	return len(stages) == 2 && stages[0] == "M1" && stages[1] == "M2"
}

func jsonErrorLine(raw []byte, err error) int {
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) || syntax.Offset <= 0 {
		return 1
	}
	offset := int(syntax.Offset)
	if offset > len(raw) {
		offset = len(raw)
	}
	return strings.Count(string(raw[:offset]), "\n") + 1
}

// ReadNightLedger loads and validates a ledger from disk. A validation failure
// returns no rows, so a caller cannot accidentally persist a partial ledger.
func ReadNightLedger(path string) ([]NightLedgerRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseNightLedgerJSON(raw)
}

// ZMFImageIntegrity is the resolved image/evidence/spec tuple used by review
// and by the verified image endpoint.
type ZMFImageIntegrity struct {
	ImageID     string
	TaskID      string
	Pass        string
	SHA256      string
	Path        string
	Thumb       string
	Width       int
	Height      int
	Status      string
	Scope       string
	Orientation string
	BatchID     string
}

// imageSHA256Carrier carries the images.sha256 column through the resolver; it
// is compared against the evidence hash and then dropped from the result.
type imageSHA256Carrier struct {
	ZMFImageIntegrity
	ImageSHA256 string
}

// VerifyZMFImage enforces the four-way mapping: requested/evidence SHA-256,
// evidence row, image row, Spec row and the bytes on disk. Night-run rows use
// their dedicated Spec/image tables but obey the same invariant. A file whose
// bytes no longer match the recorded hash returns ErrImageFileChanged (409).
func (d *DB) VerifyZMFImage(ctx context.Context, imageID, pass, expectedSHA string) (ZMFImageIntegrity, error) {
	imageID = strings.TrimSpace(imageID)
	pass = strings.TrimSpace(pass)
	expectedSHA = strings.ToLower(strings.TrimSpace(expectedSHA))
	if imageID == "" {
		return ZMFImageIntegrity{}, ErrImageMappingMissing
	}
	if expectedSHA != "" && !nightLedgerSHA256.MatchString(expectedSHA) {
		return ZMFImageIntegrity{}, ErrImageMappingMissing
	}
	item, err := d.zmfImageIntegrity(ctx, imageID, pass)
	if err != nil {
		return ZMFImageIntegrity{}, err
	}
	if item.Status != "done" {
		return item.ZMFImageIntegrity, ErrImageNotDone
	}
	evidenceSHA := strings.ToLower(strings.TrimSpace(item.SHA256))
	imageSHA := strings.ToLower(strings.TrimSpace(item.ImageSHA256))
	// An empty evidence or image hash is not evidence: the four-way check needs
	// both rows to agree before the bytes on disk are trusted.
	if evidenceSHA == "" || imageSHA == "" || evidenceSHA != imageSHA {
		return item.ZMFImageIntegrity, ErrImageMappingMissing
	}
	if strings.TrimSpace(item.Path) == "" {
		return item.ZMFImageIntegrity, ErrImageMappingMissing
	}
	// Disk bytes are checked before the caller's hash so a tampered file is
	// always reported as file_changed, never masked as a mapping miss.
	changed, err := regularFileHashMatches(item.Path, evidenceSHA)
	if err != nil {
		return item.ZMFImageIntegrity, ErrImageMappingMissing
	}
	if changed {
		return item.ZMFImageIntegrity, ErrImageFileChanged
	}
	if expectedSHA != "" && expectedSHA != evidenceSHA {
		return item.ZMFImageIntegrity, ErrImageMappingMissing
	}
	item.SHA256 = evidenceSHA
	return item.ZMFImageIntegrity, nil
}

func (d *DB) zmfImageIntegrity(ctx context.Context, imageID, pass string) (imageSHA256Carrier, error) {
	query := `SELECT e.task_id,e.pass,COALESCE(e.sha256,''),COALESCE(e.path,''),COALESCE(e.thumb,''),e.width,e.height,
 i.status,COALESCE(i.sha256,''),COALESCE(s.scope,'production'),COALESCE(s.orientation,'landscape'),COALESCE(s.batch_id,'')
 FROM zmf_evidence e JOIN images i ON i.id=e.image_id JOIN zmf_spec s ON s.task_id=e.task_id
 WHERE e.image_id=?`
	args := []any{imageID}
	if pass != "" {
		query += ` AND e.pass=?`
		args = append(args, pass)
	}
	query += ` ORDER BY CASE WHEN e.path=i.path THEN 0 ELSE 1 END, CASE WHEN e.pass='krea2_refine' THEN 0 ELSE 1 END, e.pass LIMIT 1`
	var carrier imageSHA256Carrier
	err := d.sql.QueryRowContext(ctx, query, args...).Scan(
		&carrier.TaskID, &carrier.Pass, &carrier.SHA256, &carrier.Path, &carrier.Thumb, &carrier.Width, &carrier.Height,
		&carrier.Status, &carrier.ImageSHA256, &carrier.Scope, &carrier.Orientation, &carrier.BatchID,
	)
	if err == nil {
		return carrier, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return carrier, err
	}
	hasNight, err := d.hasTable(ctx, "zmf_v2_night_evidence")
	if err != nil {
		return carrier, err
	}
	if !hasNight {
		return carrier, ErrImageMappingMissing
	}
	nightQuery := `SELECT e.task_id,e.pass_name,COALESCE(e.sha256,''),COALESCE(e.path,''),COALESCE(e.thumb,''),e.width,e.height,
 i.status,COALESCE(i.sha256,''),COALESCE(json_extract(it.generate_request_json,'$.scope'),'production'),
 COALESCE(json_extract(it.generate_request_json,'$.orientation'),'landscape'),COALESCE(json_extract(it.generate_request_json,'$.batch_id'),'')
 FROM zmf_v2_night_evidence e
 JOIN images i ON i.id=e.image_id
 JOIN zmf_v2_night_spec s ON s.task_id=e.task_id
 JOIN zmf_v2_night_item it ON it.item_id=e.item_id
 WHERE e.image_id=?`
	args = []any{imageID}
	if pass != "" {
		nightQuery += ` AND e.pass_name=?`
		args = append(args, pass)
	}
	nightQuery += ` ORDER BY CASE WHEN e.pass_name='krea2_refine' THEN 0 ELSE 1 END, e.pass_name LIMIT 1`
	err = d.sql.QueryRowContext(ctx, nightQuery, args...).Scan(
		&carrier.TaskID, &carrier.Pass, &carrier.SHA256, &carrier.Path, &carrier.Thumb, &carrier.Width, &carrier.Height,
		&carrier.Status, &carrier.ImageSHA256, &carrier.Scope, &carrier.Orientation, &carrier.BatchID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return carrier, ErrImageMappingMissing
	}
	if err != nil {
		return carrier, err
	}
	return carrier, nil
}

func (d *DB) hasTable(ctx context.Context, name string) (bool, error) {
	var count int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&count)
	return count > 0, err
}

// ZMFFileSHA256 hashes a regular file on disk.
func ZMFFileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// regularFileHashMatches reports whether the bytes differ from the recorded hash.
func regularFileHashMatches(path, expected string) (bool, error) {
	actual, err := ZMFFileSHA256(path)
	if err != nil {
		return false, err
	}
	return actual != strings.ToLower(expected), nil
}

// ZMFVerdictReady reports whether every image in the Spec's run is done.
func (d *DB) ZMFVerdictReady(taskID string) (bool, error) {
	stored, err := d.GetZMFSpec(taskID)
	if err != nil {
		return false, err
	}
	var total, done int
	err = d.sql.QueryRow(`SELECT COUNT(*),COALESCE(SUM(CASE WHEN status='done' THEN 1 ELSE 0 END),0) FROM images WHERE run_id=?`, stored.RunID).Scan(&total, &done)
	return total > 0 && total == done, err
}

// ZMFHumanRejectReasons is the sixteen-category human rejection list: the
// fifteen compiler reasons plus 平台安全风险. It matches ZMF_REASON_MAP.json.
func ZMFHumanRejectReasons() []string {
	return spec.HumanRejectionReasons()
}

func validHumanRejectReason(reason string) bool {
	for _, candidate := range ZMFHumanRejectReasons() {
		if candidate == reason {
			return true
		}
	}
	return false
}

// ValidateZMFHumanVerdict applies the reason contract: only rejected needs a
// reason, any other verdict carrying a reason is rejected, and the reason must
// be one of the sixteen categories.
func ValidateZMFHumanVerdict(verdict, reason string) (string, string, error) {
	normalized, err := NormalizeZMFVerdict(verdict)
	if err != nil {
		return "", "", err
	}
	reason = strings.TrimSpace(reason)
	if normalized != "rejected" && reason != "" {
		return "", "", ErrRejectReasonNotAllowed
	}
	if normalized == "rejected" {
		if reason == "" {
			return "", "", ErrRejectReasonRequired
		}
		if !validHumanRejectReason(reason) {
			return "", "", ErrInvalidRejectReason
		}
	}
	return normalized, reason, nil
}

// ZMFHumanVerdictRequest is the gated verdict write. It deliberately has no
// reviewer-type field of its own: the server always records "human" here and
// nothing else, and an automatic path must never call this function.
type ZMFHumanVerdictRequest struct {
	TaskID       string `json:"taskId"`
	ImageID      string `json:"imageId"`
	ImageSHA256  string `json:"imageSha256"`
	Pass         string `json:"pass,omitempty"`
	Verdict      string `json:"verdict"`
	RejectReason string `json:"rejectReason"`
}

type ZMFHumanVerdictResult struct {
	ZMFSpec
	ReviewerType string `json:"reviewer_type"`
	ImageID      string `json:"imageId"`
	ImageSHA256  string `json:"imageSha256"`
	Pass         string `json:"pass"`
}

// SetZMFVerdictHuman is the only writer of reviewer_type=human. It enforces
// the done-only gate, the sixteen-reason contract and the four-way mapping
// (requested SHA-256, evidence row, Spec row, bytes on disk) before a single
// row changes, and then writes Spec verdict plus run/image metadata in one
// transaction.
func (d *DB) SetZMFVerdictHuman(ctx context.Context, request ZMFHumanVerdictRequest) (ZMFHumanVerdictResult, error) {
	verdict, reason, err := ValidateZMFHumanVerdict(request.Verdict, request.RejectReason)
	if err != nil {
		return ZMFHumanVerdictResult{}, err
	}
	taskID := strings.TrimSpace(request.TaskID)
	if _, err := d.GetZMFSpec(taskID); err != nil {
		return ZMFHumanVerdictResult{}, err
	}
	item, err := d.VerifyZMFImage(ctx, request.ImageID, request.Pass, request.ImageSHA256)
	if err != nil {
		return ZMFHumanVerdictResult{}, err
	}
	if item.TaskID != taskID {
		return ZMFHumanVerdictResult{}, ErrSpecMismatch
	}
	ready, err := d.ZMFVerdictReady(taskID)
	if err != nil {
		return ZMFHumanVerdictResult{}, err
	}
	if !ready {
		return ZMFHumanVerdictResult{}, ErrImageNotDone
	}
	stored, err := d.writeZMFVerdict(taskID, verdict, reason, ZMFReviewerTypeHuman)
	if err != nil {
		return ZMFHumanVerdictResult{}, err
	}
	return ZMFHumanVerdictResult{
		ZMFSpec: stored, ReviewerType: ZMFReviewerTypeHuman,
		ImageID: item.ImageID, ImageSHA256: item.SHA256, Pass: item.Pass,
	}, nil
}

// writeZMFVerdict mirrors SetZMFVerdict but records the reviewer type in the
// same transaction instead of a follow-up statement.
func (d *DB) writeZMFVerdict(taskID, verdict, reason, reviewerType string) (ZMFSpec, error) {
	if reviewerType != ZMFReviewerTypeHuman && reviewerType != ZMFReviewerTypeAutomatic {
		return ZMFSpec{}, fmt.Errorf("unknown reviewer type %q", reviewerType)
	}
	now := Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return ZMFSpec{}, err
	}
	defer tx.Rollback()
	stored, err := scanZMFSpec(tx.QueryRow(`SELECT `+zmfSpecCols+` FROM zmf_spec WHERE task_id = ?`, taskID))
	if errors.Is(err, sql.ErrNoRows) {
		return ZMFSpec{}, ErrNotFound
	}
	if err != nil {
		return ZMFSpec{}, err
	}
	if _, err := tx.Exec(`UPDATE zmf_spec SET verdict=?, reject_reason=?, updated_at=? WHERE task_id=?`, verdict, reason, now, taskID); err != nil {
		return ZMFSpec{}, err
	}
	meta := map[string]any{"zmfVerdict": verdict, "zmfRejectReason": reason, "zmfUpdatedAt": now, "zmfReviewerType": reviewerType}
	var runMeta string
	if err := tx.QueryRow(`SELECT meta FROM runs WHERE id=?`, stored.RunID).Scan(&runMeta); err != nil {
		return ZMFSpec{}, err
	}
	if err := mergeMetaTx(tx, `UPDATE runs SET meta=?, updated_at=? WHERE id=?`, runMeta, meta, now, stored.RunID); err != nil {
		return ZMFSpec{}, err
	}
	rows, err := tx.Query(`SELECT id, meta FROM images WHERE run_id=? ORDER BY idx`, stored.RunID)
	if err != nil {
		return ZMFSpec{}, err
	}
	type imageMeta struct{ id, data string }
	var images []imageMeta
	for rows.Next() {
		var im imageMeta
		if err := rows.Scan(&im.id, &im.data); err != nil {
			rows.Close()
			return ZMFSpec{}, err
		}
		images = append(images, im)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return ZMFSpec{}, err
	}
	for _, im := range images {
		if err := mergeMetaTx(tx, `UPDATE images SET meta=?, updated_at=? WHERE id=?`, im.data, meta, now, im.id); err != nil {
			return ZMFSpec{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ZMFSpec{}, err
	}
	stored.Verdict, stored.RejectReason, stored.UpdatedAt = verdict, reason, now
	return stored, nil
}

func mergeMetaTx(tx *sql.Tx, statement, raw string, values map[string]any, args ...any) error {
	merged := map[string]any{}
	if json.Unmarshal([]byte(raw), &merged) != nil {
		merged = map[string]any{}
	}
	for key, value := range values {
		merged[key] = value
	}
	encoded, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	_, err = tx.Exec(statement, append([]any{string(encoded)}, args...)...)
	return err
}

// ZMFAutomaticReview is the only response shape an automatic check may
// produce. ReviewerType and Selected are fixed: automatic scoring can rank
// candidates but can never select one or write a human verdict field.
type ZMFAutomaticReview struct {
	ReviewerType string   `json:"reviewer_type"`
	Selected     bool     `json:"selected"`
	Verdict      string   `json:"verdict"`
	Check        string   `json:"check"`
	Score        float64  `json:"score"`
	Rank         int      `json:"rank"`
	TriagePass   bool     `json:"triage_pass"`
	Reasons      []string `json:"reasons"`
}

// NewZMFAutomaticReview builds a fixed-shape automatic response.
func NewZMFAutomaticReview(check string, score float64, rank int, triagePass bool, reasons ...string) ZMFAutomaticReview {
	clean := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if reason = strings.TrimSpace(reason); reason != "" {
			clean = append(clean, reason)
		}
	}
	if clean == nil {
		clean = []string{}
	}
	return ZMFAutomaticReview{
		ReviewerType: ZMFReviewerTypeAutomatic, Selected: false, Verdict: "",
		Check: strings.TrimSpace(check), Score: score, Rank: rank, TriagePass: triagePass, Reasons: clean,
	}
}

// Validate rejects any automatic payload that tries to select, set a verdict
// or impersonate another reviewer.
func (a ZMFAutomaticReview) Validate() error {
	if a.Selected || a.Verdict != "" || a.ReviewerType != ZMFReviewerTypeAutomatic {
		return ErrAutomaticReviewSelected
	}
	if !containsString(zmfAutomaticChecks, a.Check) {
		return ErrUnknownAutomaticCheck
	}
	if a.Rank < 0 {
		return fmt.Errorf("rank 不能为负数")
	}
	return nil
}

// MarshalJSON pins reviewer_type/selected even if a caller built the struct
// by hand instead of through NewZMFAutomaticReview.
func (a ZMFAutomaticReview) MarshalJSON() ([]byte, error) {
	type plain ZMFAutomaticReview
	fixed := plain(a)
	fixed.ReviewerType, fixed.Selected, fixed.Verdict = ZMFReviewerTypeAutomatic, false, ""
	return json.Marshal(fixed)
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// SaveAutomaticReview persists only the sorting fields (rank, triage_pass) of
// a candidate. Verdict, reject_reasons, series_check, motion_check, null_note
// and review history are never touched, so no automatic path can write a human
// decision. The returned payload is what the HTTP layer must respond with.
func (r *SeriesRepository) SaveAutomaticReview(ctx context.Context, candidateID string, review ZMFAutomaticReview) (ZMFAutomaticReview, error) {
	if err := review.Validate(); err != nil {
		return ZMFAutomaticReview{}, err
	}
	candidateID = strings.TrimSpace(candidateID)
	if candidateID == "" {
		return ZMFAutomaticReview{}, fmt.Errorf("candidate id required")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	result, err := r.db.sql.ExecContext(ctx, `UPDATE zmf_slot_candidate SET rank=?,triage_pass=?,updated_at=? WHERE candidate_id=?`,
		review.Rank, boolInt(review.TriagePass), Now(), candidateID)
	if err != nil {
		return ZMFAutomaticReview{}, repositoryError(err)
	}
	if err := requireAffected(result); err != nil {
		return ZMFAutomaticReview{}, err
	}
	return review, nil
}

// ZMFReviewerTypeCount counts run/image metadata rows and review history rows
// tagged with a reviewer type. It backs the "non-human paths wrote zero human
// rows" test and can be exposed as an integrity probe.
func (d *DB) ZMFReviewerTypeCount(ctx context.Context, reviewerType string) (int, error) {
	var total int
	err := d.sql.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM runs WHERE json_extract(meta,'$.zmfReviewerType')=?)
 +(SELECT COUNT(*) FROM images WHERE json_extract(meta,'$.zmfReviewerType')=?)
 +(SELECT COUNT(*) FROM zmf_review_history WHERE reviewer_type=?)`, reviewerType, reviewerType, reviewerType).Scan(&total)
	return total, err
}

// ZMFAttributionRecords reads every decided candidate joined to the Spec that
// produced its image. Null and undecided verdicts are returned as-is; the
// aggregation excludes them from every denominator. The workflow segment is the
// Spec's model_profile_hash (the frozen profile embeds the workflow SHA-256)
// unless the compiled data carries an explicit workflow_hash.
func (d *DB) ZMFAttributionRecords(ctx context.Context) ([]zmfseries.AttributionRecord, error) {
	query := `SELECT c.verdict,c.reject_reasons_json,
 COALESCE(json_extract(s.data,'$.spec.recipe_id'),s.recipe_id,''),
 COALESCE(json_extract(s.data,'$.spec.style_id'),''),
 COALESCE(json_extract(s.data,'$.spec.color_id'),''),
 COALESCE(json_extract(s.data,'$.spec.layout_id'),''),
 COALESCE(NULLIF(json_extract(s.data,'$.spec.scene_id'),''),k.scene,''),
 COALESCE(k.series_id,''),COALESCE(printf('%02d',k.slot_no),''),
 COALESCE(NULLIF(json_extract(s.data,'$.spec.workflow_hash'),''),s.model_profile_hash,''),
 COALESCE(json_extract(s.data,'$.spec.pool_revision'),'')
 FROM zmf_slot_candidate c
 LEFT JOIN zmf_spec s ON s.task_id=(SELECT e.task_id FROM zmf_evidence e WHERE e.image_id=c.image_id ORDER BY e.pass LIMIT 1)
 LEFT JOIN zmf_shot_slot k ON k.slot_id=c.slot_id
 ORDER BY c.created_at,c.candidate_id`
	rows, err := d.sql.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []zmfseries.AttributionRecord{}
	for rows.Next() {
		var record zmfseries.AttributionRecord
		var reasons string
		if err := rows.Scan(&record.Verdict, &reasons, &record.Recipe, &record.Style, &record.Color, &record.Layout,
			&record.Scene, &record.Series, &record.Slot, &record.WorkflowHash, &record.PoolRevision); err != nil {
			return nil, err
		}
		record.RejectReasons = decodeStringList(reasons)
		out = append(out, record)
	}
	return out, rows.Err()
}

// ZMFAttribution returns the per-segment attribution report; segments are
// never merged across workflow_hash + pool_revision pairs.
func (d *DB) ZMFAttribution(ctx context.Context) ([]zmfseries.AttributionSegment, error) {
	records, err := d.ZMFAttributionRecords(ctx)
	if err != nil {
		return nil, err
	}
	return zmfseries.BuildAttribution(records), nil
}
