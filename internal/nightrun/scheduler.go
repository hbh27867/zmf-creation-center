package nightrun

// P5 serial scheduler. Exactly one worker goroutine consumes one channel; there
// is no worker pool, so at most one task is ever in flight. Every remote call
// is made through ComfyClient so tests can point it at an httptest stub and
// count /prompt and /history hits.
//
// The scheduler never writes frozen_plan.json. It only reads it (optionally) to
// confirm the plan identity, and writes run state to zmf_run_tasks /
// zmf_run_events exclusively.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultMinDiskFreeBytes is the hard stop for filling new tasks: 2 GiB.
	DefaultMinDiskFreeBytes int64 = 2 << 30
	DefaultSubmitTimeout          = 60 * time.Second
	DefaultTaskTimeout            = 30 * time.Minute
	DefaultPollInterval           = 2 * time.Second
	DefaultHeartbeatInterval      = 30 * time.Second
	DefaultMaxSubmitAttempts      = 2
)

// ComfyImage is one output image reported by /history.
type ComfyImage struct {
	Filename  string `json:"filename"`
	Subfolder string `json:"subfolder"`
	Type      string `json:"type"`
}

// ComfySubmit is one POST /prompt body. Extra is sent as extra_data so the
// generation parameters travel with the request without inventing workflow
// nodes that do not exist in the frozen graph.
type ComfySubmit struct {
	Prompt   map[string]any `json:"prompt"`
	ClientID string         `json:"client_id"`
	Extra    map[string]any `json:"extra_data,omitempty"`
}

// ComfyHistory is the normalized /history/{prompt_id} observation.
type ComfyHistory struct {
	Found  bool
	Done   bool
	Error  string
	Images []ComfyImage
}

// ComfyClient is the only ComfyUI surface P5 uses.
type ComfyClient interface {
	Submit(ctx context.Context, body ComfySubmit) (promptID string, err error)
	History(ctx context.Context, promptID string) (ComfyHistory, error)
}

// outputDirResolver is the optional half of ComfyClient: a client that can
// report ComfyUI's own output directory. It is an optional interface so no
// existing fake has to grow a method.
type outputDirResolver interface {
	OutputDirectory(ctx context.Context) (string, error)
}

// comfyHTTPError carries a non-200 ComfyUI response.
type comfyHTTPError struct {
	StatusCode int
	Body       string
}

func (e *comfyHTTPError) Error() string {
	return fmt.Sprintf("ComfyUI 返回 %d: %s", e.StatusCode, e.Body)
}

// HTTPComfy talks to a loopback ComfyUI only.
type HTTPComfy struct {
	baseURL string
	client  *http.Client
}

// NewHTTPComfy builds a client. A non-loopback base URL is rejected so a night
// run can never reach a remote ComfyUI.
func NewHTTPComfy(baseURL string, client *http.Client) (*HTTPComfy, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, Invalid("INVALID_COMFY_URL", "ComfyUI 地址不能为空")
	}
	validated, err := validateLocalURL(baseURL)
	if err != nil {
		return nil, Invalid("INVALID_COMFY_URL", "ComfyUI 必须使用回环地址")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &HTTPComfy{baseURL: validated, client: client}, nil
}

