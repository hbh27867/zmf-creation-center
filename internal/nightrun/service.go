package nightrun

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Context             context.Context
	Now                 func() time.Time
	NewID               func(prefix string) string
	Sleep               func(context.Context, time.Duration) error
	PollInterval        time.Duration
	WatchdogInterval    time.Duration
	StaleAfter          time.Duration
	LockTTL             time.Duration
	HealthProbeInterval time.Duration
	HealthProbeAttempts int
	MinDiskFree         int64
	DisableDiskCheck    bool
	OutputDir           string
	ReportDir           string
	DisableWatchdog     bool
	EventWriter         func(Event) error
	OnLogError          func(error)
	Health              HealthChecker
	Controller          *Controller
	QueueSource         QueueSource
}

type Service struct {
	repo     Repository
	executor Executor
	cfg      Config
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	running  map[string]bool
	locks    map[string][]Lock
	wg       sync.WaitGroup
}

func New(repo Repository, executor Executor, config Config) (*Service, error) {
	if repo == nil || executor == nil {
		return nil, Invalid("MISSING_ADAPTER", "Repository 和 Executor 不能为空")
	}
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	if config.NewID == nil {
		config.NewID = newID
	}
	if config.Sleep == nil {
		config.Sleep = sleepContext
	}
	if config.PollInterval <= 0 {
		config.PollInterval = 2 * time.Second
	}
	if config.WatchdogInterval <= 0 {
		config.WatchdogInterval = 60 * time.Second
	}
	if config.StaleAfter <= 0 {
		config.StaleAfter = 15 * time.Minute
	}
	if config.LockTTL <= 0 {
		config.LockTTL = 24 * time.Hour
	}
	if config.HealthProbeInterval <= 0 {
		config.HealthProbeInterval = 30 * time.Second
	}
	if config.HealthProbeAttempts <= 0 {
		config.HealthProbeAttempts = 3
	}
	if config.MinDiskFree == 0 && !config.DisableDiskCheck {
		config.MinDiskFree = MinDiskFree
	}
	parent := config.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	if config.Controller == nil && config.OutputDir != "" {
		controllerConfig := ControllerConfig{Dir: filepath.Join(config.OutputDir, "controller"), LogPath: filepath.Join(config.OutputDir, "nightrun.log")}
		if reader, ok := repo.(interface {
			ListActiveLocks(context.Context) ([]Lock, error)
		}); ok {
			controllerConfig.ListLocks = reader.ListActiveLocks
		}
		config.Controller = NewController(controllerConfig)
	}
	return &Service{repo: repo, executor: executor, cfg: config, ctx: ctx, cancel: cancel, running: map[string]bool{}, locks: map[string][]Lock{}}, nil
}

func (s *Service) Controller() *Controller { return s.cfg.Controller }

// StartWithConfirm is the external mutation gate. The legacy Start method stays
// available to internal callers; HTTP callers must use this explicit gate.
func (s *Service) StartWithConfirm(ctx context.Context, planID string, confirm bool) (StartResult, error) {
	if !confirm {
		return StartResult{}, Invalid("CONFIRM_REQUIRED", "开始夜跑必须显式 confirm=true")
	}
	return s.Start(ctx, planID)
}

// RequireH3Confirm guards the shared H3 submission boundary without importing
// the paid client or issuing any request.
func RequireH3Confirm(confirm bool) error {
	if !confirm {
		return Invalid("CONFIRM_REQUIRED", "提交 H3 必须显式 confirm=true")
	}
	return nil
}

func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

func (s *Service) Wait() { s.wg.Wait() }

func expandGroupInputs(inputs []ItemInput) []ItemInput {
	expanded := make([]ItemInput, 0, len(inputs))
	for _, input := range inputs {
		for group := 1; group <= input.Quota; group++ {
			item := input
			item.Quota = 1
			item.Seed += int64(group - 1)
			item.GenerateRequest.Seed = item.Seed
			if input.Quota > 1 {
				suffix := fmt.Sprintf(":g%03d", group)
				item.DecisionID += suffix
				if item.ID != "" {
					item.ID += suffix
				}
			}
			expanded = append(expanded, item)
		}
	}
	return expanded
}

