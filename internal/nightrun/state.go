package nightrun

// P5 durable state: the zmf_run_tasks / zmf_run_events tables and the serial
// run state machine. This file is additive to the P0 preflight files and never
// imports internal/zmf/director; the frozen snapshot is read through the
// TaskSource interface so tests can supply it without a database or cloud.
//
// The run state is written only to these two tables. frozen_plan.json is
// immutable and is never opened for writing by this package.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// TaskStatus is the P5 serial-run state machine. It is deliberately separate
// from State (P0's item state machine) so the two lifecycles cannot be mixed.
type TaskStatus string

const (
	TaskQueued     TaskStatus = "queued"
	TaskSubmitting TaskStatus = "submitting"
	TaskAccepted   TaskStatus = "accepted"
	TaskRunning    TaskStatus = "running"
	TaskDone       TaskStatus = "done"
	TaskFailed     TaskStatus = "failed"
	TaskUnknown    TaskStatus = "unknown"
	TaskSkipped    TaskStatus = "skipped"
)

func (s TaskStatus) Valid() bool {
	switch s {
	case TaskQueued, TaskSubmitting, TaskAccepted, TaskRunning, TaskDone, TaskFailed, TaskUnknown, TaskSkipped:
		return true
	default:
		return false
	}
}

// Terminal reports whether no further automatic action is allowed. Unknown is
// NOT terminal: it can still be settled by a read-only reconcile, but it can
// never be resubmitted.
func (s TaskStatus) Terminal() bool {
	return s == TaskDone || s == TaskFailed || s == TaskSkipped
}

// taskTransitions is the only legal transition set. Anything absent is an
// error. done -> skipped exists solely for LoadTasks adoption on resume; it
// never happens inside a live run.
var taskTransitions = map[TaskStatus][]TaskStatus{
	TaskQueued:     {TaskSubmitting, TaskSkipped},
	TaskSubmitting: {TaskAccepted, TaskFailed, TaskUnknown},
	TaskAccepted:   {TaskRunning, TaskDone, TaskFailed, TaskUnknown},
	TaskRunning:    {TaskDone, TaskFailed, TaskUnknown},
	TaskUnknown:    {TaskAccepted, TaskRunning, TaskDone, TaskFailed},
	TaskDone:       {TaskSkipped},
	TaskFailed:     nil,
	TaskSkipped:    nil,
}