func (c *HTTPComfy) Submit(ctx context.Context, body ComfySubmit) (string, error) {
	if strings.TrimSpace(body.ClientID) == "" {
		body.ClientID = "zmf-nightrun"
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", Invalid("INVALID_COMFY_REQUEST", "ComfyUI 请求无法序列化")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/prompt", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", &comfyHTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(payload))}
	}
	var decoded struct {
		PromptID string `json:"prompt_id"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return "", UnknownError("INVALID_COMFY_RESPONSE", "ComfyUI /prompt 回执无效")
	}
	if strings.TrimSpace(decoded.PromptID) == "" {
		return "", UnknownError("EMPTY_PROMPT_ID", "ComfyUI /prompt 未返回 prompt_id")
	}
	return decoded.PromptID, nil
}

func (c *HTTPComfy) History(ctx context.Context, promptID string) (ComfyHistory, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/history/"+url.PathEscape(promptID), nil)
	if err != nil {
		return ComfyHistory{}, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return ComfyHistory{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ComfyHistory{}, nil
	}
	if resp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return ComfyHistory{}, &comfyHTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(payload))}
	}
	var raw map[string]struct {
		Status struct {
			Completed bool              `json:"completed"`
			StatusStr string            `json:"status_str"`
			Messages  []json.RawMessage `json:"messages"`
		} `json:"status"`
		Outputs map[string]struct {
			Images []ComfyImage `json:"images"`
		} `json:"outputs"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&raw); err != nil {
		return ComfyHistory{}, UnknownError("INVALID_COMFY_RESPONSE", "ComfyUI /history 回执无效")
	}
	entry, ok := raw[promptID]
	if !ok {
		return ComfyHistory{}, nil
	}
	history := ComfyHistory{Found: true, Done: entry.Status.Completed}
	if entry.Status.StatusStr == "error" {
		history.Done = true
		history.Error = "执行失败"
		if containsOOM(string(joinMessages(entry.Status.Messages))) {
			history.Error = "OOM: 显存不足"
		}
	}
	for _, output := range entry.Outputs {
		for _, image := range output.Images {
			if image.Type == "" || image.Type == "output" {
				history.Images = append(history.Images, image)
			}
		}
	}
	return history, nil
}

