// Package nightrun implements the frozen-plan, crash-safe ZMF night runner.
// It deliberately knows nothing about SQLite or ComfyUI: persistence and remote
// generation are supplied through Repository and Executor implementations.
package nightrun

import (
	"context"
	"time"
)

// State is the durable item state machine. Unknown is never retried automatically.
type State string

const (
	Planned    State = "planned"
	Compiled   State = "compiled"
	Submitting State = "submitting"
	Submitted  State = "submitted"
	Running    State = "running"
	Succeeded  State = "succeeded"
	Failed     State = "failed"
	Unknown    State = "unknown"
)

func (s State) Valid() bool {
	switch s {
	case Planned, Compiled, Submitting, Submitted, Running, Succeeded, Failed, Unknown:
		return true
	default:
		return false
	}
}

func (s State) Terminal() bool { return s == Succeeded || s == Failed }

// CanTransition describes the task-book state machine. Submitting self-updates
// are permitted only to durably count a known 409 attempt before sleeping.
func CanTransition(from, to State) bool {
	if from == to {
		return from == Submitting
	}
	switch from {
	case Planned:
		return to == Compiled || to == Failed
	case Compiled:
		// Retry/recovery with an existing task ID continues by querying that
		// task; it must never issue another POST.
		return to == Submitting || to == Submitted || to == Failed
	case Submitting:
		// Failed is used only after a confirmed rejection/exhausted 409.
		// Transport uncertainty always goes to Unknown instead.
		return to == Submitted || to == Failed || to == Unknown
	case Submitted:
		return to == Running || to == Failed
	case Running:
		return to == Succeeded || to == Failed
	case Unknown:
		return to == Submitted || to == Running || to == Succeeded || to == Failed
	case Failed:
		return to == Compiled
	default:
		return false
	}
}

type PlanStatus string

const (
	PlanPlanned   PlanStatus = "planned"
	PlanFrozen    PlanStatus = "frozen"
	PlanRunning   PlanStatus = "running"
	PlanPaused    PlanStatus = "paused"
	PlanCompleted PlanStatus = "completed"
	PlanFailed    PlanStatus = "failed"
)

// QuotaUnit is persisted on the plan so historical image-based plans retain
// their original settlement semantics.
type QuotaUnit string

const (
	QuotaUnitImage  QuotaUnit = "image"
	QuotaUnitGroup  QuotaUnit = "group"
	MOSSBasePass              = "moss_base"
	Krea2RefinePass           = "krea2_refine"
)

func (u QuotaUnit) Valid() bool { return u == QuotaUnitImage || u == QuotaUnitGroup }

// GenerateRequest mirrors the local /api/zmf/generate request. One plan item
// always submits exactly one item, so a remote batch can never be created by a
// repeated start. Sensitive transport headers are not part of this structure.
type GenerateRequest struct {
	Spec             map[string]any   `json:"spec,omitempty"`
	Catalog          map[string]any   `json:"catalog,omitempty"`
	ModelProfileHash string           `json:"modelProfileHash,omitempty"`
	OutputMode       string           `json:"outputMode,omitempty"`
	Denied           []string         `json:"denied,omitempty"`
	Mode             string           `json:"mode,omitempty"`
	Title            string           `json:"title,omitempty"`
	ModelRef         string           `json:"modelRef,omitempty"`
	Resolution       string           `json:"resolution,omitempty"`
	Quality          string           `json:"quality,omitempty"`
	Refs             []string         `json:"refs,omitempty"`
	Items            []map[string]any `json:"items"`
	Seed             int64            `json:"seed"`
	ComfyURL         string           `json:"comfyUrl,omitempty"`
	DirectPrompt     bool             `json:"directPrompt,omitempty"`
	Prompt           string           `json:"prompt,omitempty"`
}

type ItemInput struct {
	ID              string          `json:"id,omitempty"`
	SeriesID        string          `json:"series_id"`
	SlotID          string          `json:"slot_id"`
	DecisionID      string          `json:"decision_id"`
	Quota           int             `json:"quota"`
	Seed            int64           `json:"seed"`
	SpecHash        string          `json:"spec_hash"`
	GenerateRequest GenerateRequest `json:"generate_request"`
}