// CanTransitionTask reports whether from -> to is legal.
func CanTransitionTask(from, to TaskStatus) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	for _, candidate := range taskTransitions[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

// TransitionTask applies a transition in memory. The durable path is
// RunStore.UpdateStatus, which performs the same check inside a transaction.
func TransitionTask(task *RunTask, to TaskStatus, now time.Time) error {
	if task == nil {
		return Invalid("TASK_NOT_FOUND", "任务不存在")
	}
	if !CanTransitionTask(task.Status, to) {
		return Invalid("TASK_ILLEGAL_TRANSITION", fmt.Sprintf("非法状态转换 %s -> %s", task.Status, to))
	}
	now = now.UTC()
	if to == TaskSubmitting && task.StartedAt == nil {
		started := now
		task.StartedAt = &started
	}
	if to.Terminal() {
		finished := now
		task.FinishedAt = &finished
		if task.StartedAt != nil {
			task.DurationMS = finished.Sub(*task.StartedAt).Milliseconds()
		}
	}
	task.Status = to
	return nil
}

// IdemKey is the only idempotency key: {job_id}#s{seed}.
func IdemKey(jobID string, seed int64) string {
	return fmt.Sprintf("%s#s%d", jobID, seed)
}

// RunTask is one row of zmf_run_tasks.
type RunTask struct {
	IdemKey      string     `json:"idem_key"`
	PlanID       string     `json:"plan_id"`
	JobID        string     `json:"job_id"`
	Seed         int64      `json:"seed"`
	RenderLine   string     `json:"render_line"`
	NegativeFull string     `json:"negative_full"`
	Status       TaskStatus `json:"status"`
	PromptID     string     `json:"prompt_id,omitempty"`
	OutputPath   string     `json:"output_path,omitempty"`
	ErrorReason  string     `json:"error_reason,omitempty"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	DurationMS   int64      `json:"duration_ms,omitempty"`
}

// TaskSpec is one compiled, frozen task line. P5 consumes the compiled form;
// compilation (P4) happens before LoadTasks.
type TaskSpec struct {
	JobID        string `json:"job_id"`
	Seed         int64  `json:"seed"`
	RenderLine   string `json:"render_line"`
	NegativeFull string `json:"negative_full"`
}

// FrozenTasks is the compiled task manifest derived from the frozen plan.
type FrozenTasks struct {
	PlanID string     `json:"plan_id"`
	Tasks  []TaskSpec `json:"tasks"`
}

// TaskSource supplies the frozen task manifest. Implementations must be
// read-only; LoadTasks never writes back to the source.
type TaskSource interface {
	LoadTasks(ctx context.Context, planID string) (FrozenTasks, error)
}

// FrozenTasksFile reads a compiled task manifest from disk.
type FrozenTasksFile struct {
	Path string
}

func (f FrozenTasksFile) LoadTasks(ctx context.Context, planID string) (FrozenTasks, error) {
	_ = ctx
	if strings.TrimSpace(f.Path) == "" {
		return FrozenTasks{}, Invalid("SNAPSHOT_UNAVAILABLE", "冻结任务清单路径为空")
	}
	raw, err := os.ReadFile(f.Path)
	if err != nil {
		return FrozenTasks{}, fmt.Errorf("读取冻结任务清单失败: %w", err)
	}
	var payload FrozenTasks
	if err := json.Unmarshal(raw, &payload); err != nil {
		return FrozenTasks{}, fmt.Errorf("解析冻结任务清单失败: %w", err)
	}
	if payload.PlanID != "" && payload.PlanID != planID {
		return FrozenTasks{}, Invalid("SNAPSHOT_PLAN_MISMATCH", "冻结任务清单不属于该计划")
	}
	return payload, nil
}

const runTasksSchema = `CREATE TABLE IF NOT EXISTS zmf_run_tasks (
  idem_key TEXT PRIMARY KEY,
  plan_id TEXT NOT NULL,
  job_id TEXT NOT NULL,
  seed INTEGER NOT NULL,
  render_line TEXT NOT NULL,
  negative_full TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'queued'
    CHECK(status IN ('queued','submitting','accepted','running','done','failed','unknown','skipped')),
  prompt_id TEXT,
  output_path TEXT,
  error_reason TEXT,
  started_at DATETIME,
  finished_at DATETIME,
  duration_ms INTEGER
)`

const runEventsSchema = `CREATE TABLE IF NOT EXISTS zmf_run_events (
  id INTEGER PRIMARY KEY,
  idem_key TEXT,
  event_type TEXT NOT NULL,
  detail TEXT,
  created_at DATETIME NOT NULL
)`

// RunStore owns the two P5 tables.
type RunStore struct {
	db  *sql.DB
	now func() time.Time
}

// OpenRunStore opens (creating if needed) the P5 tables at path.
func OpenRunStore(path string, now func() time.Time) (*RunStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, Invalid("INVALID_INPUT", "夜跑数据库路径不能为空")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开夜跑数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		db.Close()
		return nil, fmt.Errorf("设置 busy_timeout 失败: %w", err)
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	store := &RunStore{db: db, now: now}
	if err := store.EnsureSchema(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

// EnsureSchema creates both tables idempotently.
func (s *RunStore) EnsureSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return Invalid("STORE_UNAVAILABLE", "夜跑数据库未打开")
	}
	for _, ddl := range []string{runTasksSchema, runEventsSchema} {
		if _, err := s.db.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("创建夜跑表失败: %w", err)
		}
	}
	return nil
}

func (s *RunStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(raw sql.NullString) *time.Time {
	if !raw.Valid || raw.String == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw.String)
	if err != nil {
		return nil
	}
	return &parsed
}

// SaveTask inserts one task. An existing idem_key is left untouched so a
// resumed run cannot silently rewrite frozen render lines.
func (s *RunStore) SaveTask(ctx context.Context, task RunTask) error {
	if strings.TrimSpace(task.IdemKey) == "" {
		return Invalid("INVALID_INPUT", "idem_key 不能为空")
	}
	if !task.Status.Valid() {
		return Invalid("INVALID_INPUT", "任务状态无效")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO zmf_run_tasks
(idem_key, plan_id, job_id, seed, render_line, negative_full, status, prompt_id, output_path,
 error_reason, started_at, finished_at, duration_ms)
VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
ON CONFLICT(idem_key) DO NOTHING`,
		task.IdemKey, task.PlanID, task.JobID, task.Seed, task.RenderLine, task.NegativeFull,
		string(task.Status), task.PromptID, task.OutputPath, task.ErrorReason,
		nullableTime(task.StartedAt), nullableTime(task.FinishedAt), nullableDuration(task.DurationMS))
	if err != nil {
		return fmt.Errorf("写入夜跑任务失败: %w", err)
	}
	return nil
}