// OutputDirectory asks ComfyUI where it writes its images. It is a read-only
// GET /system_stats with a 10 second budget; a missing field, a non-200 or a
// transport error is returned as an error so the caller can record "unknown"
// instead of guessing a path.
func (c *HTTPComfy) OutputDirectory(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/system_stats", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", &comfyHTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(payload))}
	}
	var decoded struct {
		System struct {
			OutputDirectory string `json:"output_directory"`
		} `json:"system"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&decoded); err != nil {
		return "", UnknownError("INVALID_COMFY_RESPONSE", "ComfyUI /system_stats 回执无效")
	}
	directory := strings.TrimSpace(decoded.System.OutputDirectory)
	if directory == "" {
		return "", UnknownError("OUTPUT_DIR_MISSING", "ComfyUI 未报告 output_directory")
	}
	return directory, nil
}

func joinMessages(messages []json.RawMessage) []byte {
	var buf bytes.Buffer
	for _, message := range messages {
		buf.Write(message)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func containsOOM(text string) bool {
	low := strings.ToLower(text)
	if strings.Contains(low, "out of memory") || strings.Contains(low, "allocation on device") {
		return true
	}
	for _, token := range strings.FieldsFunc(low, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}) {
		if token == "oom" {
			return true
		}
	}
	return false
}

func isTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return false
}

func isComfyOOM(err error) bool {
	var httpErr *comfyHTTPError
	if errors.As(err, &httpErr) {
		return containsOOM(httpErr.Body)
	}
	var structured *Error
	if errors.As(err, &structured) {
		return containsOOM(structured.Message)
	}
	return false
}

// isDefiniteReject reports a 4xx that proves ComfyUI did not accept the prompt.
func isDefiniteReject(err error) bool {
	var httpErr *comfyHTTPError
	if !errors.As(err, &httpErr) {
		return false
	}
	if httpErr.StatusCode == http.StatusRequestTimeout || httpErr.StatusCode == http.StatusTooManyRequests {
		return false
	}
	return httpErr.StatusCode >= 400 && httpErr.StatusCode < 500
}

// RenderParams are the generation parameters. They are never lowered on
// failure: an OOM marks the task failed and leaves the next task untouched.
type RenderParams struct {
	Megapixels int `json:"megapixels"`
	Steps      int `json:"steps"`
}

// SchedulerConfig is fully injectable.
type SchedulerConfig struct {
	Store       *RunStore
	Client      ComfyClient
	OutputDir   string
	// ComfyOutputDir is where ComfyUI writes images. Empty means "record the
	// target path only" (tests that do not copy).
	ComfyOutputDir string
	// FrozenPath is optional. When set, the scheduler reads it once to confirm
	// the plan identity and never writes it.
	FrozenPath string
	HeartbeatPath     string
	Now               func() time.Time
	Sleep             func(context.Context, time.Duration) error
	DiskFree          func(string) (int64, error)
	MinFreeBytes      int64
	SubmitTimeout     time.Duration
	TaskTimeout       time.Duration
	PollInterval      time.Duration
	HeartbeatInterval time.Duration
	MaxSubmitAttempts int
	Params            RenderParams
}

// Scheduler runs one plan serially.
type Scheduler struct {
	cfg      SchedulerConfig
	stopped  atomic.Bool
	mu       sync.Mutex
	lastBeat time.Time

	outputMu    sync.Mutex
	outputDir   string
	outputKnown bool
}

// OutputDir returns the ComfyUI output directory resolved for this run and
// whether it is known. An unknown directory is never turned into a guess.
func (s *Scheduler) OutputDir() (string, bool) {
	s.outputMu.Lock()
	defer s.outputMu.Unlock()
	return s.outputDir, s.outputKnown
}

// resolveOutputDir asks ComfyUI where it writes images before any task is
// filled. Success is recorded as an output_dir_resolved event; every failure is
// recorded as output_dir_unknown and the run continues unchanged.
func (s *Scheduler) resolveOutputDir(ctx context.Context, planID string) {
	resolver, ok := s.cfg.Client.(outputDirResolver)
	if !ok {
		s.emit(ctx, "", "output_dir_unknown", map[string]any{"plan_id": planID, "reason": "客户端不支持读取产物目录"})
		return
	}
	directory, err := resolver.OutputDirectory(ctx)
	if err != nil || strings.TrimSpace(directory) == "" {
		reason := "ComfyUI 未报告产物目录"
		if err != nil {
			reason = safeMessage(err.Error())
		}
		s.emit(ctx, "", "output_dir_unknown", map[string]any{"plan_id": planID, "reason": reason})
		return
	}
	s.outputMu.Lock()
	s.outputDir, s.outputKnown = directory, true
	s.outputMu.Unlock()
	s.emit(ctx, "", "output_dir_resolved", map[string]any{"plan_id": planID, "output_dir": directory})
}

// NewScheduler validates and defaults the configuration.
func NewScheduler(cfg SchedulerConfig) (*Scheduler, error) {
	if cfg.Store == nil {
		return nil, Invalid("MISSING_ADAPTER", "夜跑状态库不能为空")
	}
	if cfg.Client == nil {
		return nil, Invalid("MISSING_ADAPTER", "ComfyUI 客户端不能为空")
	}
	if strings.TrimSpace(cfg.OutputDir) == "" {
		return nil, Invalid("INVALID_INPUT", "产物目录不能为空")
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleepContext
	}
	if cfg.DiskFree == nil {
		cfg.DiskFree = diskFreeBytes
	}
	if cfg.MinFreeBytes <= 0 {
		cfg.MinFreeBytes = DefaultMinDiskFreeBytes
	}
	if cfg.SubmitTimeout <= 0 {
		cfg.SubmitTimeout = DefaultSubmitTimeout
	}
	if cfg.TaskTimeout <= 0 {
		cfg.TaskTimeout = DefaultTaskTimeout
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = DefaultPollInterval
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = DefaultHeartbeatInterval
	}
	if cfg.MaxSubmitAttempts <= 0 {
		cfg.MaxSubmitAttempts = DefaultMaxSubmitAttempts
	}
	if err := os.MkdirAll(cfg.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建产物目录失败: %w", err)
	}
	return &Scheduler{cfg: cfg}, nil
}

// Stop stops filling new tasks. The task already in flight runs to completion.
func (s *Scheduler) Stop() { s.stopped.Store(true) }

func (s *Scheduler) stoppedNow() bool { return s.stopped.Load() }

// RunSummary is the post-run status counts of one plan.
type RunSummary struct {
	Planned   int  `json:"planned"`
	Completed int  `json:"completed"`
	Failed    int  `json:"failed"`
	Unknown   int  `json:"unknown"`
	Skipped   int  `json:"skipped"`
	Queued    int  `json:"queued"`
	Paused    bool `json:"paused"`
}

// Run executes the plan with exactly one worker goroutine. It returns when all
// queued tasks have been attempted, the disk is low, or Stop was called.
func (s *Scheduler) Run(ctx context.Context, planID string) (RunSummary, error) {
	if err := validateID(planID, "plan_id"); err != nil {
		return RunSummary{}, err
	}
	if err := s.checkFrozen(planID); err != nil {
		return RunSummary{}, err
	}
	// Ask ComfyUI where it writes images before any task is filled. A failure
	// only records a warning event; it never blocks the run.
	s.resolveOutputDir(ctx, planID)
	tasks, err := s.cfg.Store.Tasks(ctx, planID)
	if err != nil {
		return RunSummary{}, err
	}

	// A resumed plan may still hold tasks whose remote outcome is unknown but
	// whose prompt_id was recorded. The only legal action on such a task is a
	// read: settle it from /history before filling new work. It is never
	// resubmitted, and a task without a prompt_id has nothing to query.
	for _, task := range tasks {
		if task.Status == TaskUnknown && strings.TrimSpace(task.PromptID) != "" {
			s.settleUnknown(ctx, task)
		}
	}

	jobs := make(chan RunTask, 1)
	var worker sync.WaitGroup
	worker.Add(1)
	go func() {
		defer worker.Done()
		for task := range jobs {
			s.process(ctx, task)
		}
	}()

	paused := false
	for _, task := range tasks {
		if task.Status != TaskQueued {
			continue
		}
		if s.stoppedNow() {
			break
		}
		if free, derr := s.cfg.DiskFree(s.cfg.OutputDir); derr == nil && free < s.cfg.MinFreeBytes {
			paused = true
			s.emit(ctx, "", "disk_low", map[string]any{
				"plan_id":         planID,
				"free_bytes":      free,
				"min_free_bytes":  s.cfg.MinFreeBytes,
				"remaining_tasks": 0,
			})
			break
		}
		jobs <- task
	}
	close(jobs)
	worker.Wait()

	summary, err := s.summary(ctx, planID)
	if err != nil {
		return RunSummary{}, err
	}
	summary.Paused = paused
	return summary, nil
}

func (s *Scheduler) summary(ctx context.Context, planID string) (RunSummary, error) {
	tasks, err := s.cfg.Store.Tasks(ctx, planID)
	if err != nil {
		return RunSummary{}, err
	}
	summary := RunSummary{Planned: len(tasks)}
	for _, task := range tasks {
		switch task.Status {
		case TaskDone:
			summary.Completed++
		case TaskFailed:
			summary.Failed++
		case TaskUnknown:
			summary.Unknown++
		case TaskSkipped:
			summary.Skipped++
		case TaskQueued:
			summary.Queued++
		}
	}
	return summary, nil
}

// checkFrozen confirms the frozen snapshot identity without writing it.
func (s *Scheduler) checkFrozen(planID string) error {
	if strings.TrimSpace(s.cfg.FrozenPath) == "" {
		return nil
	}
	raw, err := os.ReadFile(s.cfg.FrozenPath)
	if err != nil {
		return fmt.Errorf("读取冻结快照失败: %w", err)
	}
	var payload struct {
		PlanID string `json:"plan_id"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("解析冻结快照失败: %w", err)
	}
	if payload.PlanID != "" && payload.PlanID != planID {
		return Invalid("SNAPSHOT_PLAN_MISMATCH", "冻结快照不属于该计划")
	}
	return nil
}