func (s *Service) CreatePlan(ctx context.Context, request CreatePlanRequest) (Plan, error) {
	if err := validatePlanInput(request); err != nil {
		return Plan{}, err
	}
	now := s.cfg.Now().UTC()
	id := strings.TrimSpace(request.ID)
	if id == "" {
		id = s.cfg.NewID("nightplan")
	}
	if err := validateID(id, "id"); err != nil {
		return Plan{}, err
	}
	budget := request.Budget
	if budget == 0 {
		budget = DefaultBudget
	}
	unit := request.QuotaUnit
	if unit == "" {
		unit = QuotaUnitImage
	}
	inputs := request.Items
	if unit == QuotaUnitGroup {
		inputs = expandGroupInputs(inputs)
	}
	plan := Plan{
		ID: id, Revision: 1, Status: PlanPlanned, Budget: budget, QuotaUnit: unit,
		WorkflowSHA256: strings.ToLower(strings.TrimSpace(request.WorkflowSHA256)),
		OutputDir:      strings.TrimSpace(request.OutputDir), CreatedAt: now, UpdatedAt: now, LastProgressAt: now,
		Items: make([]Item, 0, len(request.Items)),
	}
	for _, input := range inputs {
		itemID := strings.TrimSpace(input.ID)
		if itemID == "" {
			itemID = s.cfg.NewID("nightitem")
		}
		plan.Items = append(plan.Items, Item{
			ID: itemID, PlanID: id, Version: 1, SeriesID: strings.TrimSpace(input.SeriesID),
			SlotID: strings.TrimSpace(input.SlotID), DecisionID: strings.TrimSpace(input.DecisionID),
			Quota: input.Quota, Seed: input.Seed, SpecHash: strings.ToLower(strings.TrimSpace(input.SpecHash)),
			GenerateRequest: input.GenerateRequest, State: Planned, CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.CreatePlan(ctx, plan) }); err != nil {
		if IsConflict(err) {
			return Plan{}, Conflict("PLAN_EXISTS", "计划 ID 已存在")
		}
		return Plan{}, err
	}
	s.emit(planEvent(plan, "create", "", ""))
	return plan, nil
}

// UpdatePlan is intentionally limited to editable, unfrozen plans. Repository
// adapters must enforce the same frozen guard inside their transaction.
func (s *Service) UpdatePlan(ctx context.Context, planID string, patch PlanPatch) (Plan, error) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return Plan{}, err
	}
	if plan.Status != PlanPlanned {
		return Plan{}, Conflict("PLAN_FROZEN", "计划已冻结，不能修改；请创建新 revision")
	}
	if patch.Budget != nil {
		if *patch.Budget < 1 || *patch.Budget > HardBudget {
			return Plan{}, Invalid("BUDGET_LIMIT", "预算必须在 1–360 组之间")
		}
		plan.Budget = *patch.Budget
	}
	if patch.WorkflowSHA256 != nil {
		value := strings.ToLower(strings.TrimSpace(*patch.WorkflowSHA256))
		if value != "" && !validSHA256(value) {
			return Plan{}, Invalid("INVALID_WORKFLOW_HASH", "workflow_sha256 必须是 SHA-256")
		}
		plan.WorkflowSHA256 = value
	}
	if patch.OutputDir != nil {
		plan.OutputDir = strings.TrimSpace(*patch.OutputDir)
	}
	if patch.Items != nil {
		if err := validateItems(patch.Items, plan.Budget); err != nil {
			return Plan{}, err
		}
		inputs := patch.Items
		if plan.QuotaUnit == QuotaUnitGroup {
			inputs = expandGroupInputs(inputs)
		}
		items := make([]Item, 0, len(inputs))
		for _, input := range inputs {
			itemID := strings.TrimSpace(input.ID)
			if itemID == "" {
				itemID = s.cfg.NewID("nightitem")
			}
			items = append(items, Item{
				ID: itemID, PlanID: plan.ID, Version: 1, SeriesID: strings.TrimSpace(input.SeriesID),
				SlotID: strings.TrimSpace(input.SlotID), DecisionID: strings.TrimSpace(input.DecisionID),
				Quota: input.Quota, Seed: input.Seed, SpecHash: strings.ToLower(strings.TrimSpace(input.SpecHash)),
				GenerateRequest: input.GenerateRequest, State: Planned, CreatedAt: s.cfg.Now().UTC(), UpdatedAt: s.cfg.Now().UTC(),
			})
		}
		plan.Items = items
	}
	old := plan.Revision
	plan.Revision++
	plan.UpdatedAt = s.cfg.Now().UTC()
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SavePlan(ctx, plan, old) }); err != nil {
		return Plan{}, err
	}
	s.emit(planEvent(plan, "update", "", ""))
	return plan, nil
}

func (s *Service) Freeze(ctx context.Context, planID string) (Plan, error) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return Plan{}, err
	}
	if plan.Status != PlanPlanned {
		return Plan{}, Conflict("PLAN_FROZEN", "计划已冻结，不能重复冻结或修改")
	}
	if err := validatePlanInput(CreatePlanRequest{ID: plan.ID, Budget: plan.Budget, QuotaUnit: plan.QuotaUnit, WorkflowSHA256: plan.WorkflowSHA256, OutputDir: plan.OutputDir, Items: planInputs(plan)}); err != nil {
		return Plan{}, err
	}
	old := plan.Revision
	now := s.cfg.Now().UTC()
	plan.Revision++
	plan.Status, plan.FrozenAt, plan.UpdatedAt = PlanFrozen, &now, now
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SavePlan(ctx, plan, old) }); err != nil {
		return Plan{}, err
	}
	s.emit(planEvent(plan, "freeze", "", ""))
	return plan, nil
}

func (s *Service) GetPlan(ctx context.Context, planID string) (Plan, error) {
	return s.getPlan(ctx, planID)
}

func (s *Service) ListPlans(ctx context.Context) ([]Plan, error) {
	return s.repo.ListPlans(ctx)
}

func (s *Service) Aggregates(ctx context.Context) ([]PlanAggregate, error) {
	if reader, ok := s.repo.(interface {
		AggregatePlans(context.Context) ([]PlanAggregate, error)
	}); ok {
		return reader.AggregatePlans(ctx)
	}
	plans, err := s.repo.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	return AggregatePlans(plans, nil), nil
}