func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func nullableDuration(ms int64) any {
	if ms <= 0 {
		return nil
	}
	return ms
}

// TaskPatch carries optional columns for one status update. Nil fields are
// preserved.
type TaskPatch struct {
	PromptID    *string
	OutputPath  *string
	ErrorReason *string
}

// UpdateStatus validates the transition against the stored row and applies it
// atomically. An illegal transition returns an error and writes nothing.
func (s *RunStore) UpdateStatus(ctx context.Context, idemKey string, to TaskStatus, patch TaskPatch) error {
	if strings.TrimSpace(idemKey) == "" {
		return Invalid("INVALID_INPUT", "idem_key 不能为空")
	}
	if !to.Valid() {
		return Invalid("INVALID_INPUT", "任务状态无效")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("更新夜跑状态失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var current string
	var startedRaw sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT status, started_at FROM zmf_run_tasks WHERE idem_key = ?`, idemKey).
		Scan(&current, &startedRaw)
	if err == sql.ErrNoRows {
		return Invalid("TASK_NOT_FOUND", "任务不存在")
	}
	if err != nil {
		return fmt.Errorf("读取夜跑任务失败: %w", err)
	}
	from := TaskStatus(current)
	if !CanTransitionTask(from, to) {
		return Invalid("TASK_ILLEGAL_TRANSITION", fmt.Sprintf("非法状态转换 %s -> %s", from, to))
	}

	now := s.now().UTC()
	started := parseTime(startedRaw)
	startedValue := nullableTime(started)
	if to == TaskSubmitting && started == nil {
		started = &now
		startedValue = formatTime(now)
	}
	var finishedValue any
	var durationValue any
	if to.Terminal() {
		finishedValue = formatTime(now)
		if started != nil {
			durationValue = now.Sub(*started).Milliseconds()
		}
	}

	_, err = tx.ExecContext(ctx, `UPDATE zmf_run_tasks SET
status = ?,
prompt_id = COALESCE(?, prompt_id),
output_path = COALESCE(?, output_path),
error_reason = COALESCE(?, error_reason),
started_at = ?,
finished_at = COALESCE(?, finished_at),
duration_ms = COALESCE(?, duration_ms)
WHERE idem_key = ?`,
		string(to), patch.PromptID, patch.OutputPath, patch.ErrorReason,
		startedValue, finishedValue, durationValue, idemKey)
	if err != nil {
		return fmt.Errorf("更新夜跑状态失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("更新夜跑状态失败: %w", err)
	}
	return nil
}

// GetTask returns one task by idem_key.
func (s *RunStore) GetTask(ctx context.Context, idemKey string) (RunTask, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM zmf_run_tasks WHERE idem_key = ?`, idemKey)
	task, err := scanTask(row)
	if err == sql.ErrNoRows {
		return RunTask{}, false, nil
	}
	if err != nil {
		return RunTask{}, false, fmt.Errorf("读取夜跑任务失败: %w", err)
	}
	return task, true, nil
}

const taskColumns = `idem_key, plan_id, job_id, seed, render_line, negative_full, status,
COALESCE(prompt_id, ''), COALESCE(output_path, ''), COALESCE(error_reason, ''),
started_at, finished_at, COALESCE(duration_ms, 0)`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(row rowScanner) (RunTask, error) {
	var task RunTask
	var status string
	var started, finished sql.NullString
	if err := row.Scan(&task.IdemKey, &task.PlanID, &task.JobID, &task.Seed, &task.RenderLine,
		&task.NegativeFull, &status, &task.PromptID, &task.OutputPath, &task.ErrorReason,
		&started, &finished, &task.DurationMS); err != nil {
		return RunTask{}, err
	}
	task.Status = TaskStatus(status)
	task.StartedAt = parseTime(started)
	task.FinishedAt = parseTime(finished)
	return task, nil
}

// Tasks returns every task of one plan in insertion order.
func (s *RunStore) Tasks(ctx context.Context, planID string) ([]RunTask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM zmf_run_tasks WHERE plan_id = ? ORDER BY rowid ASC`, planID)
	if err != nil {
		return nil, fmt.Errorf("读取夜跑任务失败: %w", err)
	}
	defer rows.Close()
	var out []RunTask
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("读取夜跑任务失败: %w", err)
		}
		out = append(out, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取夜跑任务失败: %w", err)
	}
	return out, nil
}

// LoadSummary counts what LoadTasks did.
type LoadSummary struct {
	Added     int `json:"added"`
	Existing  int `json:"existing"`
	Adopted   int `json:"adopted"`
	Recovered int `json:"recovered"`
}

// LoadTasks fills zmf_run_tasks from the frozen manifest. Rules:
//   - a stored done task is adopted as skipped (its artifact already exists);
//   - a task caught in submitting/accepted/running by a crash becomes unknown,
//     because its remote outcome is not known and must never be resubmitted;
//   - every other stored task is preserved so resume only runs unfinished work.
func (s *RunStore) LoadTasks(ctx context.Context, planID string, source TaskSource) (LoadSummary, error) {
	if err := validateID(planID, "plan_id"); err != nil {
		return LoadSummary{}, err
	}
	if source == nil {
		return LoadSummary{}, Invalid("SNAPSHOT_UNAVAILABLE", "冻结任务清单未配置")
	}
	snapshot, err := source.LoadTasks(ctx, planID)
	if err != nil {
		return LoadSummary{}, err
	}
	if snapshot.PlanID != "" && snapshot.PlanID != planID {
		return LoadSummary{}, Invalid("SNAPSHOT_PLAN_MISMATCH", "冻结任务清单不属于该计划")
	}

	existing, err := s.Tasks(ctx, planID)
	if err != nil {
		return LoadSummary{}, err
	}
	stored := make(map[string]RunTask, len(existing))
	for _, task := range existing {
		stored[task.IdemKey] = task
	}

	var summary LoadSummary
	for _, spec := range snapshot.Tasks {
		if strings.TrimSpace(spec.JobID) == "" {
			return LoadSummary{}, Invalid("INVALID_INPUT", "任务 job_id 不能为空")
		}
		key := IdemKey(spec.JobID, spec.Seed)
		if task, ok := stored[key]; ok {
			switch task.Status {
			case TaskDone:
				if err := s.UpdateStatus(ctx, key, TaskSkipped, TaskPatch{}); err != nil {
					return LoadSummary{}, err
				}
				summary.Adopted++
			case TaskSubmitting, TaskAccepted, TaskRunning:
				if err := s.UpdateStatus(ctx, key, TaskUnknown, TaskPatch{}); err != nil {
					return LoadSummary{}, err
				}
				summary.Recovered++
			default:
				summary.Existing++
			}
			continue
		}
		task := RunTask{
			IdemKey:      key,
			PlanID:       planID,
			JobID:        spec.JobID,
			Seed:         spec.Seed,
			RenderLine:   spec.RenderLine,
			NegativeFull: spec.NegativeFull,
			Status:       TaskQueued,
		}
		if err := s.SaveTask(ctx, task); err != nil {
			return LoadSummary{}, err
		}
		summary.Added++
	}
	return summary, nil
}

// RunEvent is one row of zmf_run_events. There is no plan_id column in the
// schema, so Detail carries a JSON object including plan_id when relevant.
type RunEvent struct {
	ID        int64     `json:"id"`
	IdemKey   string    `json:"idem_key,omitempty"`
	EventType string    `json:"event_type"`
	Detail    string    `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// AppendEvent writes one event row.
func (s *RunStore) AppendEvent(ctx context.Context, event RunEvent) error {
	if strings.TrimSpace(event.EventType) == "" {
		return Invalid("INVALID_INPUT", "事件类型不能为空")
	}
	created := event.CreatedAt
	if created.IsZero() {
		created = s.now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO zmf_run_events (idem_key, event_type, detail, created_at)
VALUES (NULLIF(?, ''), ?, NULLIF(?, ''), ?)`,
		event.IdemKey, event.EventType, event.Detail, formatTime(created))
	if err != nil {
		return fmt.Errorf("写入夜跑事件失败: %w", err)
	}
	return nil
}

// Events returns the newest limit events for one plan (0 means all). Filtering
// is done in memory because the schema has no plan_id column.
func (s *RunStore) Events(ctx context.Context, planID string, limit int) ([]RunEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(idem_key, ''), event_type,
COALESCE(detail, ''), created_at FROM zmf_run_events ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取夜跑事件失败: %w", err)
	}
	defer rows.Close()
	var out []RunEvent
	for rows.Next() {
		var event RunEvent
		var created string
		if err := rows.Scan(&event.ID, &event.IdemKey, &event.EventType, &event.Detail, &created); err != nil {
			return nil, fmt.Errorf("读取夜跑事件失败: %w", err)
		}
		event.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		if planID != "" && !strings.Contains(event.Detail, planID) {
			continue
		}
		out = append(out, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取夜跑事件失败: %w", err)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}
