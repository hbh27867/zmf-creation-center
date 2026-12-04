package nightrun

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// fake ComfyUI: counts calls, tracks the peak number of in-flight submits and
// records every request body so tests can compare parameters across tasks.
// ---------------------------------------------------------------------------

type fakeComfy struct {
	mu           sync.Mutex
	submitCount  int
	historyCount int
	inFlight     int
	peakInFlight int
	bodies       []ComfySubmit

	submitDelay  time.Duration
	submitErr    func(attempt int) error
	historyReply func(promptID string) (ComfyHistory, error)
	images       []ComfyImage

	// gate, when set, blocks the first Submit until the test releases it. A
	// second concurrent submitter then has an unbounded window to show up, so
	// "one worker" vs "two workers" is decided by structure, not by timing.
	gate *submitGate
}

type submitGate struct {
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func newSubmitGate() *submitGate {
	return &submitGate{entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *submitGate) signal() { g.once.Do(func() { close(g.entered) }) }

func (g *submitGate) open() { close(g.release) }

func (f *fakeComfy) Submit(ctx context.Context, body ComfySubmit) (string, error) {
	f.mu.Lock()
	f.submitCount++
	attempt := f.submitCount
	f.inFlight++
	if f.inFlight > f.peakInFlight {
		f.peakInFlight = f.inFlight
	}
	f.bodies = append(f.bodies, body)
	delay := f.submitDelay
	fail := f.submitErr
	gate := f.gate
	f.mu.Unlock()

	if gate != nil && attempt == 1 {
		gate.signal()
		select {
		case <-gate.release:
		case <-ctx.Done():
		}
	}

	if delay > 0 {
		time.Sleep(delay)
	}

	f.mu.Lock()
	f.inFlight--
	f.mu.Unlock()

	if fail != nil {
		if err := fail(attempt); err != nil {
			return "", err
		}
	}
	return "pid-" + itoa(attempt), nil
}

func (f *fakeComfy) History(ctx context.Context, promptID string) (ComfyHistory, error) {
	_ = ctx
	f.mu.Lock()
	f.historyCount++
	reply := f.historyReply
	images := f.images
	f.mu.Unlock()
	if reply != nil {
		return reply(promptID)
	}
	return ComfyHistory{Found: true, Done: true, Images: images}, nil
}

func (f *fakeComfy) submits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.submitCount
}

func (f *fakeComfy) histories() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.historyCount
}

func (f *fakeComfy) peak() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peakInFlight
}