// process runs one task: submit, accept, poll, adopt.
func (s *Scheduler) process(ctx context.Context, task RunTask) {
	if err := s.cfg.Store.UpdateStatus(ctx, task.IdemKey, TaskSubmitting, TaskPatch{}); err != nil {
		return
	}
	s.beat(task, TaskSubmitting, true)

	promptID, failure := s.submitWithRetry(ctx, task)
	if failure != nil {
		s.fail(ctx, task, failure.status, failure.reason)
		return
	}

	prompt := promptID
	if err := s.cfg.Store.UpdateStatus(ctx, task.IdemKey, TaskAccepted, TaskPatch{PromptID: &prompt}); err != nil {
		return
	}
	if err := s.cfg.Store.UpdateStatus(ctx, task.IdemKey, TaskRunning, TaskPatch{}); err != nil {
		return
	}
	s.beat(task, TaskRunning, true)

	deadline := s.cfg.Now().Add(s.cfg.TaskTimeout)
	for {
		if !s.cfg.Now().Before(deadline) {
			s.fail(ctx, task, TaskUnknown, "已获得 prompt_id 后等待超时，状态不明，只查询不重发")
			return
		}
		history, err := s.cfg.Client.History(ctx, promptID)
		if err == nil && history.Found && history.Done {
			if history.Error != "" {
				s.fail(ctx, task, TaskFailed, history.Error)
				return
			}
			if len(history.Images) == 0 {
				s.fail(ctx, task, TaskFailed, "ComfyUI 报告完成但没有产物")
				return
			}
			path, adoptErr := s.adopt(task, history.Images[0])
			if adoptErr != nil {
				s.fail(ctx, task, TaskFailed, "接管产物失败: "+safeMessage(adoptErr.Error()))
				return
			}
			output := path
			if err := s.cfg.Store.UpdateStatus(ctx, task.IdemKey, TaskDone, TaskPatch{OutputPath: &output}); err != nil {
				return
			}
			s.emit(ctx, task.IdemKey, "task_done", map[string]any{"plan_id": task.PlanID, "output_path": path})
			return
		}
		s.beat(task, TaskRunning, false)
		if err := s.cfg.Sleep(ctx, s.cfg.PollInterval); err != nil {
			s.fail(ctx, task, TaskUnknown, "轮询被中断，状态不明，只查询不重发")
			return
		}
	}
}