func (s *Service) Events(ctx context.Context, planID string, after int64, limit int) ([]Event, error) {
	if _, err := s.getPlan(ctx, planID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if after < 0 {
		after = 0
	}
	return retryBusy(ctx, s.cfg, func() ([]Event, error) { return s.repo.Events(ctx, planID, after, limit) })
}

func (s *Service) Start(ctx context.Context, planID string) (StartResult, error) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return StartResult{}, err
	}
	if plan.StartedAt != nil || plan.Status == PlanRunning || plan.Status == PlanPaused || plan.Status == PlanCompleted || plan.Status == PlanFailed {
		return StartResult{Plan: plan, AlreadyStarted: true}, nil
	}
	if plan.Status != PlanFrozen {
		return StartResult{}, Conflict("PLAN_NOT_FROZEN", "计划尚未冻结")
	}
	s.mu.Lock()
	if s.running[planID] {
		s.mu.Unlock()
		return StartResult{Plan: plan, AlreadyStarted: true}, nil
	}
	s.mu.Unlock()

	plans, err := s.repo.ListPlans(ctx)
	if err != nil {
		return StartResult{}, retryBusyError(ctx, s.cfg, func() error { _, e := s.repo.ListPlans(ctx); return e })
	}
	for _, other := range plans {
		for _, item := range other.Items {
			if item.State == Unknown {
				return StartResult{}, Conflict("UNKNOWN_REQUIRES_REVIEW", "存在 unknown 项目，必须先人工对账")
			}
		}
	}
	series := map[string]bool{}
	for _, other := range plans {
		if other.ID == planID || (other.Status != PlanRunning && other.Status != PlanPaused) {
			continue
		}
		for _, item := range other.Items {
			if !item.State.Terminal() && item.State != Unknown {
				series[item.SeriesID] = true
			}
		}
	}
	for _, item := range plan.Items {
		if !item.State.Terminal() {
			series[item.SeriesID] = true
		}
	}
	if len(series) > 2 {
		return StartResult{}, Conflict("ACTIVE_SERIES_LIMIT", "活跃 series 不能超过 2 个")
	}
	if err := s.preflight(ctx, plan); err != nil {
		return StartResult{}, err
	}

	owner := s.cfg.NewID("owner")
	globalLock := Lock{Scope: "nightrun:active", Owner: owner, ExpiresAt: s.cfg.Now().Add(s.cfg.LockTTL)}
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.AcquireLock(ctx, globalLock) }); err != nil {
		if IsConflict(err) {
			return StartResult{}, Conflict("NIGHTRUN_ACTIVE", "已有其他夜跑计划正在运行")
		}
		return StartResult{}, err
	}
	planLock := Lock{Scope: "nightrun:plan:" + planID, Owner: owner, ExpiresAt: globalLock.ExpiresAt}
	if err := s.repo.AcquireLock(ctx, planLock); err != nil {
		_ = s.repo.ReleaseLock(ctx, globalLock)
		if IsConflict(err) {
			return StartResult{}, Conflict("PLAN_LOCKED", "计划锁冲突")
		}
		return StartResult{}, err
	}
	old := plan.Revision
	now := s.cfg.Now().UTC()
	plan.Revision++
	plan.Status, plan.StartedAt, plan.UpdatedAt, plan.PauseReason = PlanRunning, &now, now, ""
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SavePlan(ctx, plan, old) }); err != nil {
		_ = s.repo.ReleaseLock(ctx, planLock)
		_ = s.repo.ReleaseLock(ctx, globalLock)
		return StartResult{}, err
	}
	if controller := s.cfg.Controller; controller != nil {
		if identity, ok := currentProcessIdentity(); ok {
			if err := controller.Record(ctx, identity); err != nil {
				_ = s.repo.ReleaseLock(ctx, planLock)
				_ = s.repo.ReleaseLock(ctx, globalLock)
				_ = s.pause(ctx, planID, "CONTROLLER_IDENTITY_FAILED", "控制器进程身份写入失败，未派发任务")
				return StartResult{}, err
			}
		}
	}
	s.emit(planEvent(plan, "start", "", ""))
	s.mu.Lock()
	s.locks[planID] = []Lock{globalLock, planLock}
	s.mu.Unlock()
	s.launch(planID)
	return StartResult{Plan: plan}, nil
}

// Resume continues a previously started plan. It never resets StartedAt and
// never creates a second batch. Paused plans require operator action.
func (s *Service) Resume(ctx context.Context) error {
	plans, err := s.repo.ListPlans(ctx)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		if plan.StartedAt == nil || (plan.Status != PlanRunning && !(plan.Status == PlanPaused && plan.PauseReason == "DATA_WRITEBACK_FAILED")) {
			continue
		}
		s.mu.Lock()
		active := s.running[plan.ID]
		s.mu.Unlock()
		if !active {
			owner := s.cfg.NewID("owner")
			expires := s.cfg.Now().Add(s.cfg.LockTTL)
			locks := []Lock{{Scope: "nightrun:active", Owner: owner, ExpiresAt: expires}, {Scope: "nightrun:plan:" + plan.ID, Owner: owner, ExpiresAt: expires}}
			for _, lock := range locks {
				if err := s.repo.AcquireLock(ctx, lock); err != nil {
					return err
				}
			}
			if plan.Status == PlanPaused {
				old := plan.Revision
				plan.Revision++
				plan.Status, plan.PauseReason, plan.UpdatedAt = PlanRunning, "", s.cfg.Now().UTC()
				if err := s.repo.SavePlan(ctx, plan, old); err != nil {
					for _, lock := range locks {
						_ = s.repo.ReleaseLock(ctx, lock)
					}
					return err
				}
			}
			s.mu.Lock()
			s.locks[plan.ID] = locks
			s.mu.Unlock()
			s.launch(plan.ID)
		}
	}
	return nil
}