func (f *fakeComfy) body(index int) ComfySubmit {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[index]
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// ---------------------------------------------------------------------------
// harness
// ---------------------------------------------------------------------------

type stepClock struct {
	mu   sync.Mutex
	base time.Time
	step time.Duration
	n    int
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return c.base.Add(time.Duration(c.n) * c.step)
}

type harness struct {
	t        *testing.T
	store    *RunStore
	client   *fakeComfy
	outDir   string
	comfyDir string
	cfg      SchedulerConfig
	clock    *stepClock
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("创建产物目录: %v", err)
	}
	clock := &stepClock{base: time.Date(2026, 12, 4, 22, 0, 0, 0, time.UTC), step: time.Second}
	store, err := OpenRunStore(filepath.Join(dir, "run.db"), clock.Now)
	if err != nil {
		t.Fatalf("打开夜跑状态库: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	client := &fakeComfy{images: []ComfyImage{{Filename: "out.png"}}}
	return &harness{
		t:      t,
		store:  store,
		client: client,
		outDir: outDir,
		cfg: SchedulerConfig{
			Store:         store,
			Client:        client,
			OutputDir:     outDir,
			Now:           clock.Now,
			Sleep:         func(context.Context, time.Duration) error { return nil },
			DiskFree:      func(string) (int64, error) { return 1 << 40, nil },
			MinFreeBytes:  DefaultMinDiskFreeBytes,
			SubmitTimeout: 5 * time.Second,
			TaskTimeout:   3 * time.Second,
			PollInterval:  time.Millisecond,
			Params:        RenderParams{Megapixels: 2, Steps: 20},
		},
		clock: clock,
	}
}

func (h *harness) seed(planID string, count int) []string {
	h.t.Helper()
	keys := make([]string, 0, count)
	for i := 0; i < count; i++ {
		jobID := "job-" + itoa(i+1)
		task := RunTask{
			IdemKey:      IdemKey(jobID, int64(100+i)),
			PlanID:       planID,
			JobID:        jobID,
			Seed:         int64(100 + i),
			RenderLine:   "Style: cinematic film-still; Subject: 女剑客; Lighting: 暖金",
			NegativeFull: "2D anime, text",
			Status:       TaskQueued,
		}
		if err := h.store.SaveTask(context.Background(), task); err != nil {
			h.t.Fatalf("写入任务: %v", err)
		}
		keys = append(keys, task.IdemKey)
	}
	return keys
}

func (h *harness) scheduler() *Scheduler {
	h.t.Helper()
	s, err := NewScheduler(h.cfg)
	if err != nil {
		h.t.Fatalf("构造调度器: %v", err)
	}
	return s
}

// fillProbe counts how many tasks the fill loop actually considered for
// execution. Run calls DiskFree once per task that passed the status filter, so
// this count is the observable difference between "skipped" and "enqueued": a
// done/unknown task that wrongly enters the queue cannot change any status
// (the state machine rejects done->submitting), but it does reach this check.
type fillProbe struct {
	mu sync.Mutex
	n  int
}

func (p *fillProbe) DiskFree(string) (int64, error) {
	p.mu.Lock()
	p.n++
	p.mu.Unlock()
	return 1 << 40, nil
}

func (p *fillProbe) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}

func (h *harness) status(key string) TaskStatus {
	h.t.Helper()
	task, ok, err := h.store.GetTask(context.Background(), key)
	if err != nil {
		h.t.Fatalf("读取任务: %v", err)
	}
	if !ok {
		h.t.Fatalf("任务 %s 不存在", key)
	}
	return task.Status
}

// ---------------------------------------------------------------------------
// T-P5-01 .. T-P5-12
// ---------------------------------------------------------------------------

func TestSchedulerSerialOnly(t *testing.T) {
	h := newHarness(t)
	// Block the first submit. While it is blocked a second worker (if any) has
	// unlimited time to pick up the next task and enter Submit, so the peak
	// in-flight count is decided by the worker count, not by how fast this
	// machine writes SQLite. A plain submitDelay was not enough: the state
	// write (~9ms) could outlast a short delay and hide the overlap.
	gate := newSubmitGate()
	h.client.gate = gate
	h.seed("plan-serial", 4)
	scheduler := h.scheduler()

	finished := make(chan error, 1)
	var summary RunSummary
	go func() {
		var err error
		summary, err = scheduler.Run(context.Background(), "plan-serial")
		finished <- err
	}()

	select {
	case <-gate.entered:
	case <-time.After(10 * time.Second):
		t.Fatalf("调度器没有进入第一次提交")
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	for h.client.peak() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	peak := h.client.peak()
	gate.open()

	if err := <-finished; err != nil {
		t.Fatalf("Run: %v", err)
	}
	if peak != 1 {
		t.Fatalf("在飞任务峰值 = %d, want 1（必须串行）", peak)
	}
	if h.client.submits() != 4 {
		t.Fatalf("提交次数 = %d, want 4", h.client.submits())
	}
	if summary.Completed != 4 {
		t.Fatalf("完成数 = %d, want 4", summary.Completed)
	}
}

func TestIdempotentSkipsDone(t *testing.T) {
	h := newHarness(t)
	probe := &fillProbe{}
	h.cfg.DiskFree = probe.DiskFree
	keys := h.seed("plan-idem", 2)
	if err := h.store.UpdateStatus(context.Background(), keys[1], TaskSubmitting, TaskPatch{}); err != nil {
		t.Fatalf("提交态: %v", err)
	}
	prompt := "pid-done"
	if err := h.store.UpdateStatus(context.Background(), keys[1], TaskAccepted, TaskPatch{PromptID: &prompt}); err != nil {
		t.Fatalf("接受态: %v", err)
	}
	if err := h.store.UpdateStatus(context.Background(), keys[1], TaskRunning, TaskPatch{}); err != nil {
		t.Fatalf("运行态: %v", err)
	}
	output := filepath.Join(h.outDir, "done.png")
	if err := h.store.UpdateStatus(context.Background(), keys[1], TaskDone, TaskPatch{OutputPath: &output}); err != nil {
		t.Fatalf("完成态: %v", err)
	}
	before, ok, err := h.store.GetTask(context.Background(), keys[1])
	if err != nil || !ok {
		t.Fatalf("读取完成态任务: %v", err)
	}

	if _, err := h.scheduler().Run(context.Background(), "plan-idem"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 1 {
		t.Fatalf("提交次数 = %d, want 1（已 done 的必须跳过）", h.client.submits())
	}
	// 已 done 的任务绝不能进入执行队列。只看提交次数抓不到「放宽 done 过滤」的
	// 变异：done->submitting 会被状态机拒绝，process 首步即返回。填任务循环的
	// 每次磁盘检查是「这个任务确实进了队列」的可观测点，因此这里钉死它。
	if got := probe.calls(); got != 1 {
		t.Fatalf("填新任务时检查了 %d 次磁盘, want 1（done 的任务不该进入执行队列）", got)
	}
	if got := h.status(keys[1]); got != TaskDone {
		t.Fatalf("已完成任务状态被改为 %s", got)
	}
	after, ok, err := h.store.GetTask(context.Background(), keys[1])
	if err != nil || !ok {
		t.Fatalf("复读完成态任务: %v", err)
	}
	if after.OutputPath != before.OutputPath || after.PromptID != before.PromptID {
		t.Fatalf("已完成任务被改写: %#v -> %#v", before, after)
	}
	if after.FinishedAt == nil || before.FinishedAt == nil || !after.FinishedAt.Equal(*before.FinishedAt) {
		t.Fatalf("已完成任务的完成时间被改写: %v -> %v", before.FinishedAt, after.FinishedAt)
	}
}

func TestUnknownNeverResubmits(t *testing.T) {
	h := newHarness(t)
	probe := &fillProbe{}
	h.cfg.DiskFree = probe.DiskFree
	keys := h.seed("plan-unknown", 1)
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskSubmitting, TaskPatch{}); err != nil {
		t.Fatalf("提交态: %v", err)
	}
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskUnknown, TaskPatch{}); err != nil {
		t.Fatalf("不明态: %v", err)
	}

	if _, err := h.scheduler().Run(context.Background(), "plan-unknown"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 0 {
		t.Fatalf("提交次数 = %d, want 0（unknown 绝不重发）", h.client.submits())
	}
	if h.client.histories() != 0 {
		t.Fatalf("查询次数 = %d, want 0", h.client.histories())
	}
	// 同 TestIdempotentSkipsDone：unknown 任务连执行队列都不该进。
	if got := probe.calls(); got != 0 {
		t.Fatalf("填新任务时检查了 %d 次磁盘, want 0（unknown 的任务不该进入执行队列）", got)
	}
	if got := h.status(keys[0]); got != TaskUnknown {
		t.Fatalf("状态 = %s, want unknown", got)
	}
}

func TestTimeoutAfterPromptIdQueries(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-timeout", 1)
	h.client.historyReply = func(string) (ComfyHistory, error) {
		return ComfyHistory{Found: true, Done: false}, nil
	}

	if _, err := h.scheduler().Run(context.Background(), "plan-timeout"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 1 {
		t.Fatalf("提交次数 = %d, want 1（拿到 prompt_id 后不许重发）", h.client.submits())
	}
	if h.client.histories() == 0 {
		t.Fatalf("查询次数 = 0, want ≥1（超时后只查 /history）")
	}
}

func TestOOMNoParamDowngrade(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-oom", 2)
	h.client.submitErr = func(attempt int) error {
		if attempt == 1 {
			return Invalid("COMFY_OOM", "CUDA out of memory")
		}
		return nil
	}

	summary, err := h.scheduler().Run(context.Background(), "plan-oom")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if summary.Failed != 1 || summary.Completed != 1 {
		t.Fatalf("失败/完成 = %d/%d, want 1/1", summary.Failed, summary.Completed)
	}

	first := h.client.body(0)
	second := h.client.body(1)
	firstParams := first.Extra["zmf"].(map[string]any)
	secondParams := second.Extra["zmf"].(map[string]any)
	if firstParams["megapixels"] != secondParams["megapixels"] {
		t.Fatalf("OOM 后 megapixels 被改动: %v → %v", firstParams["megapixels"], secondParams["megapixels"])
	}
	if firstParams["steps"] != secondParams["steps"] {
		t.Fatalf("OOM 后 steps 被改动: %v → %v", firstParams["steps"], secondParams["steps"])
	}
	if secondParams["megapixels"] != 2 || secondParams["steps"] != 20 {
		t.Fatalf("参数被降级: megapixels=%v steps=%v", secondParams["megapixels"], secondParams["steps"])
	}
}

func TestFailedTaskNotBlockBatch(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-failed", 3)
	h.client.submitErr = func(attempt int) error {
		if attempt == 1 {
			return &comfyHTTPError{StatusCode: 400, Body: "invalid prompt"}
		}
		return nil
	}

	summary, err := h.scheduler().Run(context.Background(), "plan-failed")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if summary.Failed != 1 {
		t.Fatalf("失败数 = %d, want 1", summary.Failed)
	}
	if summary.Completed != 2 {
		t.Fatalf("完成数 = %d, want 2（一个失败不许阻塞整批）", summary.Completed)
	}
}

func TestFrozenPlanNotWritten(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-frozen", 1)
	frozenPath := filepath.Join(t.TempDir(), "frozen_plan.json")
	original := []byte(`{"plan_id":"plan-frozen","batch":1}`)
	if err := os.WriteFile(frozenPath, original, 0o644); err != nil {
		t.Fatalf("写入冻结快照: %v", err)
	}
	h.cfg.FrozenPath = frozenPath

	if _, err := h.scheduler().Run(context.Background(), "plan-frozen"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	after, err := os.ReadFile(frozenPath)
	if err != nil {
		t.Fatalf("读取冻结快照: %v", err)
	}
	before := sha256.Sum256(original)
	now := sha256.Sum256(after)
	if hex.EncodeToString(before[:]) != hex.EncodeToString(now[:]) {
		t.Fatalf("frozen_plan.json 被改写")
	}
}

func TestOutputNotOverwritten(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-output", 1)

	comfyDir := filepath.Join(t.TempDir(), "comfy")
	if err := os.MkdirAll(comfyDir, 0o755); err != nil {
		t.Fatalf("创建 ComfyUI 目录: %v", err)
	}
	if err := os.WriteFile(filepath.Join(comfyDir, "out.png"), []byte("new-content"), 0o644); err != nil {
		t.Fatalf("写入新产物: %v", err)
	}
	h.cfg.ComfyOutputDir = comfyDir

	occupied := filepath.Join(h.outDir, "job-1_s100.png")
	if err := os.WriteFile(occupied, []byte("old-content"), 0o644); err != nil {
		t.Fatalf("占用同名产物: %v", err)
	}

	if _, err := h.scheduler().Run(context.Background(), "plan-output"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	kept, err := os.ReadFile(occupied)
	if err != nil {
		t.Fatalf("读取原产物: %v", err)
	}
	if string(kept) != "old-content" {
		t.Fatalf("原产物被覆盖: %q", string(kept))
	}
	rotated := filepath.Join(h.outDir, "job-1_s100_r2.png")
	fresh, err := os.ReadFile(rotated)
	if err != nil {
		t.Fatalf("未生成 _r2 产物: %v", err)
	}
	if string(fresh) != "new-content" {
		t.Fatalf("_r2 产物内容 = %q", string(fresh))
	}
}

func TestResumeFromCheckpoint(t *testing.T) {
	h := newHarness(t)
	keys := h.seed("plan-resume", 3)
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskSubmitting, TaskPatch{}); err != nil {
		t.Fatalf("提交态: %v", err)
	}
	prompt := "pid-resume"
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskAccepted, TaskPatch{PromptID: &prompt}); err != nil {
		t.Fatalf("接受态: %v", err)
	}
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskRunning, TaskPatch{}); err != nil {
		t.Fatalf("运行态: %v", err)
	}
	output := filepath.Join(h.outDir, "resume.png")
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskDone, TaskPatch{OutputPath: &output}); err != nil {
		t.Fatalf("完成态: %v", err)
	}

	if _, err := h.scheduler().Run(context.Background(), "plan-resume"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 2 {
		t.Fatalf("提交次数 = %d, want 2（只跑未完成）", h.client.submits())
	}
}

func TestHeartbeatWritten(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-beat", 1)
	beatPath := filepath.Join(t.TempDir(), "heartbeat.json")
	h.cfg.HeartbeatPath = beatPath

	if _, err := h.scheduler().Run(context.Background(), "plan-beat"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	raw, err := os.ReadFile(beatPath)
	if err != nil {
		t.Fatalf("心跳文件不存在: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("心跳文件不是合法 JSON: %v", err)
	}
	if payload["plan_id"] != "plan-beat" {
		t.Fatalf("心跳 plan_id = %v", payload["plan_id"])
	}
	if _, ok := payload["updated_at"]; !ok {
		t.Fatalf("心跳缺少 updated_at: %s", string(raw))
	}
}

func TestEtaUnknownWhenInsufficient(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for i := 0; i < 9; i++ {
		_, err := h.store.db.ExecContext(ctx, `INSERT INTO zmf_run_tasks
(idem_key, plan_id, job_id, seed, render_line, negative_full, status, duration_ms, finished_at)
VALUES (?,?,?,?,?,?,?,?,?)`,
			IdemKey("job-e"+itoa(i), int64(i)), "plan-eta", "job-e"+itoa(i), int64(i),
			"line", "neg", string(TaskDone), int64(30000+i*100),
			time.Now().UTC().Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano))
		if err != nil {
			t.Fatalf("插入耗时样本: %v", err)
		}
	}

	eta, err := h.store.ETA(ctx, "plan-eta")
	if err != nil {
		t.Fatalf("ETA: %v", err)
	}
	if eta.Known {
		t.Fatalf("样本 %d < 10 时 ETA 不应已知", eta.Samples)
	}
	if eta.Text != "未知" {
		t.Fatalf("ETA 文案 = %q, want 未知", eta.Text)
	}
}

func TestDiskLowPausesFill(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-disk", 3)
	h.cfg.DiskFree = func(string) (int64, error) { return 1 << 30, nil }

	summary, err := h.scheduler().Run(context.Background(), "plan-disk")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !summary.Paused {
		t.Fatalf("磁盘不足时 summary.Paused = false")
	}
	if h.client.submits() != 0 {
		t.Fatalf("磁盘不足仍提交了 %d 次", h.client.submits())
	}

	events, err := h.store.Events(context.Background(), "plan-disk", 20)
	if err != nil {
		t.Fatalf("读取事件: %v", err)
	}
	found := false
	for _, event := range events {
		if event.EventType == "disk_low" {
			found = true
			if !strings.Contains(event.Detail, "plan-disk") {
				t.Fatalf("disk_low 事件缺少 plan_id: %s", event.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("未写入 disk_low 事件")
	}
}

func TestReconcileReportsMissingAndOrphan(t *testing.T) {
	h := newHarness(t)
	keys := h.seed("plan-recon", 2)

	missing := filepath.Join(h.outDir, "gone.png")
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskSubmitting, TaskPatch{}); err != nil {
		t.Fatalf("提交态: %v", err)
	}
	prompt := "pid-recon"
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskAccepted, TaskPatch{PromptID: &prompt}); err != nil {
		t.Fatalf("接受态: %v", err)
	}
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskRunning, TaskPatch{}); err != nil {
		t.Fatalf("运行态: %v", err)
	}
	if err := h.store.UpdateStatus(context.Background(), keys[0], TaskDone, TaskPatch{OutputPath: &missing}); err != nil {
		t.Fatalf("完成态: %v", err)
	}
	if err := os.WriteFile(filepath.Join(h.outDir, "stray.png"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入孤儿产物: %v", err)
	}

	report, err := h.store.Reconcile(context.Background(), "plan-recon", h.outDir)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(report.MissingArtifacts) != 1 || report.MissingArtifacts[0] != keys[0] {
		t.Fatalf("缺失产物 = %v, want [%s]", report.MissingArtifacts, keys[0])
	}
	if len(report.OrphanArtifacts) != 1 || report.OrphanArtifacts[0] != "stray.png" {
		t.Fatalf("孤儿产物 = %v, want [stray.png]", report.OrphanArtifacts)
	}
	if report.Planned != 2 || report.Completed != 1 || report.Queued != 1 {
		t.Fatalf("计数 = planned %d completed %d queued %d", report.Planned, report.Completed, report.Queued)
	}
	if got := h.status(keys[0]); got != TaskDone {
		t.Fatalf("对账改动了任务状态: %s", got)
	}
}

func TestTransitionRejectsIllegal(t *testing.T) {
	task := &RunTask{IdemKey: "x#s1", Status: TaskDone}
	if err := TransitionTask(task, TaskRunning, time.Now()); err == nil {
		t.Fatalf("done → running 应被拒绝")
	}
	if task.Status != TaskDone {
		t.Fatalf("非法转换改动了状态: %s", task.Status)
	}
}