type taskFailure struct {
	status TaskStatus
	reason string
}

// settleUnknown adopts a task whose outcome is unknown but whose prompt_id is
// recorded. It performs exactly one read of /history and never submits: the
// remote job may already have produced an image, so resubmitting would burn a
// second GPU run for the same idem_key. Anything other than a finished, error
// free answer leaves the task unknown, which is still non-terminal and still
// query-only.
func (s *Scheduler) settleUnknown(ctx context.Context, task RunTask) {
	history, err := s.cfg.Client.History(ctx, task.PromptID)
	if err != nil || !history.Found || !history.Done {
		return
	}
	if history.Error != "" || len(history.Images) == 0 {
		return
	}
	path, adoptErr := s.adopt(task, history.Images[0])
	if adoptErr != nil {
		return
	}
	output := path
	if err := s.cfg.Store.UpdateStatus(ctx, task.IdemKey, TaskDone, TaskPatch{OutputPath: &output}); err != nil {
		return
	}
	s.emit(ctx, task.IdemKey, "task_settled", map[string]any{"plan_id": task.PlanID, "output_path": path})
}

func (s *Scheduler) submitWithRetry(ctx context.Context, task RunTask) (string, *taskFailure) {
	body := s.buildSubmit(task)
	var lastErr error
	for attempt := 1; attempt <= s.cfg.MaxSubmitAttempts; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, s.cfg.SubmitTimeout)
		promptID, err := s.cfg.Client.Submit(attemptCtx, body)
		cancel()
		if err == nil && promptID != "" {
			return promptID, nil
		}
		if err == nil {
			err = UnknownError("EMPTY_PROMPT_ID", "提交回执缺少 prompt_id")
		}
		lastErr = err
		if isComfyOOM(err) {
			return "", &taskFailure{status: TaskFailed, reason: "OOM: 显存不足"}
		}
		if isDefiniteReject(err) {
			return "", &taskFailure{status: TaskFailed, reason: "ComfyUI 拒绝提交: " + safeMessage(err.Error())}
		}
		if isTimeout(err) && attempt < s.cfg.MaxSubmitAttempts {
			s.emit(ctx, task.IdemKey, "submit_retry", map[string]any{"plan_id": task.PlanID, "attempt": attempt})
			continue
		}
		break
	}
	return "", &taskFailure{status: TaskUnknown, reason: "提交结果不明，只对账不重发: " + safeMessage(lastErr.Error())}
}

