package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"modernc.org/sqlite"
)

// NightRunRepository adapts the dedicated v2 night-run tables to nightrun.Repository.
// Construct it after store.Open; the constructor installs its schema transactionally
// without changing the store's existing migration sequence.
type NightRunRepository struct {
	db *DB
}

func NewNightRunRepository(db *DB) (*NightRunRepository, error) {
	if db == nil || db.sql == nil {
		return nil, fmt.Errorf("%w: night-run database is required", nightrun.ErrInvalid)
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	tx, err := db.sql.Begin()
	if err != nil {
		return nil, fmt.Errorf("init night-run schema: %w", nightRunRepositoryError(err))
	}
	defer tx.Rollback()
	if err := migrateNightRunQuotaGroups(tx); err != nil {
		return nil, fmt.Errorf("migrate night-run schema: %w", nightRunRepositoryError(err))
	}
	if err := migrateNightRunStageIdentity(tx); err != nil {
		return nil, fmt.Errorf("migrate night-run stage identity: %w", nightRunRepositoryError(err))
	}
	for _, statement := range zmfV2NightRunSchemaStatements {
		if _, err := tx.Exec(statement); err != nil {
			return nil, fmt.Errorf("init night-run schema: %w", nightRunRepositoryError(err))
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("init night-run schema: %w", nightRunRepositoryError(err))
	}
	return &NightRunRepository{db: db}, nil
}

var _ nightrun.Repository = (*NightRunRepository)(nil)

// ListActiveLocks reports durable locks, including locks left by an exited worker.
func (r *NightRunRepository) ListActiveLocks(ctx context.Context) ([]nightrun.Lock, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT scope,owner,expires_at FROM zmf_v2_night_lock ORDER BY scope`)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer rows.Close()
	out := []nightrun.Lock{}
	for rows.Next() {
		var lock nightrun.Lock
		var expires int64
		if err := rows.Scan(&lock.Scope, &lock.Owner, &expires); err != nil {
			return nil, err
		}
		lock.ExpiresAt = time.Unix(expires, 0).UTC()
		out = append(out, lock)
	}
	return out, rows.Err()
}

// AggregatePlans uses independent subqueries so joins cannot multiply ledger or
// image rows. The same series+slot from several plans is deliberately combined.
func (r *NightRunRepository) AggregatePlans(ctx context.Context) ([]nightrun.PlanAggregate, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT i.series_id,i.slot_id,
 COALESCE(SUM(i.quota * CASE WHEN p.quota_unit='group' THEN 2 ELSE 1 END),0),
 (SELECT COUNT(*) FROM zmf_v2_night_evidence e WHERE e.item_id IN (SELECT item_id FROM zmf_v2_night_item WHERE series_id=i.series_id AND slot_id=i.slot_id)),
 (SELECT COUNT(*) FROM zmf_v2_night_image im WHERE im.item_id IN (SELECT item_id FROM zmf_v2_night_item WHERE series_id=i.series_id AND slot_id=i.slot_id)),
 (SELECT COUNT(*) FROM zmf_v2_night_candidate c WHERE c.series_id=i.series_id AND c.slot_id=i.slot_id AND (c.pass_name='krea2_refine' OR c.pass_name='')),
 (SELECT COUNT(*) FROM zmf_v2_night_item si WHERE si.series_id=i.series_id AND si.slot_id=i.slot_id AND si.state='submitting'),
 (SELECT COALESCE(SUM(c.selected),0) FROM zmf_v2_night_candidate c WHERE c.series_id=i.series_id AND c.slot_id=i.slot_id)
 FROM zmf_v2_night_item i JOIN zmf_v2_night_plan p ON p.plan_id=i.plan_id
 GROUP BY i.series_id,i.slot_id ORDER BY i.series_id,i.slot_id`)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer rows.Close()
	out := []nightrun.PlanAggregate{}
	for rows.Next() {
		var row nightrun.PlanAggregate
		if err := rows.Scan(&row.SeriesID, &row.SlotID, &row.PlannedOutputs, &row.LedgerRows, &row.DoneOutputs, &row.AcceptedOutputs, &row.SubmittingRows, &row.Selected); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *NightRunRepository) ItemOutputPaths(ctx context.Context, itemID string) ([]string, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT path FROM zmf_v2_night_image WHERE item_id=? AND path<>'' ORDER BY pass_name,image_id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		out = append(out, path)
	}
	return out, rows.Err()
}

// QueueFallback only returns an already completed sibling. It performs no write
// and no generation; switching is a UI selection of existing local output.
func (r *NightRunRepository) QueueFallback(ctx context.Context, kind, id string) (nightrun.QueueTask, bool, error) {
	if kind == "h3" {
		var task nightrun.QueueTask
		var created, updated string
		err := r.db.sql.QueryRowContext(ctx, `SELECT c.clip_id,s.series_id,c.slot_id,c.h3_task_id,
 (SELECT b.file_path FROM zmf_clip b
  WHERE b.slot_id=c.slot_id AND b.clip_id<>c.clip_id
  AND b.status='succeeded' AND b.file_path<>''
  ORDER BY b.updated_at DESC,b.clip_id LIMIT 1),c.created_at,c.updated_at
 FROM zmf_clip c JOIN zmf_shot_slot s ON s.slot_id=c.slot_id
 WHERE c.clip_id=? AND c.status='failed' AND EXISTS (
 SELECT 1 FROM zmf_clip b
 WHERE b.slot_id=c.slot_id AND b.clip_id<>c.clip_id
 AND b.status='succeeded' AND b.file_path<>'' )`, id).Scan(&task.ID, &task.SeriesID, &task.SlotID, &task.TaskID, &task.OutputPath, &created, &updated)
		if err != nil {
			return task, false, err
		}
		task.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		task.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		task.Kind, task.Status, task.OutputPaths = "h3", "succeeded", []string{task.OutputPath}
		return task, true, nil
	}
	if kind != "nightrun" {
		return nightrun.QueueTask{}, false, nightRunInvalid("unknown queue kind")
	}
	var task nightrun.QueueTask
	var failedState string
	err := r.db.sql.QueryRowContext(ctx, `SELECT series_id,slot_id,state FROM zmf_v2_night_item WHERE item_id=?`, id).Scan(&task.SeriesID, &task.SlotID, &failedState)
	if err != nil {
		return task, false, err
	}
	if failedState != "failed" {
		return task, false, nil
	}
	task.ID, task.Kind, task.Status = id, kind, "succeeded"
	rows, err := r.db.sql.QueryContext(ctx, `SELECT i.item_id,im.path FROM zmf_v2_night_item i JOIN zmf_v2_night_image im ON im.item_id=i.item_id
 WHERE i.series_id=? AND i.slot_id=? AND i.item_id<>? AND i.state='succeeded' AND im.path<>'' ORDER BY i.item_id,im.pass_name`, task.SeriesID, task.SlotID, id)
	if err != nil {
		return task, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var sibling, path string
		if err := rows.Scan(&sibling, &path); err != nil {
			return task, false, err
		}
		task.OutputPaths = append(task.OutputPaths, path)
	}
	if len(task.OutputPaths) > 0 {
		task.OutputPath = task.OutputPaths[0]
	}
	return task, len(task.OutputPaths) > 0, rows.Err()
}

// H3QueueTasks reads the shared clip ledger only. It never constructs a client
// or refreshes/submits a paid task; refresh is an explicit query-only operation.
func (r *NightRunRepository) H3QueueTasks(ctx context.Context) ([]nightrun.QueueTask, error) {
	rows, err := r.db.sql.QueryContext(ctx, `SELECT c.clip_id,s.series_id,c.slot_id,c.h3_task_id,c.status,c.file_path,
 COALESCE(c.error_code,''),COALESCE(c.error_message,''),c.created_at,c.updated_at,c.duration,c.resolution,c.cost_usd
 FROM zmf_clip c JOIN zmf_shot_slot s ON s.slot_id=c.slot_id
 WHERE c.status IN ('submitting','submitted','running','succeeded','failed','unknown') ORDER BY c.created_at DESC,c.clip_id`)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer rows.Close()
	out := []nightrun.QueueTask{}
	for rows.Next() {
		var task nightrun.QueueTask
		var created, updated string
		if err := rows.Scan(&task.ID, &task.SeriesID, &task.SlotID, &task.TaskID, &task.Status, &task.OutputPath, &task.ErrorCode, &task.Message, &created, &updated, &task.DurationSeconds, &task.Resolution, &task.CostUSD); err != nil {
			return nil, err
		}
		task.Kind = "h3"
		task.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		task.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		if task.OutputPath != "" {
			task.OutputPaths = []string{task.OutputPath}
		}
		out = append(out, task)
	}
	return out, rows.Err()
}

func nightRunRepositoryError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %w", nightrun.ErrNotFound, err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		// SQLite result codes 5 and 6 are SQLITE_BUSY and SQLITE_LOCKED. The
		// driver does not export these constants, but Code() preserves extended
		// result codes, so mask to the primary code.
		switch sqliteErr.Code() & 0xff {
		case 5, 6:
			// Preserve both the domain sentinel and the original SQLite error so
			// callers can recognize/retry busy without losing driver diagnostics.
			return fmt.Errorf("%w: %w", nightrun.ErrBusy, err)
		case 19: // SQLITE_CONSTRAINT, including UNIQUE/CHECK/FK/TRIGGER.
			return fmt.Errorf("%w: %w", nightrun.ErrConflict, err)
		}
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "database is locked") || strings.Contains(message, "database table is locked") ||
		strings.Contains(message, "sqlite_busy") || strings.Contains(message, "sqlite_locked") {
		return fmt.Errorf("%w: %w", nightrun.ErrBusy, err)
	}
	if strings.Contains(message, "unique constraint") || strings.Contains(message, "foreign key constraint") ||
		strings.Contains(message, "check constraint") || strings.Contains(message, "constraint failed") {
		return fmt.Errorf("%w: %w", nightrun.ErrConflict, err)
	}
	return err
}

func nightRunInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", nightrun.ErrInvalid, fmt.Sprintf(format, args...))
}

func nightRunConflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", nightrun.ErrConflict, fmt.Sprintf(format, args...))
}

func nightRunID(value, field string) error {
	if strings.TrimSpace(value) == "" || len(value) > 200 || strings.ContainsAny(value, "\r\n\x00") {
		return nightRunInvalid("%s is invalid", field)
	}
	return nil
}

func nightRunSHA256(value, field string) error {
	if len(value) != 64 {
		return nightRunInvalid("%s must be SHA-256", field)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return nightRunInvalid("%s must be SHA-256", field)
	}
	return nil
}

func nightRunStatus(value nightrun.PlanStatus) error {
	switch value {
	case nightrun.PlanPlanned, nightrun.PlanFrozen, nightrun.PlanRunning, nightrun.PlanPaused, nightrun.PlanCompleted, nightrun.PlanFailed:
		return nil
	default:
		return nightRunInvalid("invalid plan status")
	}
}

func nightRunPlanTransitionValid(from, to nightrun.PlanStatus) bool {
	if from == nightrun.PlanPlanned {
		return to == nightrun.PlanPlanned || to == nightrun.PlanFrozen
	}
	if to == from {
		return true
	}
	switch from {
	case nightrun.PlanFrozen:
		return to == nightrun.PlanRunning || to == nightrun.PlanPaused
	case nightrun.PlanRunning:
		return to == nightrun.PlanPaused || to == nightrun.PlanCompleted || to == nightrun.PlanFailed
	case nightrun.PlanPaused:
		return to == nightrun.PlanRunning || to == nightrun.PlanCompleted || to == nightrun.PlanFailed
	case nightrun.PlanCompleted, nightrun.PlanFailed:
		return to == nightrun.PlanRunning
	default:
		return false
	}
}

func nightRunSensitive(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			normalized := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
			switch normalized {
			case "authorization", "api_key", "apikey", "access_token", "refresh_token", "password", "secret", "headers", "x_handdraw_token":
				return true
			}
			if nightRunSensitive(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if nightRunSensitive(child) {
				return true
			}
		}
	}
	return false
}

func nightRunGenerateValid(request nightrun.GenerateRequest) error {
	if len(request.Items) != 1 {
		return nightRunInvalid("generate_request.items must contain exactly one item")
	}
	if request.DirectPrompt || strings.TrimSpace(request.Prompt) != "" {
		return nightRunInvalid("prompt/directPrompt bypass is disabled")
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(request.ModelRef)), "site:") {
		return nightRunInvalid("remote models are disabled")
	}
	if request.Seed < 0 {
		return nightRunInvalid("generate_request.seed cannot be negative")
	}
	if raw := strings.TrimSpace(request.ComfyURL); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nightRunInvalid("comfyUrl must be a loopback URL")
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return nightRunInvalid("comfyUrl must be HTTP(S)")
		}
		host := strings.ToLower(parsed.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return nightRunInvalid("comfyUrl must be a loopback URL")
		}
		if strings.Contains(parsed.Path, "..") {
			return nightRunInvalid("comfyUrl path is invalid")
		}
	}
	if nightRunSensitive(request.Items) || nightRunSensitive(request.Spec) || nightRunSensitive(request.Catalog) {
		return nightRunInvalid("generate_request contains credentials or headers")
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	// Validate the JSON-shaped graph as well, so typed nested slices/maps supplied
	// directly by another Go adapter cannot bypass the HTTP validator's checks.
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	if nightRunSensitive(decoded) {
		return nightRunInvalid("generate_request contains credentials or headers")
	}
	return nil
}

func nightRunGenerateJSON(request nightrun.GenerateRequest) (string, error) {
	if err := nightRunGenerateValid(request); err != nil {
		return "", err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode generate request: %w", err)
	}
	return string(raw), nil
}

func nightRunQuotaUnit(plan nightrun.Plan) nightrun.QuotaUnit {
	if plan.QuotaUnit == "" {
		return nightrun.QuotaUnitImage
	}
	return plan.QuotaUnit
}

func nightRunBudgetLimit(unit nightrun.QuotaUnit) int {
	if unit == nightrun.QuotaUnitGroup {
		return nightrun.HardBudget
	}
	return 406
}

func nightRunPlanFieldsValid(plan nightrun.Plan) error {
	plan.QuotaUnit = nightRunQuotaUnit(plan)
	if err := nightRunID(plan.ID, "plan.id"); err != nil {
		return err
	}
	if plan.Revision < 1 {
		return nightRunInvalid("plan.revision must be positive")
	}
	if err := nightRunStatus(plan.Status); err != nil {
		return err
	}
	if !plan.QuotaUnit.Valid() {
		return nightRunInvalid("plan.quota_unit must be image or group")
	}
	limit := nightRunBudgetLimit(plan.QuotaUnit)
	if plan.Budget < 1 || plan.Budget > limit {
		return nightRunInvalid("plan.budget is outside the hard limit")
	}
	if plan.WorkflowSHA256 != "" {
		if err := nightRunSHA256(plan.WorkflowSHA256, "plan.workflow_sha256"); err != nil {
			return err
		}
	}
	return nil
}