type Plan struct {
	ID              string     `json:"id"`
	Revision        int64      `json:"revision"`
	Status          PlanStatus `json:"status"`
	Budget          int        `json:"budget"`
	QuotaUnit       QuotaUnit  `json:"quota_unit"`
	WorkflowSHA256  string     `json:"workflow_sha256,omitempty"`
	OutputDir       string     `json:"output_dir,omitempty"`
	Items           []Item     `json:"items"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	FrozenAt        *time.Time `json:"frozen_at,omitempty"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	PauseReason     string     `json:"pause_reason,omitempty"`
	LastProgressAt  time.Time  `json:"last_progress_at"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
}

type Item struct {
	ID              string          `json:"id"`
	PlanID          string          `json:"plan_id"`
	Version         int64           `json:"version"`
	SeriesID        string          `json:"series_id"`
	SlotID          string          `json:"slot_id"`
	DecisionID      string          `json:"decision_id"`
	Quota           int             `json:"quota"`
	Seed            int64           `json:"seed"`
	SpecHash        string          `json:"spec_hash"`
	GenerateRequest GenerateRequest `json:"generate_request"`
	State           State           `json:"state"`
	RequestID       string          `json:"request_id,omitempty"`
	TaskID          string          `json:"task_id,omitempty"`
	SubmitAttempts  int             `json:"submit_attempts"`
	ConflictRetries int             `json:"conflict_retries"`
	ErrorCode       string          `json:"error_code,omitempty"`
	Message         string          `json:"message,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type CreatePlanRequest struct {
	ID             string      `json:"id,omitempty"`
	Budget         int         `json:"budget,omitempty"`
	QuotaUnit      QuotaUnit   `json:"quota_unit,omitempty"`
	WorkflowSHA256 string      `json:"workflow_sha256,omitempty"`
	OutputDir      string      `json:"output_dir,omitempty"`
	Items          []ItemInput `json:"items"`
}

type PlanPatch struct {
	Budget         *int        `json:"budget,omitempty"`
	WorkflowSHA256 *string     `json:"workflow_sha256,omitempty"`
	OutputDir      *string     `json:"output_dir,omitempty"`
	Items          []ItemInput `json:"items,omitempty"`
}

type RetryRequest struct {
	Reason string `json:"reason"`
}

type Event struct {
	Sequence   int64     `json:"sequence,omitempty"`
	Timestamp  time.Time `json:"ts"`
	PlanID     string    `json:"plan_id"`
	ItemID     string    `json:"item_id,omitempty"`
	SeriesID   string    `json:"series_id,omitempty"`
	SlotID     string    `json:"slot_id,omitempty"`
	Stage      string    `json:"stage"`
	Status     string    `json:"status"`
	Attempt    int       `json:"attempt,omitempty"`
	TaskID     string    `json:"task_id,omitempty"`
	RequestID  string    `json:"request_id,omitempty"`
	SpecHash   string    `json:"spec_hash,omitempty"`
	ErrorCode  string    `json:"error_code,omitempty"`
	Message    string    `json:"message,omitempty"`
	DurationMS int64     `json:"duration_ms,omitempty"`
}