// buildSubmit creates a stable request body. Params are copied, never lowered.
func (s *Scheduler) buildSubmit(task RunTask) ComfySubmit {
	params := s.cfg.Params
	return ComfySubmit{
		ClientID: "zmf-nightrun",
		Prompt: map[string]any{
			"2": map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{"text": task.RenderLine}},
			"3": map[string]any{"class_type": "CLIPTextEncode", "inputs": map[string]any{"text": task.NegativeFull}},
			"4": map[string]any{"class_type": "EmptyLatentImage", "inputs": map[string]any{
				"megapixels": params.Megapixels, "batch_size": 1,
			}},
			"5": map[string]any{"class_type": "KSampler", "inputs": map[string]any{
				"seed": task.Seed, "steps": params.Steps, "denoise": 1.0,
			}},
		},
		Extra: map[string]any{"zmf": map[string]any{
			"idem_key":   task.IdemKey,
			"job_id":     task.JobID,
			"seed":       task.Seed,
			"megapixels": params.Megapixels,
			"steps":      params.Steps,
		}},
	}
}

func (s *Scheduler) fail(ctx context.Context, task RunTask, status TaskStatus, reason string) {
	safe := safeMessage(reason)
	if safe == "" {
		safe = "未知错误"
	}
	_ = s.cfg.Store.UpdateStatus(ctx, task.IdemKey, status, TaskPatch{ErrorReason: &safe})
	eventType := "task_failed"
	if status == TaskUnknown {
		eventType = "task_unknown"
	}
	s.emit(ctx, task.IdemKey, eventType, map[string]any{"plan_id": task.PlanID, "reason": safe})
}

func (s *Scheduler) emit(ctx context.Context, idemKey, eventType string, detail map[string]any) {
	raw, _ := json.Marshal(detail)
	_ = s.cfg.Store.AppendEvent(ctx, RunEvent{
		IdemKey:   idemKey,
		EventType: eventType,
		Detail:    string(raw),
		CreatedAt: s.cfg.Now().UTC(),
	})
}