func nightRunItemFieldsValid(item nightrun.Item, initial bool) error {
	if err := nightRunID(item.ID, "item.id"); err != nil {
		return err
	}
	if err := nightRunID(item.PlanID, "item.plan_id"); err != nil {
		return err
	}
	for field, value := range map[string]string{"series_id": item.SeriesID, "slot_id": item.SlotID, "decision_id": item.DecisionID} {
		if err := nightRunID(value, "item."+field); err != nil {
			return err
		}
	}
	if item.Version < 1 || item.Quota < 1 || item.Seed < 0 || item.SubmitAttempts < 0 || item.ConflictRetries < 0 {
		return nightRunInvalid("item numeric fields are invalid")
	}
	if err := nightRunSHA256(item.SpecHash, "item.spec_hash"); err != nil {
		return err
	}
	if !item.State.Valid() {
		return nightRunInvalid("item.state is invalid")
	}
	if initial && (item.Version != 1 || item.State != nightrun.Planned || item.RequestID != "" || item.TaskID != "" ||
		item.SubmitAttempts != 0 || item.ConflictRetries != 0 || item.ErrorCode != "" || item.Message != "") {
		return nightRunInvalid("new plan items must be pristine planned items")
	}
	_, err := nightRunGenerateJSON(item.GenerateRequest)
	return err
}

func nightRunItemsValid(plan nightrun.Plan, initial bool) error {
	unit := nightRunQuotaUnit(plan)
	limit := nightRunBudgetLimit(unit)
	if len(plan.Items) == 0 || len(plan.Items) > limit {
		return nightRunInvalid("plan item count exceeds its quota-unit limit")
	}
	ids := make(map[string]bool, len(plan.Items))
	decisions := make(map[string]bool, len(plan.Items))
	total := 0
	for _, item := range plan.Items {
		if item.PlanID != plan.ID {
			return nightRunInvalid("item.plan_id does not match its plan")
		}
		if err := nightRunItemFieldsValid(item, initial); err != nil {
			return err
		}
		if ids[item.ID] {
			return nightRunInvalid("duplicate item id")
		}
		ids[item.ID] = true
		decisionKey := item.SeriesID + "\x00" + item.SlotID + "\x00" + item.DecisionID
		if decisions[decisionKey] {
			return nightRunInvalid("duplicate decision in a slot")
		}
		decisions[decisionKey] = true
		if unit == nightrun.QuotaUnitGroup && item.Quota != 1 {
			return nightRunInvalid("group plan items must have quota 1")
		}
		total += item.Quota
	}
	if total > limit || total > plan.Budget {
		return nightRunInvalid("plan quota exceeds the quota-unit or plan budget")
	}
	return nil
}

const nightRunPlanColumns = `plan_id,revision,status,budget,quota_unit,workflow_sha256,output_dir,created_at,updated_at,frozen_at,started_at,completed_at,pause_reason,last_progress_at,last_heartbeat_at`

const nightRunItemColumns = `item_id,plan_id,version,series_id,slot_id,decision_id,quota,seed,spec_hash,generate_request_json,state,request_id,task_id,submit_attempts,conflict_retries,error_code,message,created_at,updated_at`

type nightRunScanner interface {
	Scan(...any) error
}

func scanNightRunPlan(row nightRunScanner) (nightrun.Plan, error) {
	var plan nightrun.Plan
	var created, updated, frozen, started, completed, progress, heartbeat string
	if err := row.Scan(&plan.ID, &plan.Revision, &plan.Status, &plan.Budget, &plan.QuotaUnit, &plan.WorkflowSHA256, &plan.OutputDir,
		&created, &updated, &frozen, &started, &completed, &plan.PauseReason, &progress, &heartbeat); err != nil {
		return nightrun.Plan{}, err
	}
	plan.CreatedAt, plan.UpdatedAt, plan.LastProgressAt = parseTime(created), parseTime(updated), parseTime(progress)
	plan.FrozenAt, plan.StartedAt, plan.CompletedAt, plan.LastHeartbeatAt = nightRunOptionalTime(frozen), nightRunOptionalTime(started), nightRunOptionalTime(completed), nightRunOptionalTime(heartbeat)
	plan.Items = []nightrun.Item{}
	return plan, nil
}

func nightRunOptionalTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	parsed := parseTime(value)
	return &parsed
}

func scanNightRunItem(row nightRunScanner) (nightrun.Item, error) {
	var item nightrun.Item
	var generated, created, updated string
	if err := row.Scan(&item.ID, &item.PlanID, &item.Version, &item.SeriesID, &item.SlotID, &item.DecisionID,
		&item.Quota, &item.Seed, &item.SpecHash, &generated, &item.State, &item.RequestID, &item.TaskID,
		&item.SubmitAttempts, &item.ConflictRetries, &item.ErrorCode, &item.Message, &created, &updated); err != nil {
		return nightrun.Item{}, err
	}
	if err := json.Unmarshal([]byte(generated), &item.GenerateRequest); err != nil {
		return nightrun.Item{}, fmt.Errorf("decode stored generate request: %w", err)
	}
	item.CreatedAt, item.UpdatedAt = parseTime(created), parseTime(updated)
	return item, nil
}