// Recover performs the restart matrix without calling Submit. In particular,
// every durable submitting item becomes unknown before any dispatch is possible.
func (s *Service) Recover(ctx context.Context) error {
	plans, err := s.repo.ListPlans(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, plan := range plans {
		problems = append(problems, s.recoverPlan(ctx, plan)...)
	}
	return errors.Join(problems...)
}

func (s *Service) recoverPlan(ctx context.Context, plan Plan) []error {
	var problems []error
	for _, stored := range plan.Items {
		switch stored.State {
		case Submitting:
			item := stored
			old := item.Version
			item.Version++
			item.State, item.ErrorCode, item.Message, item.UpdatedAt = Unknown, "WORKER_CRASH", "提交中重启；禁止重复 POST，等待对账", s.cfg.Now().UTC()
			if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
				problems = append(problems, err)
				continue
			}
			s.emit(itemEvent(item, "recover", "unknown", item.ErrorCode, item.Message))
		case Succeeded:
			if err := s.repo.CheckResult(ctx, stored.ID); err != nil {
				problems = append(problems, fmt.Errorf("result %s: %w", stored.ID, err))
				event := itemEvent(stored, "recover", "succeeded", "RESULT_INCOMPLETE", "结果完整性校验失败；未重复生成")
				s.emit(event)
			}
		}
	}
	return problems
}

func (s *Service) Reconcile(ctx context.Context, itemID string) (Item, error) {
	item, err := s.getItem(ctx, itemID)
	if err != nil {
		return Item{}, err
	}
	if item.State != Unknown {
		return Item{}, Conflict("NOT_UNKNOWN", "只有 unknown 状态允许对账")
	}
	observation, err := s.executor.Reconcile(ctx, item.RequestID, item.TaskID)
	if err != nil {
		return item, err
	}
	return s.applyObservation(ctx, item, observation, "reconcile")
}

func (s *Service) Retry(ctx context.Context, itemID string, reason string) (Item, error) {
	if strings.TrimSpace(reason) == "" {
		return Item{}, Invalid("RETRY_REASON_REQUIRED", "手动重试必须填写理由")
	}
	item, err := s.getItem(ctx, itemID)
	if err != nil {
		return Item{}, err
	}
	if item.State != Failed {
		return Item{}, Conflict("RETRY_NOT_ALLOWED", "只有 failed 状态允许显式重试")
	}
	if item.ErrorCode == "duplicate_semantic_signature" {
		return Item{}, Conflict("DUPLICATE_REQUIRES_NEW_IDENTITY", "语义签名重复必须先建立新主题/source 身份，不能原项重试")
	}
	plan, err := s.getPlan(ctx, item.PlanID)
	if err != nil {
		return Item{}, err
	}
	for _, other := range plan.Items {
		if other.State == Unknown {
			return Item{}, Conflict("UNKNOWN_REQUIRES_REVIEW", "计划仍有 unknown 项目，先对账再重试")
		}
	}
	old := item.Version
	item.Version++
	item.State, item.ErrorCode, item.Message, item.ConflictRetries, item.UpdatedAt = Compiled, "", "", 0, s.cfg.Now().UTC()
	if item.TaskID == "" {
		item.RequestID = ""
		item.SubmitAttempts = 0
	}
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
		return Item{}, err
	}
	s.emit(itemEvent(item, "retry", "compiled", "", "manual retry requested"))
	if plan.StartedAt != nil && (plan.Status == PlanFailed || plan.Status == PlanCompleted || plan.Status == PlanPaused) {
		oldPlan := plan.Revision
		plan.Revision++
		plan.Status, plan.CompletedAt, plan.UpdatedAt, plan.PauseReason = PlanRunning, nil, s.cfg.Now().UTC(), ""
		if err := s.repo.SavePlan(ctx, plan, oldPlan); err != nil {
			return Item{}, err
		}
	}
	s.mu.Lock()
	active := s.running[item.PlanID]
	s.mu.Unlock()
	if plan.StartedAt != nil && !active {
		s.launch(item.PlanID)
	}
	return item, nil
}

func (s *Service) launch(planID string) {
	s.mu.Lock()
	if s.running[planID] {
		s.mu.Unlock()
		return
	}
	s.running[planID] = true
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.running, planID)
			locks := s.locks[planID]
			delete(s.locks, planID)
			s.mu.Unlock()
			for _, lock := range locks {
				_ = s.repo.ReleaseLock(s.ctx, lock)
			}
		}()
		s.runPlan(s.ctx, planID)
	}()
	if !s.cfg.DisableWatchdog {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.watch(s.ctx, planID)
		}()
	}
}