// beat writes the heartbeat file at task start and at most once per interval.
func (s *Scheduler) beat(task RunTask, status TaskStatus, force bool) {
	if strings.TrimSpace(s.cfg.HeartbeatPath) == "" {
		return
	}
	now := s.cfg.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !force && !s.lastBeat.IsZero() && now.Sub(s.lastBeat) < s.cfg.HeartbeatInterval {
		return
	}
	payload := map[string]any{
		"plan_id":    task.PlanID,
		"job_id":     task.JobID,
		"idem_key":   task.IdemKey,
		"status":     string(status),
		"updated_at": now.Format(time.RFC3339Nano),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	dir := filepath.Dir(s.cfg.HeartbeatPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	temp, err := os.CreateTemp(dir, "heartbeat-*.tmp")
	if err != nil {
		return
	}
	tempName := temp.Name()
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		os.Remove(tempName)
		return
	}
	if err := temp.Close(); err != nil {
		os.Remove(tempName)
		return
	}
	if err := os.Rename(tempName, s.cfg.HeartbeatPath); err != nil {
		os.Remove(tempName)
		return
	}
	s.lastBeat = now
}

// nextOutputPath returns the first free name: {job}_s{seed}.png, then _r2, _r3.
func (s *Scheduler) nextOutputPath(jobID string, seed int64) (string, error) {
	base := sanitizeFileName(jobID) + fmt.Sprintf("_s%d", seed)
	for round := 1; round <= 100; round++ {
		name := base + ".png"
		if round > 1 {
			name = fmt.Sprintf("%s_r%d.png", base, round)
		}
		path := filepath.Join(s.cfg.OutputDir, name)
		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("同名产物超过 100 个")
}

func sanitizeFileName(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('_')
		}
	}
	if builder.Len() == 0 {
		return "task"
	}
	return builder.String()
}

// adopt copies the ComfyUI output into the plan output directory without ever
// overwriting an existing file.
func (s *Scheduler) adopt(task RunTask, image ComfyImage) (string, error) {
	target, err := s.nextOutputPath(task.JobID, task.Seed)
	if err != nil {
		return "", err
	}
	comfyDir := strings.TrimSpace(s.cfg.ComfyOutputDir)
	if comfyDir == "" {
		// Fall back to the directory ComfyUI reported for this run.
		if resolved, known := s.OutputDir(); known {
			comfyDir = resolved
		}
	}
	if comfyDir == "" {
		return target, nil
	}
	source, err := safeJoin(comfyDir, image.Subfolder, image.Filename)
	if err != nil {
		return "", err
	}
	if err := copyFile(source, target); err != nil {
		return "", err
	}
	return target, nil
}

func safeJoin(root string, parts ...string) (string, error) {
	base, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(append([]string{base}, parts...)...)
	relative, err := filepath.Rel(base, joined)
	if err != nil {
		return "", err
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("产物路径越界")
	}
	return joined, nil
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(target)
		return err
	}
	return out.Close()
}

// ETA is the remaining-time estimate. Fewer than 10 finished samples yields
// 未知 rather than a fabricated number.
type ETA struct {
	Known   bool    `json:"known"`
	Seconds float64 `json:"seconds"`
	Text    string  `json:"text"`
	Samples int     `json:"samples"`
}

// ETA averages the newest 10 completed duration_ms values of one plan.
func (s *RunStore) ETA(ctx context.Context, planID string) (ETA, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT duration_ms FROM zmf_run_tasks
WHERE plan_id = ? AND status = 'done' AND duration_ms IS NOT NULL
ORDER BY finished_at DESC LIMIT 10`, planID)
	if err != nil {
		return ETA{}, fmt.Errorf("读取耗时样本失败: %w", err)
	}
	defer rows.Close()
	var total int64
	var count int
	for rows.Next() {
		var duration int64
		if err := rows.Scan(&duration); err != nil {
			return ETA{}, fmt.Errorf("读取耗时样本失败: %w", err)
		}
		total += duration
		count++
	}
	if err := rows.Err(); err != nil {
		return ETA{}, fmt.Errorf("读取耗时样本失败: %w", err)
	}
	if count < 10 {
		return ETA{Known: false, Text: "未知", Samples: count}, nil
	}
	seconds := float64(total) / float64(count) / 1000
	return ETA{Known: true, Seconds: seconds, Text: formatETA(seconds), Samples: count}, nil
}

func formatETA(seconds float64) string {
	if seconds < 60 {
		return fmt.Sprintf("%.0f 秒", seconds)
	}
	minutes := int(seconds) / 60
	rest := int(seconds) % 60
	return fmt.Sprintf("%d 分 %d 秒", minutes, rest)
}