type Lock struct {
	Scope     string    `json:"scope"`
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Result contains only references produced by the local generation pipeline.
// There is intentionally no Selected/Verdict/BatchID field: a night run cannot
// make a human selection or mutate the immutable 20261129 ledger.
type Result struct {
	RunID      string `json:"run_id"`
	ImageID    string `json:"image_id"`
	SpecTaskID string `json:"spec_task_id"`
	Pass       string `json:"pass,omitempty"`
	GroupIndex int    `json:"group_index,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Path       string `json:"path,omitempty"`
	Thumb      string `json:"thumb,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

type CompleteItemRequest struct {
	ItemID          string   `json:"item_id"`
	ExpectedVersion int64    `json:"expected_version"`
	TaskID          string   `json:"task_id"`
	Results         []Result `json:"results"`
	Event           Event    `json:"event"`
}

type Heartbeat struct {
	PlanID                    string     `json:"plan_id"`
	Status                    PlanStatus `json:"status"`
	StartedAt                 *time.Time `json:"started_at,omitempty"`
	LastHeartbeatAt           time.Time  `json:"last_heartbeat_at"`
	PlannedCount              int        `json:"planned_count"`
	CompiledCount             int        `json:"compiled_count"`
	SubmittingCount           int        `json:"submitting_count"`
	SubmittedCount            int        `json:"submitted_count"`
	RunningCount              int        `json:"running_count"`
	SucceededCount            int        `json:"succeeded_count"`
	FailedCount               int        `json:"failed_count"`
	UnknownCount              int        `json:"unknown_count"`
	ActiveSlotCount           int        `json:"active_slot_count"`
	QueueDepth                int        `json:"queue_depth"`
	DiskFreeBytes             int64      `json:"disk_free_bytes"`
	ComfyUIHealthy            bool       `json:"comfyui_healthy"`
	EstimatedRemainingMinutes float64    `json:"estimated_remaining_minutes"`
	Stale                     bool       `json:"stale"`
	Diagnostic                string     `json:"diagnostic,omitempty"`
}

type StartResult struct {
	Plan           Plan `json:"plan"`
	AlreadyStarted bool `json:"already_started"`
}

// Repository is the only allowed destination for night-run state and result
// writes. Implementations must provide compare-and-swap semantics, durable
// transactions, busy_timeout, and immutable frozen plans. SavePlan changes plan
// metadata only; items are changed exclusively through SaveItem/CompleteItem.
type Repository interface {
	CreatePlan(ctx context.Context, plan Plan) error
	GetPlan(ctx context.Context, planID string) (Plan, error)
	ListPlans(ctx context.Context) ([]Plan, error)
	SavePlan(ctx context.Context, plan Plan, expectedRevision int64) error
	GetItem(ctx context.Context, itemID string) (Item, error)
	SaveItem(ctx context.Context, item Item, expectedVersion int64) error
	// CompleteItem atomically verifies item/task identity, writes run, image,
	// spec, evidence and candidate records, and only then marks the item succeeded.
	// It must reject cross-slot writes, human selected writes and 20261129 writes.
	CompleteItem(ctx context.Context, request CompleteItemRequest) error
	CheckResult(ctx context.Context, itemID string) error
	CandidateCount(ctx context.Context, itemID string) (int, error)
	AppendEvent(ctx context.Context, event Event) (Event, error)
	Events(ctx context.Context, planID string, after int64, limit int) ([]Event, error)
	AcquireLock(ctx context.Context, lock Lock) error
	ReleaseLock(ctx context.Context, lock Lock) error
	SaveHeartbeat(ctx context.Context, heartbeat Heartbeat) error
}

// Executor submits only through the local generation API. Query is by remote
// task ID; Reconcile is the only operation permitted for an unknown item.
type Executor interface {
	Submit(ctx context.Context, request SubmitRequest) (SubmitResult, error)
	Query(ctx context.Context, taskID string) (Observation, error)
	Reconcile(ctx context.Context, requestID, taskID string) (Observation, error)
}

type SubmitRequest struct {
	RequestID string
	TaskID    string
	Seed      int64
	Generate  GenerateRequest
}

type SubmitResult struct {
	TaskID string
	RunID  string
}

type Observation struct {
	TaskID    string
	RunID     string
	State     State
	ErrorCode string
	Message   string
	Results   []Result
}

// HealthChecker is optional. Implementations must inspect the local API and
// frozen workflow binding, never call ComfyUI directly.
type HealthChecker interface {
	Healthy(ctx context.Context, plan Plan) (bool, error)
}

type QueueDepthReader interface {
	QueueDepth(ctx context.Context) (int, error)
}