func (s *Service) runPlan(ctx context.Context, planID string) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return
	}
	if problems := s.recoverPlan(ctx, plan); len(problems) > 0 {
		s.emit(Event{Timestamp: s.cfg.Now().UTC(), PlanID: planID, Stage: "recover", Status: "failed", ErrorCode: "RECOVERY_FAILED", Message: safeMessage(errors.Join(problems...).Error())})
		return
	}
	for {
		if ctx.Err() != nil {
			return
		}
		if s.stopRequested() {
			_ = s.pause(ctx, planID, "STOP_REQUESTED", "控制器收到 stop_requested，停止派发；已有任务只查询不重提")
			return
		}
		plan, err := s.getPlan(ctx, planID)
		if err != nil || (plan.Status != PlanRunning && plan.Status != PlanFrozen) {
			return
		}
		items := append([]Item(nil), plan.Items...)
		sort.SliceStable(items, func(i, j int) bool { return items[i].ID < items[j].ID })
		action := false
		stop := false
		for _, stored := range items {
			if ctx.Err() != nil {
				return
			}
			plan, err = s.getPlan(ctx, planID)
			if err != nil || plan.Status != PlanRunning {
				stop = true
				break
			}
			item, err := s.getItem(ctx, stored.ID)
			if err != nil {
				continue
			}
			progressCandidate := false
			switch item.State {
			case Planned:
				action = true
				progressCandidate = true
				compiled, err := s.compile(ctx, item)
				if err != nil {
					s.emit(itemEvent(item, "compile", "failed", "COMPILE_FAILED", err.Error()))
				} else if compiled.State == Compiled {
					_, err = s.processCompiled(ctx, compiled)
					if err != nil && shouldPause(err) {
						_ = s.pause(ctx, planID, pauseCode(err), err.Error())
						stop = true
					}
				}
			case Compiled:
				action = true
				progressCandidate = true
				_, err = s.processCompiled(ctx, item)
				if err != nil && shouldPause(err) {
					_ = s.pause(ctx, planID, pauseCode(err), err.Error())
					stop = true
				}
			case Submitted, Running:
				action = true
				progressCandidate = true
				err = s.poll(ctx, item)
				if err != nil && shouldPause(err) {
					_ = s.pause(ctx, planID, pauseCode(err), err.Error())
					stop = true
				}
			case Unknown, Failed, Succeeded:
				// Unknown is reconcile-only; failed requires explicit retry.
			default:
				_ = s.pause(ctx, planID, "UNKNOWN_STATE", "发现未知状态，停止计划")
				stop = true
			}
			if stop {
				break
			}
			if err != nil && !shouldPause(err) {
				if sleepErr := s.cfg.Sleep(ctx, s.cfg.PollInterval); sleepErr != nil {
					return
				}
			}
			if err == nil && progressCandidate {
				s.touchProgress(ctx, planID)
			}
		}
		if stop {
			return
		}
		plan, err = s.getPlan(ctx, planID)
		if err != nil {
			return
		}
		pending := false
		for _, item := range plan.Items {
			if !item.State.Terminal() && item.State != Unknown {
				pending = true
				break
			}
		}
		if !pending {
			s.finish(ctx, planID)
			return
		}
		if !action {
			s.finish(ctx, planID)
			return
		}
	}
}

func (s *Service) stopRequested() bool {
	return s.cfg.Controller != nil && s.cfg.Controller.StopRequested()
}

func (s *Service) compile(ctx context.Context, item Item) (Item, error) {
	if err := validateGenerate(item.GenerateRequest, "item"); err != nil {
		old := item.Version
		item.Version++
		item.State, item.ErrorCode, item.Message, item.UpdatedAt = Failed, errorCode(err), err.Error(), s.cfg.Now().UTC()
		if saveErr := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); saveErr != nil {
			return Item{}, saveErr
		}
		s.emit(itemEvent(item, "compile", "failed", item.ErrorCode, item.Message))
		return item, nil
	}
	old := item.Version
	item.Version++
	item.State, item.ErrorCode, item.Message, item.UpdatedAt = Compiled, "", "", s.cfg.Now().UTC()
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
		return Item{}, err
	}
	s.emit(itemEvent(item, "compile", "compiled", "", ""))
	return item, nil
}

func retryableConflictCode(code string) bool {
	switch code {
	case "LOCAL_CONFLICT", "RATE_LIMITED", "LOCKED", "BUSY", "SUBMIT_LOCK_CONFLICT", "conflict":
		return true
	default:
		return false
	}
}

func (s *Service) processCompiled(ctx context.Context, item Item) (Item, error) {
	if s.stopRequested() {
		return item, Invalid("STOP_REQUESTED", "停止请求已写入，未提交新任务")
	}
	if item.TaskID != "" {
		old := item.Version
		item.Version++
		item.State, item.UpdatedAt = Submitted, s.cfg.Now().UTC()
		if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
			return Item{}, err
		}
		s.emit(itemEvent(item, "retry", "submitted", "", "已有 task_id，仅查询不重提"))
		if err := s.poll(ctx, item); err != nil {
			return Item{}, err
		}
		return item, nil
	}
	plan, err := s.getPlan(ctx, item.PlanID)
	if err != nil {
		return Item{}, err
	}
	if err := s.preflight(ctx, plan); err != nil {
		return Item{}, err
	}
	owner := s.cfg.NewID("owner")
	lock := Lock{Scope: "nightrun:item:" + item.ID, Owner: owner, ExpiresAt: s.cfg.Now().Add(s.cfg.LockTTL)}
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.AcquireLock(ctx, lock) }); err != nil {
		return Item{}, err
	}
	defer s.repo.ReleaseLock(ctx, lock)

	old := item.Version
	item.Version++
	item.State, item.RequestID, item.SubmitAttempts, item.UpdatedAt = Submitting, s.cfg.NewID("nightreq"), 1, s.cfg.Now().UTC()
	// This durable CAS is the submit barrier. No executor call exists above it.
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
		return Item{}, err
	}
	s.emit(itemEvent(item, "submit", "submitting", "", ""))
	for {
		request := item.GenerateRequest
		request.Seed = item.Seed
		started := s.cfg.Now()
		result, submitErr := s.executor.Submit(ctx, SubmitRequest{RequestID: item.RequestID, Seed: item.Seed, Generate: request})
		if submitErr == nil {
			if strings.TrimSpace(result.TaskID) == "" {
				submitErr = UnknownError("EMPTY_TASK_ID", "本地生成接口未返回 task_id")
			} else {
				old = item.Version
				item.Version++
				item.TaskID, item.State, item.ErrorCode, item.Message, item.UpdatedAt = result.TaskID, Submitted, "", "", s.cfg.Now().UTC()
				if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
					// Remains submitting; restart recovery will make it unknown.
					return Item{}, err
				}
				s.emit(itemEvent(item, "submit", "submitted", "", ""))
				if err := s.poll(ctx, item); err != nil {
					return Item{}, err
				}
				return item, nil
			}
		}
		structured := AsError(submitErr)
		if structured != nil && structured.Status == 409 && retryableConflictCode(structured.Code) {
			if item.ConflictRetries >= 5 {
				old = item.Version
				item.Version++
				item.State, item.ErrorCode, item.Message, item.UpdatedAt = Failed, "SUBMIT_LOCK_EXHAUSTED", "409 锁冲突退避 5 次后仍失败", s.cfg.Now().UTC()
				if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
					return Item{}, err
				}
				s.emit(itemEvent(item, "submit", "failed", item.ErrorCode, item.Message))
				return item, nil
			}
			old = item.Version
			item.Version++
			item.ConflictRetries++
			item.UpdatedAt = s.cfg.Now().UTC()
			if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
				return Item{}, err
			}
			s.emit(itemEvent(item, "submit", "submitting", "SUBMIT_CONFLICT", "锁冲突，指数退避"))
			if err := s.cfg.Sleep(ctx, backoff(item.ConflictRetries)); err != nil {
				return Item{}, err
			}
			old = item.Version
			item.Version++
			item.SubmitAttempts++
			item.UpdatedAt = s.cfg.Now().UTC()
			if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
				return Item{}, err
			}
			continue
		}
		code := errorCode(submitErr)
		if code == "" {
			code = "SUBMIT_UNCERTAIN"
		}
		message := safeMessage(submitErr.Error())
		if structured != nil && structured.Code == "duplicate_semantic_signature" {
			message = "语义签名重复，未创建新任务"
			if structured.RelatedTaskID != "" {
				message += "；已有 task_id=" + structured.RelatedTaskID
			}
		}
		knownRejected := structured != nil && structured.Status >= 400 && structured.Status < 500 && !structured.Unknown
		next := Unknown
		if knownRejected {
			next = Failed
		}
		old = item.Version
		item.Version++
		item.State, item.ErrorCode, item.Message, item.UpdatedAt = next, code, message, s.cfg.Now().UTC()
		if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
			return Item{}, err
		}
		event := itemEvent(item, "submit", string(next), code, item.Message)
		event.DurationMS = s.cfg.Now().Sub(started).Milliseconds()
		s.emit(event)
		if next == Unknown {
			s.pauseAfterHealthFailure(ctx, item.PlanID)
		}
		return item, nil
	}
}