func (r *NightRunRepository) insertNightRunItem(ctx context.Context, tx *sql.Tx, item nightrun.Item) error {
	generated, err := nightRunGenerateJSON(item.GenerateRequest)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_item (`+nightRunItemColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.ID, item.PlanID, item.Version, item.SeriesID, item.SlotID, item.DecisionID, item.Quota, item.Seed,
		item.SpecHash, generated, item.State, item.RequestID, item.TaskID, item.SubmitAttempts, item.ConflictRetries,
		item.ErrorCode, item.Message, timeText(item.CreatedAt, Now()), timeText(item.UpdatedAt, Now()))
	return nightRunRepositoryError(err)
}

func (r *NightRunRepository) CreatePlan(ctx context.Context, plan nightrun.Plan) error {
	if err := nightRunPlanFieldsValid(plan); err != nil {
		return err
	}
	if plan.Revision != 1 || plan.Status != nightrun.PlanPlanned || plan.FrozenAt != nil || plan.StartedAt != nil ||
		plan.CompletedAt != nil || plan.LastHeartbeatAt != nil {
		return nightRunInvalid("CreatePlan requires a new planned revision")
	}
	if err := nightRunItemsValid(plan, true); err != nil {
		return err
	}
	generatedPlan := plan
	generatedPlan.QuotaUnit = nightRunQuotaUnit(plan)
	now := Now()
	generatedPlan.CreatedAt = parseTime(timeText(plan.CreatedAt, now))
	generatedPlan.UpdatedAt = parseTime(timeText(plan.UpdatedAt, generatedPlan.CreatedAt.Format(time.RFC3339Nano)))
	generatedPlan.LastProgressAt = parseTime(timeText(plan.LastProgressAt, generatedPlan.UpdatedAt.Format(time.RFC3339Nano)))

	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_plan (`+nightRunPlanColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		generatedPlan.ID, generatedPlan.Revision, generatedPlan.Status, generatedPlan.Budget, generatedPlan.QuotaUnit, generatedPlan.WorkflowSHA256,
		generatedPlan.OutputDir, generatedPlan.CreatedAt.Format(time.RFC3339Nano), generatedPlan.UpdatedAt.Format(time.RFC3339Nano),
		nightRunOptionalText(generatedPlan.FrozenAt), nightRunOptionalText(generatedPlan.StartedAt), nightRunOptionalText(generatedPlan.CompletedAt),
		generatedPlan.PauseReason, generatedPlan.LastProgressAt.Format(time.RFC3339Nano), "")
	if err != nil {
		return nightRunRepositoryError(err)
	}
	for _, item := range plan.Items {
		if err := r.insertNightRunItem(ctx, tx, item); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

func (r *NightRunRepository) loadNightRunPlan(ctx context.Context, tx *sql.Tx, planID string) (nightrun.Plan, error) {
	plan, err := scanNightRunPlan(tx.QueryRowContext(ctx, `SELECT `+nightRunPlanColumns+` FROM zmf_v2_night_plan WHERE plan_id=?`, planID))
	if err != nil {
		return nightrun.Plan{}, nightRunRepositoryError(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item WHERE plan_id=? ORDER BY item_id`, planID)
	if err != nil {
		return nightrun.Plan{}, nightRunRepositoryError(err)
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanNightRunItem(rows)
		if err != nil {
			return nightrun.Plan{}, err
		}
		plan.Items = append(plan.Items, item)
	}
	if err := rows.Err(); err != nil {
		return nightrun.Plan{}, nightRunRepositoryError(err)
	}
	return plan, nil
}

func (r *NightRunRepository) GetPlan(ctx context.Context, planID string) (nightrun.Plan, error) {
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightrun.Plan{}, nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	plan, err := r.loadNightRunPlan(ctx, tx, planID)
	if err != nil {
		return nightrun.Plan{}, err
	}
	if err := tx.Commit(); err != nil {
		return nightrun.Plan{}, nightRunRepositoryError(err)
	}
	return plan, nil
}

func (r *NightRunRepository) ListPlans(ctx context.Context) ([]nightrun.Plan, error) {
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+nightRunPlanColumns+` FROM zmf_v2_night_plan ORDER BY updated_at DESC, plan_id`)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	plans := []nightrun.Plan{}
	for rows.Next() {
		plan, err := scanNightRunPlan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		plans = append(plans, plan)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nightRunRepositoryError(err)
	}
	if err := rows.Close(); err != nil {
		return nil, nightRunRepositoryError(err)
	}
	itemRows, err := tx.QueryContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item ORDER BY plan_id, item_id`)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer itemRows.Close()
	byPlan := make(map[string][]nightrun.Item)
	for itemRows.Next() {
		item, err := scanNightRunItem(itemRows)
		if err != nil {
			return nil, err
		}
		byPlan[item.PlanID] = append(byPlan[item.PlanID], item)
	}
	if err := itemRows.Err(); err != nil {
		return nil, nightRunRepositoryError(err)
	}
	for i := range plans {
		plans[i].Items = byPlan[plans[i].ID]
		if plans[i].Items == nil {
			plans[i].Items = []nightrun.Item{}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nightRunRepositoryError(err)
	}
	return plans, nil
}

func nightRunOptionalText(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func sameNightRunOptionalTime(stored, incoming *time.Time) bool {
	if stored == nil || incoming == nil {
		return stored == nil && incoming == nil
	}
	return stored.Equal(*incoming)
}

func sameNightRunDefinition(stored, incoming nightrun.Item) bool {
	storedJSON, storedErr := nightRunGenerateJSON(stored.GenerateRequest)
	incomingJSON, incomingErr := nightRunGenerateJSON(incoming.GenerateRequest)
	return stored.PlanID == incoming.PlanID && stored.SeriesID == incoming.SeriesID && stored.SlotID == incoming.SlotID &&
		stored.DecisionID == incoming.DecisionID && stored.Quota == incoming.Quota && stored.Seed == incoming.Seed &&
		stored.SpecHash == incoming.SpecHash && stored.CreatedAt.Equal(incoming.CreatedAt) && storedErr == nil && incomingErr == nil && storedJSON == incomingJSON
}

func (r *NightRunRepository) SavePlan(ctx context.Context, plan nightrun.Plan, expectedRevision int64) error {
	plan.QuotaUnit = nightRunQuotaUnit(plan)
	if err := nightRunPlanFieldsValid(plan); err != nil {
		return err
	}
	if expectedRevision < 1 || plan.Revision != expectedRevision+1 {
		return nightRunConflict("plan revision compare-and-swap failed")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	stored, err := r.loadNightRunPlan(ctx, tx, plan.ID)
	if err != nil {
		return err
	}
	if stored.Revision != expectedRevision {
		return nightRunConflict("plan revision compare-and-swap failed")
	}
	if nightRunQuotaUnit(stored) != plan.QuotaUnit {
		return nightRunConflict("plan quota_unit is immutable")
	}
	if !stored.CreatedAt.Equal(plan.CreatedAt) {
		return nightRunConflict("plan created_at is immutable")
	}
	if stored.Status != nightrun.PlanPlanned && plan.Status == nightrun.PlanPlanned {
		return nightRunConflict("a frozen plan cannot become planned")
	}
	if !nightRunPlanTransitionValid(stored.Status, plan.Status) {
		return nightRunConflict("illegal plan status transition %s to %s", stored.Status, plan.Status)
	}
	if plan.Status == nightrun.PlanFrozen && plan.FrozenAt == nil {
		return nightRunConflict("a frozen plan requires frozen_at")
	}
	if plan.Status == nightrun.PlanRunning && plan.StartedAt == nil {
		return nightRunConflict("a running plan requires started_at")
	}
	if stored.FrozenAt != nil && !sameNightRunOptionalTime(stored.FrozenAt, plan.FrozenAt) {
		return nightRunConflict("plan frozen_at is immutable")
	}
	if stored.StartedAt != nil && !sameNightRunOptionalTime(stored.StartedAt, plan.StartedAt) {
		return nightRunConflict("plan started_at is immutable")
	}
	definitionLocked := stored.Status != nightrun.PlanPlanned || plan.Status != nightrun.PlanPlanned
	if definitionLocked {
		if stored.Budget != plan.Budget || stored.WorkflowSHA256 != plan.WorkflowSHA256 || stored.OutputDir != plan.OutputDir {
			return nightRunConflict("frozen plan budget/workflow/output are immutable")
		}
		if plan.Items != nil {
			if len(plan.Items) != len(stored.Items) {
				return nightRunConflict("frozen plan items are immutable")
			}
			storedByID := make(map[string]nightrun.Item, len(stored.Items))
			for _, storedItem := range stored.Items {
				storedByID[storedItem.ID] = storedItem
			}
			for _, incomingItem := range plan.Items {
				storedItem, ok := storedByID[incomingItem.ID]
				if !ok || !sameNightRunDefinition(storedItem, incomingItem) {
					return nightRunConflict("frozen plan items are immutable")
				}
			}
		}
	} else if plan.Items != nil {
		if err := nightRunItemsValid(plan, true); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE zmf_v2_night_plan SET revision=?,status=?,budget=?,workflow_sha256=?,output_dir=?,
	updated_at=?,frozen_at=?,started_at=?,completed_at=?,pause_reason=?,last_progress_at=? WHERE plan_id=? AND revision=?`,
		plan.Revision, plan.Status, plan.Budget, plan.WorkflowSHA256, plan.OutputDir, timeText(plan.UpdatedAt, Now()),
		nightRunOptionalText(plan.FrozenAt), nightRunOptionalText(plan.StartedAt), nightRunOptionalText(plan.CompletedAt),
		plan.PauseReason, timeText(plan.LastProgressAt, stored.LastProgressAt.Format(time.RFC3339Nano)), plan.ID, expectedRevision)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if affected != 1 {
		return nightRunConflict("plan revision compare-and-swap failed")
	}
	if !definitionLocked && plan.Items != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM zmf_v2_night_item WHERE plan_id=?`, plan.ID); err != nil {
			return nightRunRepositoryError(err)
		}
		for _, item := range plan.Items {
			if err := r.insertNightRunItem(ctx, tx, item); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

func (r *NightRunRepository) GetItem(ctx context.Context, itemID string) (nightrun.Item, error) {
	item, err := scanNightRunItem(r.db.sql.QueryRowContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item WHERE item_id=?`, itemID))
	if err != nil {
		return nightrun.Item{}, nightRunRepositoryError(err)
	}
	return item, nil
}

func (r *NightRunRepository) SaveItem(ctx context.Context, item nightrun.Item, expectedVersion int64) error {
	if err := nightRunItemFieldsValid(item, false); err != nil {
		return err
	}
	if expectedVersion < 1 || item.Version != expectedVersion+1 {
		return nightRunConflict("item version compare-and-swap failed")
	}
	if item.State == nightrun.Succeeded {
		return nightRunConflict("succeeded items must be committed through CompleteItem")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	stored, err := scanNightRunItem(tx.QueryRowContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item WHERE item_id=?`, item.ID))
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if stored.Version != expectedVersion {
		return nightRunConflict("item version compare-and-swap failed")
	}
	if !sameNightRunDefinition(stored, item) {
		return nightRunConflict("item identity, quota, spec hash and generate request are immutable")
	}
	if !nightrun.CanTransition(stored.State, item.State) {
		return nightRunConflict("illegal item state transition %s to %s", stored.State, item.State)
	}
	if stored.TaskID != "" && item.TaskID != stored.TaskID {
		return nightRunConflict("item task_id is immutable")
	}
	if stored.RequestID != "" && item.RequestID != stored.RequestID &&
		!(stored.TaskID == "" && item.TaskID == "" && stored.State == nightrun.Failed && item.State == nightrun.Compiled) {
		return nightRunConflict("item request_id is immutable")
	}
	if (item.State == nightrun.Submitted || item.State == nightrun.Running) && strings.TrimSpace(item.TaskID) == "" {
		return nightRunConflict("submitted/running items require task_id")
	}
	if item.State == nightrun.Submitting && strings.TrimSpace(item.RequestID) == "" {
		return nightRunConflict("submitting items require request_id")
	}
	result, err := tx.ExecContext(ctx, `UPDATE zmf_v2_night_item SET version=?,state=?,request_id=?,task_id=?,submit_attempts=?,
	conflict_retries=?,error_code=?,message=?,updated_at=? WHERE item_id=? AND version=?`,
		item.Version, item.State, item.RequestID, item.TaskID, item.SubmitAttempts, item.ConflictRetries, item.ErrorCode,
		item.Message, timeText(item.UpdatedAt, Now()), item.ID, expectedVersion)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if affected != 1 {
		return nightRunConflict("item version compare-and-swap failed")
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

func nightRunProtectedResultValue(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "selected") || strings.Contains(lower, "human") || strings.Contains(lower, "20261129")
}

func validateNightRunResults(request nightrun.CompleteItemRequest, item nightrun.Item, unit nightrun.QuotaUnit) error {
	if strings.TrimSpace(request.ItemID) == "" || request.ExpectedVersion < 1 || strings.TrimSpace(request.TaskID) == "" {
		return nightRunInvalid("completion identity is required")
	}
	if len(request.Results) == 0 || (unit == nightrun.QuotaUnitGroup && len(request.Results) != 2) || (unit == nightrun.QuotaUnitImage && len(request.Results) > item.Quota) {
		return nightRunConflict("result count does not match the quota unit")
	}
	if item.TaskID == "" || request.TaskID != item.TaskID {
		return nightRunConflict("completion task_id does not match the item")
	}
	if item.State != nightrun.Submitted && item.State != nightrun.Running && item.State != nightrun.Unknown {
		return nightRunConflict("item state does not allow completion")
	}
	runID := ""
	images := make(map[string]bool, len(request.Results))
	passes := make(map[string]bool, len(request.Results))
	for _, result := range request.Results {
		if strings.TrimSpace(result.RunID) == "" || strings.TrimSpace(result.ImageID) == "" || result.SpecTaskID != request.TaskID {
			return nightRunConflict("result identity does not match the item task")
		}
		if runID == "" {
			runID = result.RunID
		} else if result.RunID != runID {
			return nightRunConflict("one item cannot complete multiple runs")
		}
		if unit == nightrun.QuotaUnitImage && images[result.ImageID] {
			return nightRunConflict("duplicate result image")
		}
		images[result.ImageID] = true
		if unit == nightrun.QuotaUnitGroup {
			if result.GroupIndex != 1 {
				return nightRunConflict("group results must use group_index 1")
			}
			if result.Pass != nightrun.MOSSBasePass && result.Pass != nightrun.Krea2RefinePass {
				return nightRunConflict("group result pass must be moss_base or krea2_refine")
			}
			if passes[result.Pass] {
				return nightRunConflict("duplicate group result pass")
			}
			passes[result.Pass] = true
		}
		if result.Width < 0 || result.Height < 0 {
			return nightRunInvalid("result dimensions cannot be negative")
		}
		for _, value := range []string{result.RunID, result.ImageID, result.SpecTaskID, result.Pass, result.Path, result.Thumb} {
			if nightRunProtectedResultValue(value) {
				return nightRunConflict("night results may only create candidates, never selected/human/history records")
			}
		}
	}
	if unit == nightrun.QuotaUnitGroup && (item.Quota != 1 || len(request.Results) != 2 || !passes[nightrun.MOSSBasePass] || !passes[nightrun.Krea2RefinePass]) {
		return nightRunConflict("a group requires exactly one moss_base and one krea2_refine result")
	}
	event := request.Event
	if event.PlanID != item.PlanID || event.ItemID != item.ID || event.SeriesID != item.SeriesID || event.SlotID != item.SlotID ||
		event.SpecHash != item.SpecHash || event.TaskID != request.TaskID || event.RequestID != item.RequestID {
		return nightRunConflict("completion event identity or slot does not match the item")
	}
	if strings.TrimSpace(event.Stage) == "" || event.Status != string(nightrun.Succeeded) || event.Attempt < 0 || event.DurationMS < 0 {
		return nightRunConflict("completion event is invalid")
	}
	return nil
}

func (r *NightRunRepository) appendNightRunEvent(ctx context.Context, tx *sql.Tx, event nightrun.Event) (nightrun.Event, error) {
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	var itemID any
	if event.ItemID != "" {
		itemID = event.ItemID
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_event
	(timestamp,plan_id,item_id,series_id,slot_id,stage,status,attempt,task_id,request_id,spec_hash,error_code,message,duration_ms)
	VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		event.Timestamp.UTC().Format(time.RFC3339Nano), event.PlanID, itemID, event.SeriesID, event.SlotID, event.Stage,
		event.Status, event.Attempt, event.TaskID, event.RequestID, event.SpecHash, event.ErrorCode, event.Message, event.DurationMS)
	if err != nil {
		return nightrun.Event{}, nightRunRepositoryError(err)
	}
	sequence, err := result.LastInsertId()
	if err != nil {
		return nightrun.Event{}, nightRunRepositoryError(err)
	}
	event.Sequence = sequence
	return event, nil
}

func (r *NightRunRepository) CompleteItem(ctx context.Context, request nightrun.CompleteItemRequest) error {
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	item, err := scanNightRunItem(tx.QueryRowContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item WHERE item_id=?`, request.ItemID))
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if item.Version != request.ExpectedVersion {
		return nightRunConflict("item version compare-and-swap failed")
	}
	plan, err := scanNightRunPlan(tx.QueryRowContext(ctx, `SELECT `+nightRunPlanColumns+` FROM zmf_v2_night_plan WHERE plan_id=?`, item.PlanID))
	if err != nil {
		return nightRunRepositoryError(err)
	}
	unit := nightRunQuotaUnit(plan)
	if err := validateNightRunResults(request, item, unit); err != nil {
		return err
	}
	if plan.Status == nightrun.PlanPlanned {
		return nightRunConflict("a planned plan cannot have completed results")
	}
	now := Now()
	runID := request.Results[0].RunID
	if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_run
	(run_id,item_id,plan_id,series_id,slot_id,task_id,status,created_at) VALUES (?,?,?,?,?,?,'succeeded',?)`,
		runID, item.ID, item.PlanID, item.SeriesID, item.SlotID, request.TaskID, now); err != nil {
		return nightRunRepositoryError(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_spec
	(task_id,item_id,plan_id,series_id,slot_id,spec_hash,run_id,created_at) VALUES (?,?,?,?,?,?,?,?)`,
		request.TaskID, item.ID, item.PlanID, item.SeriesID, item.SlotID, item.SpecHash, runID, now); err != nil {
		return nightRunRepositoryError(err)
	}
	groupID, groupIndex := "", 0
	if unit == nightrun.QuotaUnitGroup {
		groupIndex = 1
		sum := sha256.Sum256([]byte(item.ID + "\x00group\x00" + fmt.Sprint(groupIndex)))
		groupID = "nightgroup_" + hex.EncodeToString(sum[:])
		if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_group
			(group_id,item_id,run_id,plan_id,group_no,created_at) VALUES (?,?,?,?,?,?)`,
			groupID, item.ID, runID, item.PlanID, groupIndex, now); err != nil {
			return nightRunRepositoryError(err)
		}
	}
	for _, result := range request.Results {
		if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_image
	(image_id,item_id,run_id,pass_name,group_id,group_index,sha256,path,thumb,width,height,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			result.ImageID, item.ID, runID, result.Pass, groupID, groupIndex, result.SHA256, result.Path, result.Thumb, result.Width, result.Height, now); err != nil {
			return nightRunRepositoryError(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_evidence
		(item_id,image_id,task_id,pass_name,sha256,width,height,path,thumb,created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			item.ID, result.ImageID, request.TaskID, result.Pass, result.SHA256, result.Width, result.Height, result.Path, result.Thumb, now); err != nil {
			return nightRunRepositoryError(err)
		}
		if unit == nightrun.QuotaUnitImage || result.Pass == nightrun.Krea2RefinePass {
			candidateSum := sha256.Sum256([]byte(item.ID + "\x00" + result.ImageID))
			candidateID := "nightcandidate_" + hex.EncodeToString(candidateSum[:])
			if _, err := tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_candidate
			(candidate_id,item_id,plan_id,series_id,slot_id,run_id,image_id,pass_name,group_id,task_id,kind,selected,human_verdict,source_batch,created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,'candidate',0,'','',?)`,
				candidateID, item.ID, item.PlanID, item.SeriesID, item.SlotID, runID, result.ImageID, result.Pass, groupID, request.TaskID, now); err != nil {
				return nightRunRepositoryError(err)
			}
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE zmf_v2_night_item SET version=?,state='succeeded',task_id=?,error_code='',message='',updated_at=?
	WHERE item_id=? AND version=? AND state IN ('submitted','running','unknown')`,
		item.Version+1, request.TaskID, now, item.ID, item.Version)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if affected != 1 {
		return nightRunConflict("item version compare-and-swap failed")
	}
	if _, err := r.appendNightRunEvent(ctx, tx, request.Event); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

func (r *NightRunRepository) CheckResult(ctx context.Context, itemID string) (err error) {
	defer func() {
		if err != nil {
			err = nightRunRepositoryError(err)
		}
	}()
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	item, err := scanNightRunItem(tx.QueryRowContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item WHERE item_id=?`, itemID))
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if item.State != nightrun.Succeeded {
		return nightRunConflict("item has no committed successful result")
	}
	var runID, runItem, runPlan, runSeries, runSlot, runTask, runStatus string
	err = tx.QueryRowContext(ctx, `SELECT run_id,item_id,plan_id,series_id,slot_id,task_id,status FROM zmf_v2_night_run WHERE item_id=?`, itemID).
		Scan(&runID, &runItem, &runPlan, &runSeries, &runSlot, &runTask, &runStatus)
	if err != nil {
		return fmt.Errorf("missing night result run: %w", err)
	}
	if runItem != item.ID || runPlan != item.PlanID || runSeries != item.SeriesID || runSlot != item.SlotID || runTask != item.TaskID || runStatus != "succeeded" {
		return nightRunConflict("night result run identity is invalid")
	}
	var specItem, specPlan, specSeries, specSlot, specHash, specRun string
	err = tx.QueryRowContext(ctx, `SELECT item_id,plan_id,series_id,slot_id,spec_hash,run_id FROM zmf_v2_night_spec WHERE task_id=?`, item.TaskID).
		Scan(&specItem, &specPlan, &specSeries, &specSlot, &specHash, &specRun)
	if err != nil {
		return fmt.Errorf("missing night result spec: %w", err)
	}
	if specItem != item.ID || specPlan != item.PlanID || specSeries != item.SeriesID || specSlot != item.SlotID || specHash != item.SpecHash || specRun != runID {
		return nightRunConflict("night result spec identity is invalid")
	}
	plan, err := scanNightRunPlan(tx.QueryRowContext(ctx, `SELECT `+nightRunPlanColumns+` FROM zmf_v2_night_plan WHERE plan_id=?`, item.PlanID))
	if err != nil {
		return nightRunRepositoryError(err)
	}
	unit := nightRunQuotaUnit(plan)
	var candidates, images, evidence, invalid int
	if err := tx.QueryRowContext(ctx, `SELECT
	(SELECT COUNT(*) FROM zmf_v2_night_candidate WHERE item_id=?),
	(SELECT COUNT(*) FROM zmf_v2_night_image WHERE item_id=?),
	(SELECT COUNT(*) FROM zmf_v2_night_evidence WHERE item_id=?),
	(SELECT COUNT(*) FROM zmf_v2_night_candidate c
	 LEFT JOIN zmf_v2_night_image i ON i.image_id=c.image_id AND i.pass_name=c.pass_name AND i.item_id=c.item_id AND i.run_id=c.run_id
	 LEFT JOIN zmf_v2_night_evidence e ON e.image_id=c.image_id AND e.pass_name=c.pass_name AND e.item_id=c.item_id AND e.task_id=c.task_id
	 LEFT JOIN zmf_v2_night_spec s ON s.task_id=c.task_id AND s.item_id=c.item_id AND s.run_id=c.run_id
	 LEFT JOIN zmf_v2_night_run r ON r.run_id=c.run_id AND r.item_id=c.item_id
	 WHERE c.item_id=? AND (i.image_id IS NULL OR e.evidence_id IS NULL OR s.task_id IS NULL OR r.run_id IS NULL
	  OR c.plan_id<>r.plan_id OR c.series_id<>r.series_id OR c.slot_id<>r.slot_id OR c.task_id<>r.task_id
	  OR e.pass_name<>i.pass_name OR e.sha256<>i.sha256 OR e.width<>i.width OR e.height<>i.height
	  OR e.path<>i.path OR e.thumb<>i.thumb
	  OR c.kind<>'candidate' OR c.selected<>0 OR c.human_verdict<>'' OR c.source_batch<>''))`, itemID, itemID, itemID, itemID).Scan(&candidates, &images, &evidence, &invalid); err != nil {
		return err
	}
	if unit == nightrun.QuotaUnitGroup {
		var groupID, groupRun string
		var groupNo int
		if err := tx.QueryRowContext(ctx, `SELECT group_id,run_id,group_no FROM zmf_v2_night_group WHERE item_id=?`, itemID).
			Scan(&groupID, &groupRun, &groupNo); err != nil {
			return fmt.Errorf("missing night result group: %w", err)
		}
		if groupRun != runID || groupNo != 1 {
			return nightRunConflict("night result group identity is invalid")
		}
		var moss, krea, badIdentity int
		if err := tx.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM zmf_v2_night_image WHERE item_id=? AND group_id=? AND group_index=1 AND pass_name='moss_base'),
			(SELECT COUNT(*) FROM zmf_v2_night_image WHERE item_id=? AND group_id=? AND group_index=1 AND pass_name='krea2_refine'),
			(SELECT COUNT(*) FROM zmf_v2_night_candidate WHERE item_id=? AND (group_id<>? OR image_id NOT IN
			  (SELECT image_id FROM zmf_v2_night_image WHERE item_id=? AND group_id=? AND pass_name='krea2_refine')))`,
			itemID, groupID, itemID, groupID, itemID, groupID, itemID, groupID).Scan(&moss, &krea, &badIdentity); err != nil {
			return err
		}
		if candidates != 1 || images != 2 || evidence != 2 || moss != 1 || krea != 1 || badIdentity != 0 || invalid != 0 {
			return nightRunConflict("night result group is incomplete or cross-slot")
		}
	} else if candidates == 0 || candidates > item.Quota || candidates != images || candidates != evidence || invalid != 0 {
		return nightRunConflict("night result graph is incomplete or cross-slot")
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

func (r *NightRunRepository) CandidateCount(ctx context.Context, itemID string) (int, error) {
	if _, err := r.GetItem(ctx, itemID); err != nil {
		return 0, err
	}
	var count int
	if err := r.db.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM zmf_v2_night_candidate WHERE item_id=?`, itemID).Scan(&count); err != nil {
		return 0, nightRunRepositoryError(err)
	}
	return count, nil
}

func (r *NightRunRepository) AppendEvent(ctx context.Context, event nightrun.Event) (nightrun.Event, error) {
	if err := nightRunID(event.PlanID, "event.plan_id"); err != nil {
		return nightrun.Event{}, err
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightrun.Event{}, nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM zmf_v2_night_plan WHERE plan_id=?`, event.PlanID).Scan(&exists); err != nil {
		return nightrun.Event{}, nightRunRepositoryError(err)
	}
	if exists == 0 {
		return nightrun.Event{}, nightRunRepositoryError(sql.ErrNoRows)
	}
	if event.ItemID != "" {
		item, err := scanNightRunItem(tx.QueryRowContext(ctx, `SELECT `+nightRunItemColumns+` FROM zmf_v2_night_item WHERE item_id=?`, event.ItemID))
		if err != nil {
			return nightrun.Event{}, nightRunRepositoryError(err)
		}
		if item.PlanID != event.PlanID || (event.SeriesID != "" && event.SeriesID != item.SeriesID) ||
			(event.SlotID != "" && event.SlotID != item.SlotID) || (event.SpecHash != "" && event.SpecHash != item.SpecHash) ||
			(event.TaskID != "" && event.TaskID != item.TaskID) || (event.RequestID != "" && event.RequestID != item.RequestID) {
			return nightrun.Event{}, nightRunConflict("event identity or slot does not match its item")
		}
	}
	appended, err := r.appendNightRunEvent(ctx, tx, event)
	if err != nil {
		return nightrun.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return nightrun.Event{}, nightRunRepositoryError(err)
	}
	return appended, nil
}

func scanNightRunEvent(row nightRunScanner) (nightrun.Event, error) {
	var event nightrun.Event
	var timestamp string
	var itemID sql.NullString
	if err := row.Scan(&event.Sequence, &timestamp, &event.PlanID, &itemID, &event.SeriesID, &event.SlotID, &event.Stage,
		&event.Status, &event.Attempt, &event.TaskID, &event.RequestID, &event.SpecHash, &event.ErrorCode, &event.Message, &event.DurationMS); err != nil {
		return nightrun.Event{}, err
	}
	event.Timestamp = parseTime(timestamp)
	event.ItemID = itemID.String
	return event, nil
}

const nightRunEventColumns = `sequence,timestamp,plan_id,item_id,series_id,slot_id,stage,status,attempt,task_id,request_id,spec_hash,error_code,message,duration_ms`

func (r *NightRunRepository) Events(ctx context.Context, planID string, after int64, limit int) ([]nightrun.Event, error) {
	var exists int
	if err := r.db.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM zmf_v2_night_plan WHERE plan_id=?`, planID).Scan(&exists); err != nil {
		return nil, nightRunRepositoryError(err)
	}
	if exists == 0 {
		return nil, nightRunRepositoryError(sql.ErrNoRows)
	}
	if after < 0 {
		after = 0
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.db.sql.QueryContext(ctx, `SELECT `+nightRunEventColumns+` FROM zmf_v2_night_event WHERE plan_id=? AND sequence>? ORDER BY sequence LIMIT ?`, planID, after, limit)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer rows.Close()
	events := []nightrun.Event{}
	for rows.Next() {
		event, err := scanNightRunEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, nightRunRepositoryError(err)
	}
	return events, nil
}

func (r *NightRunRepository) AcquireLock(ctx context.Context, lock nightrun.Lock) error {
	if err := nightRunID(lock.Scope, "lock.scope"); err != nil {
		return err
	}
	if err := nightRunID(lock.Owner, "lock.owner"); err != nil {
		return err
	}
	now := time.Now()
	if lock.ExpiresAt.IsZero() || !lock.ExpiresAt.After(now) {
		return nightRunInvalid("lock expiry must be in the future")
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	result, err := r.db.sql.ExecContext(ctx, `INSERT INTO zmf_v2_night_lock(scope,owner,expires_at) VALUES (?,?,?)
	ON CONFLICT(scope) DO UPDATE SET owner=excluded.owner,expires_at=excluded.expires_at
	WHERE zmf_v2_night_lock.owner=excluded.owner OR zmf_v2_night_lock.expires_at<=?`,
		lock.Scope, lock.Owner, lock.ExpiresAt.UnixNano(), now.UnixNano())
	if err != nil {
		return nightRunRepositoryError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if affected != 1 {
		return nightRunConflict("lock is owned by another owner")
	}
	return nil
}

func (r *NightRunRepository) ReleaseLock(ctx context.Context, lock nightrun.Lock) error {
	if err := nightRunID(lock.Scope, "lock.scope"); err != nil {
		return err
	}
	if err := nightRunID(lock.Owner, "lock.owner"); err != nil {
		return err
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	var owner string
	if err := tx.QueryRowContext(ctx, `SELECT owner FROM zmf_v2_night_lock WHERE scope=?`, lock.Scope).Scan(&owner); err != nil {
		return nightRunRepositoryError(err)
	}
	if owner != lock.Owner {
		return nightRunConflict("lock owner does not match")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM zmf_v2_night_lock WHERE scope=? AND owner=?`, lock.Scope, lock.Owner); err != nil {
		return nightRunRepositoryError(err)
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

func (r *NightRunRepository) SaveHeartbeat(ctx context.Context, heartbeat nightrun.Heartbeat) error {
	if err := nightRunID(heartbeat.PlanID, "heartbeat.plan_id"); err != nil {
		return err
	}
	if err := nightRunStatus(heartbeat.Status); err != nil {
		return err
	}
	counts := []int{heartbeat.PlannedCount, heartbeat.CompiledCount, heartbeat.SubmittingCount, heartbeat.SubmittedCount,
		heartbeat.RunningCount, heartbeat.SucceededCount, heartbeat.FailedCount, heartbeat.UnknownCount,
		heartbeat.ActiveSlotCount, heartbeat.QueueDepth}
	for _, count := range counts {
		if count < 0 {
			return nightRunInvalid("heartbeat counts cannot be negative")
		}
	}
	if heartbeat.DiskFreeBytes < 0 || heartbeat.EstimatedRemainingMinutes < 0 {
		return nightRunInvalid("heartbeat metrics cannot be negative")
	}
	at := heartbeat.LastHeartbeatAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	tx, err := r.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM zmf_v2_night_plan WHERE plan_id=?`, heartbeat.PlanID).Scan(&exists); err != nil {
		return nightRunRepositoryError(err)
	}
	if exists == 0 {
		return nightRunRepositoryError(sql.ErrNoRows)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO zmf_v2_night_heartbeat
	(plan_id,status,started_at,last_heartbeat_at,planned_count,compiled_count,submitting_count,submitted_count,running_count,
	 succeeded_count,failed_count,unknown_count,active_slot_count,queue_depth,disk_free_bytes,comfyui_healthy,
	 estimated_remaining_minutes,stale,diagnostic) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(plan_id) DO UPDATE SET status=excluded.status,started_at=excluded.started_at,last_heartbeat_at=excluded.last_heartbeat_at,
	planned_count=excluded.planned_count,compiled_count=excluded.compiled_count,submitting_count=excluded.submitting_count,
	submitted_count=excluded.submitted_count,running_count=excluded.running_count,succeeded_count=excluded.succeeded_count,
	failed_count=excluded.failed_count,unknown_count=excluded.unknown_count,active_slot_count=excluded.active_slot_count,
	queue_depth=excluded.queue_depth,disk_free_bytes=excluded.disk_free_bytes,comfyui_healthy=excluded.comfyui_healthy,
	estimated_remaining_minutes=excluded.estimated_remaining_minutes,stale=excluded.stale,diagnostic=excluded.diagnostic`,
		heartbeat.PlanID, heartbeat.Status, nightRunOptionalText(heartbeat.StartedAt), at.UTC().Format(time.RFC3339Nano),
		heartbeat.PlannedCount, heartbeat.CompiledCount, heartbeat.SubmittingCount, heartbeat.SubmittedCount, heartbeat.RunningCount,
		heartbeat.SucceededCount, heartbeat.FailedCount, heartbeat.UnknownCount, heartbeat.ActiveSlotCount, heartbeat.QueueDepth,
		heartbeat.DiskFreeBytes, boolInt(heartbeat.ComfyUIHealthy), heartbeat.EstimatedRemainingMinutes, boolInt(heartbeat.Stale), heartbeat.Diagnostic)
	if err != nil {
		return nightRunRepositoryError(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE zmf_v2_night_plan SET last_heartbeat_at=? WHERE plan_id=?`,
		at.UTC().Format(time.RFC3339Nano), heartbeat.PlanID); err != nil {
		return nightRunRepositoryError(err)
	}
	if err := tx.Commit(); err != nil {
		return nightRunRepositoryError(err)
	}
	return nil
}

// PlanSummaryReasonCount is one reject reason with its human-reviewed count.
type PlanSummaryReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// PlanSummaryResult aggregates one night plan's generated images and the human,
// krea2_refine-reviewed verdicts. Automatic (non-human) reviews and moss_base
// evidence are deliberately excluded from the reviewed/verdict tallies.
type PlanSummaryResult struct {
	Generated        int                      `json:"generated"`
	Reviewed         int                      `json:"reviewed"`
	Selected         int                      `json:"selected"`
	Backup           int                      `json:"backup"`
	Rejected         int                      `json:"rejected"`
	TopRejectReasons []PlanSummaryReasonCount `json:"top_reject_reasons"`
}

// PlanSummary aggregates one plan's generated images and human krea2_refine
// review verdicts. The reviewed/verdict counters only count candidates whose
// latest review history was written by a human reviewer and whose evidence
// pass is krea2_refine.
func (r *NightRunRepository) PlanSummary(ctx context.Context, planID string) (*PlanSummaryResult, error) {
	out := &PlanSummaryResult{TopRejectReasons: []PlanSummaryReasonCount{}}
	err := r.db.sql.QueryRowContext(ctx, `SELECT COUNT(DISTINCT im.image_id)
	FROM zmf_v2_night_image im JOIN zmf_v2_night_item i ON i.item_id=im.item_id
	WHERE i.plan_id=? AND im.pass_name='krea2_refine'`, planID).Scan(&out.Generated)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	rows, err := r.db.sql.QueryContext(ctx, `SELECT c.verdict, c.reject_reasons_json,
	 EXISTS(SELECT 1 FROM zmf_review_history h WHERE h.candidate_id=c.candidate_id AND h.reviewer_type='human_request') AS human,
	 EXISTS(SELECT 1 FROM zmf_evidence e WHERE e.image_id=c.image_id AND e.pass='krea2_refine') AS refine
	FROM zmf_slot_candidate c
	JOIN zmf_shot_slot k ON k.slot_id=c.slot_id
	JOIN zmf_v2_night_item i ON i.series_id=k.series_id AND i.slot_id=k.slot_id
	WHERE i.plan_id=?`, planID)
	if err != nil {
		return nil, nightRunRepositoryError(err)
	}
	defer rows.Close()
	reasonCounts := map[string]int{}
	for rows.Next() {
		var verdict, reasonsJSON string
		var human, refine int
		if err := rows.Scan(&verdict, &reasonsJSON, &human, &refine); err != nil {
			return nil, nightRunRepositoryError(err)
		}
		if human == 0 || refine == 0 {
			continue
		}
		out.Reviewed++
		switch verdict {
		case "selected":
			out.Selected++
		case "backup":
			out.Backup++
		case "rejected":
			out.Rejected++
		}
		if verdict == "rejected" {
			var reasons []string
			if err := json.Unmarshal([]byte(reasonsJSON), &reasons); err != nil {
				reasons = nil
			}
			for _, reason := range reasons {
				if reason = strings.TrimSpace(reason); reason != "" {
					reasonCounts[reason]++
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nightRunRepositoryError(err)
	}
	type reasonPair struct {
		reason string
		count  int
	}
	pairs := make([]reasonPair, 0, len(reasonCounts))
	for reason, count := range reasonCounts {
		pairs = append(pairs, reasonPair{reason, count})
	}
	sort.Slice(pairs, func(a, b int) bool {
		if pairs[a].count != pairs[b].count {
			return pairs[a].count > pairs[b].count
		}
		return pairs[a].reason < pairs[b].reason
	})
	for i, pair := range pairs {
		if i >= 3 {
			break
		}
		out.TopRejectReasons = append(out.TopRejectReasons, PlanSummaryReasonCount{Reason: pair.reason, Count: pair.count})
	}
	return out, nil
}

// NightPlanStatusForSeries reports the night plan status bound to a series, if
// any. The bool is false when no plan references the series yet.
func (r *NightRunRepository) NightPlanStatusForSeries(ctx context.Context, seriesID string) (string, bool, error) {
	var status string
	err := r.db.sql.QueryRowContext(ctx, `SELECT p.status FROM zmf_v2_night_plan p
	JOIN zmf_v2_night_item i ON i.plan_id=p.plan_id WHERE i.series_id=? LIMIT 1`, seriesID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, nightRunRepositoryError(err)
	}
	return status, true, nil
}