func (s *Service) poll(ctx context.Context, item Item) error {
	for {
		if item.TaskID == "" {
			return UnknownError("MISSING_TASK_ID", "已提交状态缺少 task_id；只能对账")
		}
		observation, err := s.executor.Query(ctx, item.TaskID)
		if err != nil {
			if AsError(err) != nil && AsError(err).Status == 404 {
				old := item.Version
				item.Version++
				item.State, item.ErrorCode, item.Message, item.UpdatedAt = Failed, "REMOTE_NOT_FOUND", "远端任务不存在", s.cfg.Now().UTC()
				if saveErr := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); saveErr != nil {
					return saveErr
				}
				s.emit(itemEvent(item, "query", "failed", item.ErrorCode, item.Message))
				return nil
			}
			return err
		}
		updated, err := s.applyObservation(ctx, item, observation, "query")
		if err != nil {
			return err
		}
		item = updated
		if item.State == Succeeded || item.State == Failed || item.State == Unknown {
			return nil
		}
		if err := s.cfg.Sleep(ctx, s.cfg.PollInterval); err != nil {
			return err
		}
	}
}

func completeGroupObservation(observation Observation) bool {
	if len(observation.Results) != 2 {
		return false
	}
	passes := map[string]bool{}
	for _, result := range observation.Results {
		if result.GroupIndex != 1 {
			return false
		}
		passes[result.Pass] = true
	}
	return passes[MOSSBasePass] && passes[Krea2RefinePass]
}

func invalidGroupObservation(observation Observation) bool {
	if len(observation.Results) > 2 {
		return true
	}
	for _, result := range observation.Results {
		if result.GroupIndex != 1 || (result.Pass != MOSSBasePass && result.Pass != Krea2RefinePass) {
			return true
		}
	}
	return false
}

func (s *Service) applyObservation(ctx context.Context, item Item, observation Observation, stage string) (Item, error) {
	if item.State != Unknown && item.State != Submitted && item.State != Running {
		return Item{}, Conflict("INVALID_QUERY_STATE", "当前状态不允许查询")
	}
	if observation.TaskID != "" && item.TaskID != "" && observation.TaskID != item.TaskID {
		return Item{}, Conflict("TASK_ID_MISMATCH", "远端 task_id 与账本不一致")
	}
	if !observation.State.Valid() || observation.State == Planned || observation.State == Compiled || observation.State == Submitting {
		return item, UnknownError("INVALID_REMOTE_STATE", "远端状态无效，保持原状态等待对账")
	}
	if item.State == Unknown && observation.State == Failed {
		// Only an explicit reconciliation can confirm this transition.
	}
	if observation.State == Succeeded {
		plan, err := s.getPlan(ctx, item.PlanID)
		if err != nil {
			return Item{}, err
		}
		if plan.QuotaUnit == QuotaUnitGroup && !completeGroupObservation(observation) {
			if invalidGroupObservation(observation) {
				return Item{}, Conflict("INVALID_GROUP_RESULT", "双采组结果阶段或数量无效")
			}
			observation.State, observation.ErrorCode, observation.Message = Running, "GROUP_RESULT_PENDING", "双采组等待两个阶段结果完整落库"
		}
		if len(observation.Results) == 0 {
			return item, UnknownError("RESULT_PENDING", "远端已完成但结果尚未完整落库")
		}
		taskID := observation.TaskID
		if taskID == "" {
			taskID = item.TaskID
		}
		if taskID == "" {
			return item, UnknownError("MISSING_TASK_ID", "成功结果缺少 task_id")
		}
		for _, result := range observation.Results {
			if result.SpecTaskID != taskID || strings.TrimSpace(result.RunID) == "" || strings.TrimSpace(result.ImageID) == "" {
				return Item{}, Conflict("RESULT_IDENTITY_MISMATCH", "结果与夜跑项目身份不匹配")
			}
		}
		event := itemEvent(item, stage, "succeeded", "", "")
		event.TaskID = taskID
		request := CompleteItemRequest{ItemID: item.ID, ExpectedVersion: item.Version, TaskID: taskID, Results: observation.Results, Event: event}
		if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.CompleteItem(ctx, request) }); err != nil {
			return Item{}, fmt.Errorf("result writeback: %w", err)
		}
		s.logEvent(event)
		item.Version++
		item.State, item.TaskID, item.ErrorCode, item.Message, item.UpdatedAt = Succeeded, taskID, "", "", s.cfg.Now().UTC()
		return item, nil
	}
	old := item.Version
	item.Version++
	item.State = observation.State
	if observation.TaskID != "" {
		item.TaskID = observation.TaskID
	}
	item.ErrorCode, item.Message, item.UpdatedAt = observation.ErrorCode, safeMessage(observation.Message), s.cfg.Now().UTC()
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveItem(ctx, item, old) }); err != nil {
		return Item{}, err
	}
	s.emit(itemEvent(item, stage, string(item.State), item.ErrorCode, item.Message))
	return item, nil
}

func (s *Service) preflight(ctx context.Context, plan Plan) error {
	outputDir := plan.OutputDir
	if outputDir == "" {
		outputDir = s.cfg.OutputDir
	}
	if outputDir == "" {
		outputDir = os.TempDir()
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return RemoteFailure(422, "OUTPUT_DIR_UNWRITABLE", "输出目录不可写")
	}
	probe, err := os.CreateTemp(outputDir, ".nightrun-write-*")
	if err != nil {
		return RemoteFailure(422, "OUTPUT_DIR_UNWRITABLE", "输出目录不可写")
	}
	probePath := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probePath)
	if !s.cfg.DisableDiskCheck {
		free, err := diskFreeBytes(outputDir)
		if err != nil || free < s.cfg.MinDiskFree {
			return RemoteFailure(422, "DISK_LOW", "可用磁盘空间不足 5 GB")
		}
	}
	if s.healthChecker() != nil {
		if err := s.pauseAfterHealthFailure(ctx, plan.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) healthChecker() HealthChecker {
	if s.cfg.Health != nil {
		return s.cfg.Health
	}
	health, _ := s.executor.(HealthChecker)
	return health
}

func (s *Service) pauseAfterHealthFailure(ctx context.Context, planID string) error {
	health := s.healthChecker()
	if health == nil {
		return nil
	}
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return err
	}
	for attempt := 1; attempt <= s.cfg.HealthProbeAttempts; attempt++ {
		healthy, healthErr := health.Healthy(ctx, plan)
		if healthErr == nil && healthy {
			return nil
		}
		if attempt < s.cfg.HealthProbeAttempts {
			if err := s.cfg.Sleep(ctx, s.cfg.HealthProbeInterval); err != nil {
				return err
			}
		}
	}
	return s.pause(ctx, planID, "SERVICE_UNHEALTHY", "本地服务健康检查失败，暂停派发且不重复提交")
}

func (s *Service) pause(ctx context.Context, planID, code, message string) error {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return err
	}
	if plan.Status != PlanRunning && plan.Status != PlanFrozen {
		return nil
	}
	old := plan.Revision
	plan.Revision++
	plan.Status, plan.PauseReason, plan.UpdatedAt = PlanPaused, code, s.cfg.Now().UTC()
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SavePlan(ctx, plan, old) }); err != nil {
		return err
	}
	s.emit(planEvent(plan, "pause", code, message))
	return &Error{Status: 503, Code: code, Message: safeMessage(message)}
}

func (s *Service) Settle(ctx context.Context, planID string) (Plan, error) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return Plan{}, err
	}
	if plan.Status == PlanCompleted {
		return plan, nil
	}
	if plan.Status != PlanPaused && plan.Status != PlanRunning {
		return Plan{}, Conflict("PLAN_NOT_SETTLEABLE", "只有暂停或运行中的计划可以结算")
	}
	for _, item := range plan.Items {
		if item.State != Succeeded {
			return Plan{}, Conflict("PLAN_HAS_UNFINISHED_ITEMS", "所有项目对账成功后才能结算")
		}
	}
	s.finish(ctx, planID)
	settled, err := s.getPlan(ctx, planID)
	if err != nil {
		return Plan{}, err
	}
	if settled.Status != PlanCompleted {
		return Plan{}, UnknownError("SETTLEMENT_FAILED", "计划结算写入失败")
	}
	return settled, nil
}

func (s *Service) finish(ctx context.Context, planID string) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return
	}
	unknown, failed, succeeded := 0, 0, 0
	for _, item := range plan.Items {
		switch item.State {
		case Unknown:
			unknown++
		case Failed:
			failed++
		case Succeeded:
			succeeded++
		}
	}
	status := PlanFailed
	switch {
	case unknown > 0:
		status = PlanPaused
	case failed == 0 && succeeded == len(plan.Items):
		status = PlanCompleted
	}
	if status == PlanFailed && failed == 0 {
		status = PlanPaused
	}
	old := plan.Revision
	now := s.cfg.Now().UTC()
	plan.Revision++
	plan.Status, plan.UpdatedAt, plan.CompletedAt = status, now, &now
	plan.LastProgressAt = now
	if status == PlanPaused {
		plan.PauseReason = "UNKNOWN_REQUIRES_REVIEW"
	}
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SavePlan(ctx, plan, old) }); err != nil {
		return
	}
	s.emit(planEvent(plan, "settle", plan.PauseReason, ""))
	if s.cfg.ReportDir != "" {
		if _, err := s.WriteSettlement(ctx, planID, s.cfg.ReportDir); err != nil {
			s.emit(Event{Timestamp: now, PlanID: planID, Stage: "report", Status: "failed", ErrorCode: "REPORT_WRITE_FAILED", Message: safeMessage(err.Error())})
		}
	}
}

func (s *Service) touchProgress(ctx context.Context, planID string) {
	for attempt := 0; attempt < 3; attempt++ {
		plan, err := s.getPlan(ctx, planID)
		if err != nil || (plan.Status != PlanRunning && plan.Status != PlanFrozen) {
			return
		}
		now := s.cfg.Now().UTC()
		if now.Sub(plan.LastProgressAt) < time.Second {
			return
		}
		old := plan.Revision
		plan.Revision++
		plan.LastProgressAt, plan.UpdatedAt = now, now
		if err := s.repo.SavePlan(ctx, plan, old); err == nil || !IsConflict(err) {
			return
		}
	}
}

func (s *Service) getPlan(ctx context.Context, id string) (Plan, error) {
	plan, err := retryBusy(ctx, s.cfg, func() (Plan, error) { return s.repo.GetPlan(ctx, id) })
	if err != nil {
		return Plan{}, wrapNotFound(err, "plan", id)
	}
	return plan, nil
}

func (s *Service) getItem(ctx context.Context, id string) (Item, error) {
	item, err := retryBusy(ctx, s.cfg, func() (Item, error) { return s.repo.GetItem(ctx, id) })
	if err != nil {
		return Item{}, wrapNotFound(err, "item", id)
	}
	return item, nil
}

func (s *Service) logEvent(event Event) {
	event.Message = safeMessage(event.Message)
	if s.cfg.EventWriter != nil {
		if err := s.cfg.EventWriter(event); err != nil && s.cfg.OnLogError != nil {
			s.cfg.OnLogError(err)
		}
	}
}

func (s *Service) emit(event Event) {
	if event.Timestamp.IsZero() {
		event.Timestamp = s.cfg.Now().UTC()
	}
	s.logEvent(event)
	if event.PlanID != "" {
		if _, err := retryBusy(s.ctx, s.cfg, func() (Event, error) { return s.repo.AppendEvent(s.ctx, event) }); err != nil && s.cfg.OnLogError != nil {
			s.cfg.OnLogError(err)
		}
	}
}

func planInputs(plan Plan) []ItemInput {
	inputs := make([]ItemInput, 0, len(plan.Items))
	for _, item := range plan.Items {
		inputs = append(inputs, ItemInput{ID: item.ID, SeriesID: item.SeriesID, SlotID: item.SlotID, DecisionID: item.DecisionID, Quota: item.Quota, Seed: item.Seed, SpecHash: item.SpecHash, GenerateRequest: item.GenerateRequest})
	}
	return inputs
}

func retryBusyError(ctx context.Context, config Config, operation func() error) error {
	_, err := retryBusy(ctx, config, func() (struct{}, error) { return struct{}{}, operation() })
	return err
}

func retryBusy[T any](ctx context.Context, config Config, operation func() (T, error)) (T, error) {
	var zero T
	for attempt := 0; attempt < 3; attempt++ {
		value, err := operation()
		if !IsBusy(err) {
			return value, err
		}
		if attempt == 2 {
			return zero, Busy("数据库锁定重试耗尽")
		}
		if err := config.Sleep(ctx, time.Duration(100*(1<<attempt))*time.Millisecond); err != nil {
			return zero, err
		}
	}
	return zero, Busy("数据库锁定重试耗尽")
}

func errorCode(err error) string {
	if err == nil {
		return ""
	}
	var structured *Error
	if errors.As(err, &structured) && structured.Code != "" {
		return structured.Code
	}
	if errors.Is(err, ErrBusy) {
		return "DATABASE_BUSY"
	}
	if errors.Is(err, ErrConflict) {
		return "CONFLICT"
	}
	if errors.Is(err, context.Canceled) {
		return "CANCELED"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "SUBMIT_TIMEOUT"
	}
	return "INTERNAL_ERROR"
}

func pauseCode(err error) string {
	if err != nil && strings.Contains(err.Error(), "result writeback") {
		return "DATA_WRITEBACK_FAILED"
	}
	return errorCode(err)
}

func shouldPause(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	code := errorCode(err)
	switch code {
	case "DATABASE_BUSY", "OUTPUT_DIR_UNWRITABLE", "DISK_LOW", "SERVICE_UNHEALTHY", "UNKNOWN_STATE", "RESULT_IDENTITY_MISMATCH", "TASK_ID_MISMATCH":
		return true
	}
	return strings.Contains(err.Error(), "result writeback")
}

func newID(prefix string) string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UTC().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(raw[:])
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func outputDirectory(plan Plan, fallback string) string {
	if plan.OutputDir != "" {
		return plan.OutputDir
	}
	if fallback != "" {
		return fallback
	}
	return filepath.Clean(os.TempDir())
}
