package nightrun

// P7-FIX1：为高风险文件 scheduler.go / reconcile.go 补测试，把语句覆盖率提到
// ≥80%。只补测试，不改生产行为；所有 HTTP 交互都打在 httptest 本地回环桩上，
// 不连真实 ComfyUI。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newTestComfy 起一个只回固定状态码/响应体的本地桩。
func newTestComfy(t *testing.T, status int, body string) *HTTPComfy {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	client, err := NewHTTPComfy(srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("NewHTTPComfy: %v", err)
	}
	return client
}

func TestHTTPComfySubmit(t *testing.T) {
	var received map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prompt" {
			t.Errorf("路径 = %s, want /prompt", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("解析请求体: %v", err)
		}
		_, _ = w.Write([]byte(`{"prompt_id":"pid-http"}`))
	}))
	defer srv.Close()

	client, err := NewHTTPComfy(srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("NewHTTPComfy: %v", err)
	}
	id, err := client.Submit(context.Background(), ComfySubmit{Prompt: map[string]any{"2": "x"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if id != "pid-http" {
		t.Fatalf("prompt_id = %q, want pid-http", id)
	}
	if received["client_id"] != "zmf-nightrun" {
		t.Fatalf("空 client_id 未被补齐: %v", received["client_id"])
	}
}

func TestHTTPComfySubmitFailures(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"非 200", http.StatusInternalServerError, "boom", "ComfyUI 返回 500"},
		{"回执不是 JSON", http.StatusOK, "not-json", "回执无效"},
		{"缺少 prompt_id", http.StatusOK, `{}`, "未返回 prompt_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestComfy(t, tc.status, tc.body)
			_, err := client.Submit(context.Background(), ComfySubmit{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误 = %v, want 含 %q", err, tc.want)
			}
		})
	}

	t.Run("连接失败", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := srv.URL
		srv.Close()
		client, err := NewHTTPComfy(url, &http.Client{Timeout: time.Second})
		if err != nil {
			t.Fatalf("NewHTTPComfy: %v", err)
		}
		if _, err := client.Submit(context.Background(), ComfySubmit{}); err == nil {
			t.Fatalf("连接关闭的桩时 Submit 应报错")
		}
	})

	t.Run("请求无法构造", func(t *testing.T) {
		client := &HTTPComfy{baseURL: "://bad", client: &http.Client{}}
		if _, err := client.Submit(context.Background(), ComfySubmit{}); err == nil {
			t.Fatalf("非法 baseURL 时 Submit 应报错")
		}
		if _, err := client.History(context.Background(), "pid"); err == nil {
			t.Fatalf("非法 baseURL 时 History 应报错")
		}
	})
}

func TestNewHTTPComfyValidation(t *testing.T) {
	if _, err := NewHTTPComfy("   ", nil); err == nil {
		t.Fatalf("空地址应报错")
	}
	if _, err := NewHTTPComfy("http://example.com:8188", nil); err == nil {
		t.Fatalf("非回环地址应报错")
	}
	if _, err := NewHTTPComfy("ftp://127.0.0.1", nil); err == nil {
		t.Fatalf("非 http(s) 应报错")
	}
	client, err := NewHTTPComfy("http://127.0.0.1:8188/", nil)
	if err != nil {
		t.Fatalf("合法回环地址: %v", err)
	}
	if client.client == nil {
		t.Fatalf("nil http.Client 未被默认")
	}
	if strings.HasSuffix(client.baseURL, "/") {
		t.Fatalf("baseURL 未去掉结尾斜杠: %q", client.baseURL)
	}
}

func TestHTTPComfyHistory(t *testing.T) {
	payload := `{"pid-1":{"status":{"completed":true,"status_str":"success","messages":[]},` +
		`"outputs":{"9":{"images":[{"filename":"a.png","subfolder":"sub","type":"output"},` +
		`{"filename":"b.png","type":"temp"}]}}}}`
	client := newTestComfy(t, http.StatusOK, payload)
	history, err := client.History(context.Background(), "pid-1")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if !history.Found || !history.Done || history.Error != "" {
		t.Fatalf("history = %+v, want found+done 无错误", history)
	}
	if len(history.Images) != 1 || history.Images[0].Filename != "a.png" {
		t.Fatalf("images = %+v, want 只保留 output 类型", history.Images)
	}

	if history, err := newTestComfy(t, http.StatusNotFound, "").History(context.Background(), "pid-1"); err != nil || history.Found {
		t.Fatalf("404 时 history = %+v, err = %v, want 未找到且不报错", history, err)
	}

	if history, err := newTestComfy(t, http.StatusOK, `{"other":{}}`).History(context.Background(), "pid-1"); err != nil || history.Found {
		t.Fatalf("回执缺少该 prompt_id 时 history = %+v, err = %v", history, err)
	}

	if _, err := newTestComfy(t, http.StatusInternalServerError, "boom").History(context.Background(), "pid-1"); err == nil {
		t.Fatalf("非 200 时 History 应报错")
	}
	if _, err := newTestComfy(t, http.StatusOK, "not-json").History(context.Background(), "pid-1"); err == nil {
		t.Fatalf("非法 JSON 时 History 应报错")
	}

	oom := `{"pid-1":{"status":{"completed":true,"status_str":"error",` +
		`"messages":[{"type":"execution_error","data":{"exception_message":"CUDA out of memory"}}]},` +
		`"outputs":{}}}`
	history, err = newTestComfy(t, http.StatusOK, oom).History(context.Background(), "pid-1")
	if err != nil || history.Error != "OOM: 显存不足" {
		t.Fatalf("OOM 回执 history = %+v, err = %v", history, err)
	}

	plainError := `{"pid-1":{"status":{"completed":true,"status_str":"error","messages":[]},"outputs":{}}}`
	history, err = newTestComfy(t, http.StatusOK, plainError).History(context.Background(), "pid-1")
	if err != nil || history.Error != "执行失败" {
		t.Fatalf("错误回执 history = %+v, err = %v", history, err)
	}
}

func TestTimeoutAndRejectHelpers(t *testing.T) {
	if isTimeout(nil) {
		t.Fatalf("nil 不算超时")
	}
	if !isTimeout(context.DeadlineExceeded) || !isTimeout(context.Canceled) {
		t.Fatalf("context 超时/取消应算超时")
	}
	if !isTimeout(&net.DNSError{Err: "i/o timeout", IsTimeout: true}) {
		t.Fatalf("net.Error 超时应算超时")
	}
	if isTimeout(errors.New("boom")) {
		t.Fatalf("普通错误不算超时")
	}

	if !containsOOM("CUDA OOM") {
		t.Fatalf("大写 OOM token 应被识别")
	}
	if containsOOM("all good") {
		t.Fatalf("无 OOM 字样时不应误判")
	}

	if !isDefiniteReject(&comfyHTTPError{StatusCode: http.StatusBadRequest}) {
		t.Fatalf("400 应算明确拒绝")
	}
	if isDefiniteReject(&comfyHTTPError{StatusCode: http.StatusRequestTimeout}) {
		t.Fatalf("408 不算明确拒绝")
	}
	if isDefiniteReject(&comfyHTTPError{StatusCode: http.StatusTooManyRequests}) {
		t.Fatalf("429 不算明确拒绝")
	}
	if isDefiniteReject(errors.New("boom")) || isDefiniteReject(nil) {
		t.Fatalf("非 HTTP 错误不算明确拒绝")
	}

	if got := string(joinMessages([]json.RawMessage{json.RawMessage(`{"a":1}`), json.RawMessage(`{"b":2}`)})); got != "{\"a\":1}\n{\"b\":2}\n" {
		t.Fatalf("joinMessages = %q", got)
	}
}

func TestNewSchedulerDefaultsAndErrors(t *testing.T) {
	h := newHarness(t)
	if _, err := NewScheduler(SchedulerConfig{}); err == nil {
		t.Fatalf("缺少 Store 应报错")
	}
	if _, err := NewScheduler(SchedulerConfig{Store: h.store}); err == nil {
		t.Fatalf("缺少 Client 应报错")
	}
	if _, err := NewScheduler(SchedulerConfig{Store: h.store, Client: h.client}); err == nil {
		t.Fatalf("缺少 OutputDir 应报错")
	}

	scheduler, err := NewScheduler(SchedulerConfig{
		Store:     h.store,
		Client:    h.client,
		OutputDir: filepath.Join(t.TempDir(), "out"),
	})
	if err != nil {
		t.Fatalf("零值配置应被补齐: %v", err)
	}
	cfg := scheduler.cfg
	if cfg.MinFreeBytes != DefaultMinDiskFreeBytes ||
		cfg.SubmitTimeout != DefaultSubmitTimeout ||
		cfg.TaskTimeout != DefaultTaskTimeout ||
		cfg.PollInterval != DefaultPollInterval ||
		cfg.HeartbeatInterval != DefaultHeartbeatInterval ||
		cfg.MaxSubmitAttempts != DefaultMaxSubmitAttempts {
		t.Fatalf("默认值未补齐: %+v", cfg)
	}
	if cfg.Now == nil || cfg.Sleep == nil || cfg.DiskFree == nil {
		t.Fatalf("函数型默认值未补齐: %+v", cfg)
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入占位文件: %v", err)
	}
	if _, err := NewScheduler(SchedulerConfig{
		Store:     h.store,
		Client:    h.client,
		OutputDir: filepath.Join(blocker, "out"),
	}); err == nil {
		t.Fatalf("产物目录无法创建时应报错")
	}
}

func TestSchedulerStopBeforeFill(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-stop", 2)
	scheduler := h.scheduler()
	scheduler.Stop()

	summary, err := scheduler.Run(context.Background(), "plan-stop")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 0 {
		t.Fatalf("Stop 后仍提交了 %d 次", h.client.submits())
	}
	if summary.Queued != 2 {
		t.Fatalf("queued = %d, want 2", summary.Queued)
	}
}

func TestRunValidationAndFrozenErrors(t *testing.T) {
	h := newHarness(t)
	scheduler := h.scheduler()
	if _, err := scheduler.Run(context.Background(), ""); err == nil {
		t.Fatalf("空 plan_id 应报错")
	}

	h.cfg.FrozenPath = filepath.Join(t.TempDir(), "missing.json")
	if _, err := h.scheduler().Run(context.Background(), "plan-frozen-x"); err == nil {
		t.Fatalf("冻结快照缺失应报错")
	}

	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("not-json"), 0o644); err != nil {
		t.Fatalf("写入坏快照: %v", err)
	}
	h.cfg.FrozenPath = bad
	if _, err := h.scheduler().Run(context.Background(), "plan-frozen-x"); err == nil {
		t.Fatalf("冻结快照不是 JSON 应报错")
	}

	mismatch := filepath.Join(t.TempDir(), "mismatch.json")
	if err := os.WriteFile(mismatch, []byte(`{"plan_id":"other"}`), 0o644); err != nil {
		t.Fatalf("写入不匹配快照: %v", err)
	}
	h.cfg.FrozenPath = mismatch
	if _, err := h.scheduler().Run(context.Background(), "plan-frozen-x"); err == nil {
		t.Fatalf("冻结快照不属于该计划应报错")
	}

	match := filepath.Join(t.TempDir(), "match.json")
	if err := os.WriteFile(match, []byte(`{"plan_id":"plan-frozen-ok"}`), 0o644); err != nil {
		t.Fatalf("写入匹配快照: %v", err)
	}
	h.cfg.FrozenPath = match
	h.seed("plan-frozen-ok", 1)
	if _, err := h.scheduler().Run(context.Background(), "plan-frozen-ok"); err != nil {
		t.Fatalf("快照匹配时 Run 不应报错: %v", err)
	}
}

func TestRunReportsStoreError(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-closed", 1)
	scheduler := h.scheduler()
	if err := h.store.Close(); err != nil {
		t.Fatalf("关闭状态库: %v", err)
	}
	if _, err := scheduler.Run(context.Background(), "plan-closed"); err == nil {
		t.Fatalf("状态库关闭后 Run 应报错")
	}
}

func TestProcessHistoryFailureBranches(t *testing.T) {
	t.Run("完成但带错误", func(t *testing.T) {
		h := newHarness(t)
		h.seed("plan-hist-err", 1)
		h.client.historyReply = func(string) (ComfyHistory, error) {
			return ComfyHistory{Found: true, Done: true, Error: "执行失败"}, nil
		}
		summary, err := h.scheduler().Run(context.Background(), "plan-hist-err")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if summary.Failed != 1 {
			t.Fatalf("failed = %d, want 1", summary.Failed)
		}
	})

	t.Run("完成但没有产物", func(t *testing.T) {
		h := newHarness(t)
		h.seed("plan-no-image", 1)
		h.client.images = nil
		summary, err := h.scheduler().Run(context.Background(), "plan-no-image")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if summary.Failed != 1 {
			t.Fatalf("failed = %d, want 1", summary.Failed)
		}
	})

	t.Run("接管产物失败", func(t *testing.T) {
		h := newHarness(t)
		h.seed("plan-adopt-err", 1)
		comfyDir := filepath.Join(t.TempDir(), "comfy")
		if err := os.MkdirAll(comfyDir, 0o755); err != nil {
			t.Fatalf("创建 ComfyUI 目录: %v", err)
		}
		h.cfg.ComfyOutputDir = comfyDir
		h.client.images = []ComfyImage{{Filename: "../escape.png"}}
		summary, err := h.scheduler().Run(context.Background(), "plan-adopt-err")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if summary.Failed != 1 {
			t.Fatalf("failed = %d, want 1（越界产物必须失败）", summary.Failed)
		}
	})

	t.Run("轮询被中断", func(t *testing.T) {
		h := newHarness(t)
		h.seed("plan-poll-err", 1)
		h.client.historyReply = func(string) (ComfyHistory, error) {
			return ComfyHistory{Found: true, Done: false}, nil
		}
		h.cfg.Sleep = func(context.Context, time.Duration) error { return context.Canceled }
		summary, err := h.scheduler().Run(context.Background(), "plan-poll-err")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if summary.Unknown != 1 {
			t.Fatalf("unknown = %d, want 1", summary.Unknown)
		}
	})
}

func TestSettleUnknownBranches(t *testing.T) {
	seedUnknown := func(t *testing.T, h *harness, planID string) string {
		t.Helper()
		keys := h.seed(planID, 1)
		if err := h.store.UpdateStatus(context.Background(), keys[0], TaskSubmitting, TaskPatch{}); err != nil {
			t.Fatalf("提交态: %v", err)
		}
		prompt := "pid-unknown"
		if err := h.store.UpdateStatus(context.Background(), keys[0], TaskUnknown, TaskPatch{PromptID: &prompt}); err != nil {
			t.Fatalf("不明态: %v", err)
		}
		return keys[0]
	}

	cases := []struct {
		name  string
		setup func(t *testing.T, h *harness)
		want  TaskStatus
	}{
		{"查询出错", func(t *testing.T, h *harness) {
			h.client.historyReply = func(string) (ComfyHistory, error) { return ComfyHistory{}, errors.New("boom") }
		}, TaskUnknown},
		{"远端还没结果", func(t *testing.T, h *harness) {
			h.client.historyReply = func(string) (ComfyHistory, error) {
				return ComfyHistory{Found: true, Done: false}, nil
			}
		}, TaskUnknown},
		{"远端报错", func(t *testing.T, h *harness) {
			h.client.historyReply = func(string) (ComfyHistory, error) {
				return ComfyHistory{Found: true, Done: true, Error: "执行失败"}, nil
			}
		}, TaskUnknown},
		{"完成但没有产物", func(t *testing.T, h *harness) {
			h.client.images = nil
		}, TaskUnknown},
		{"接管失败", func(t *testing.T, h *harness) {
			comfyDir := filepath.Join(t.TempDir(), "comfy")
			if err := os.MkdirAll(comfyDir, 0o755); err != nil {
				t.Fatalf("创建 ComfyUI 目录: %v", err)
			}
			h.cfg.ComfyOutputDir = comfyDir
			h.client.images = []ComfyImage{{Filename: "../escape.png"}}
		}, TaskUnknown},
		{"成功接管", func(t *testing.T, h *harness) {}, TaskDone},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			key := seedUnknown(t, h, "plan-settle")
			tc.setup(t, h)

			summary, err := h.scheduler().Run(context.Background(), "plan-settle")
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if h.client.submits() != 0 {
				t.Fatalf("接管路径绝不允许重发，实际提交 %d 次", h.client.submits())
			}
			if h.client.histories() == 0 {
				t.Fatalf("接管必须先查询 /history")
			}
			if got := h.status(key); got != tc.want {
				t.Fatalf("状态 = %s, want %s", got, tc.want)
			}
			if tc.want == TaskDone && summary.Completed != 1 {
				t.Fatalf("completed = %d, want 1", summary.Completed)
			}
			events, err := h.store.Events(context.Background(), "plan-settle", 0)
			if err != nil {
				t.Fatalf("读取事件: %v", err)
			}
			settled := false
			for _, event := range events {
				if event.EventType == "task_settled" {
					settled = true
				}
			}
			if settled != (tc.want == TaskDone) {
				t.Fatalf("task_settled 事件 = %v, want %v", settled, tc.want == TaskDone)
			}
		})
	}
}

// TestSubmitTimeoutRetriesBeforePromptID 守住「提交前超时允许重试」这条纪律。
//
// 依据《最终施工方案》P5 执行纪律：提交前超时（还没拿到 prompt_id）→ 可以重试；
// 只有「已获得 prompt_id 后超时」才只查询、不重发（见 TestTimeoutAfterPromptIdQueries）。
// 因此这里断言第一次 /prompt 超时会再发一次，而不是把任务直接落成 unknown。
func TestSubmitTimeoutRetriesBeforePromptID(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-retry", 1)
	h.client.submitErr = func(attempt int) error {
		if attempt == 1 {
			return context.DeadlineExceeded
		}
		return nil
	}

	summary, err := h.scheduler().Run(context.Background(), "plan-retry")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 2 {
		t.Fatalf("提交次数 = %d, want 2（提交前超时允许重试）", h.client.submits())
	}
	if summary.Completed != 1 {
		t.Fatalf("completed = %d, want 1", summary.Completed)
	}

	events, err := h.store.Events(context.Background(), "plan-retry", 0)
	if err != nil {
		t.Fatalf("读取事件: %v", err)
	}
	found := false
	for _, event := range events {
		if event.EventType == "submit_retry" && strings.Contains(event.Detail, `"attempt":1`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少 submit_retry 事件: %+v", events)
	}
}

func TestSubmitAllAttemptsTimeoutLeavesUnknown(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-retry-dead", 1)
	h.client.submitErr = func(int) error { return context.DeadlineExceeded }

	summary, err := h.scheduler().Run(context.Background(), "plan-retry-dead")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.client.submits() != 2 {
		t.Fatalf("提交次数 = %d, want 2（最多两次尝试）", h.client.submits())
	}
	if summary.Unknown != 1 {
		t.Fatalf("unknown = %d, want 1", summary.Unknown)
	}
	task, ok, err := h.store.GetTask(context.Background(), IdemKey("job-1", 100))
	if err != nil || !ok {
		t.Fatalf("读取任务: %v", err)
	}
	if task.Status != TaskUnknown || !strings.Contains(task.ErrorReason, "只对账不重发") {
		t.Fatalf("任务 = %+v, want unknown 且理由为只对账不重发", task)
	}
}

type emptyPromptClient struct{ submits int }

func (c *emptyPromptClient) Submit(context.Context, ComfySubmit) (string, error) {
	c.submits++
	return "", nil
}

func (c *emptyPromptClient) History(context.Context, string) (ComfyHistory, error) {
	return ComfyHistory{}, nil
}

func TestSubmitEmptyPromptIDLeavesUnknown(t *testing.T) {
	h := newHarness(t)
	client := &emptyPromptClient{}
	h.cfg.Client = client
	h.seed("plan-empty-pid", 1)

	summary, err := h.scheduler().Run(context.Background(), "plan-empty-pid")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if client.submits != 1 {
		t.Fatalf("提交次数 = %d, want 1（空回执不是超时，不重试）", client.submits)
	}
	if summary.Unknown != 1 {
		t.Fatalf("unknown = %d, want 1", summary.Unknown)
	}
}

func TestBeatThrottleAndWriteErrors(t *testing.T) {
	h := newHarness(t)
	beatPath := filepath.Join(t.TempDir(), "heartbeat.json")
	h.cfg.HeartbeatPath = beatPath
	scheduler := h.scheduler()
	task := RunTask{PlanID: "plan-beat", JobID: "job-1", IdemKey: "job-1#s100"}

	scheduler.beat(task, TaskSubmitting, true)
	first, err := os.ReadFile(beatPath)
	if err != nil {
		t.Fatalf("首次心跳未写入: %v", err)
	}
	if !strings.Contains(string(first), `"status":"submitting"`) {
		t.Fatalf("首次心跳内容 = %s", string(first))
	}

	// 间隔内非强制心跳必须被节流：文件内容保持第一次的提交态。
	scheduler.beat(task, TaskRunning, false)
	second, err := os.ReadFile(beatPath)
	if err != nil {
		t.Fatalf("读取心跳: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("心跳在间隔内被重复写入: %s -> %s", string(first), string(second))
	}

	// 强制心跳必须覆盖。
	scheduler.beat(task, TaskRunning, true)
	third, err := os.ReadFile(beatPath)
	if err != nil {
		t.Fatalf("读取心跳: %v", err)
	}
	if !strings.Contains(string(third), `"status":"running"`) {
		t.Fatalf("强制心跳未更新状态: %s", string(third))
	}

	// 目录无法创建：把心跳文件放到普通文件下面，只能静默放弃，不能 panic。
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入占位文件: %v", err)
	}
	h.cfg.HeartbeatPath = filepath.Join(blocker, "heartbeat.json")
	h.scheduler().beat(task, TaskSubmitting, true)

	// 重命名失败：目标是已存在的目录。
	dirTarget := filepath.Join(t.TempDir(), "heartbeat-dir")
	if err := os.MkdirAll(dirTarget, 0o755); err != nil {
		t.Fatalf("创建目标目录: %v", err)
	}
	h.cfg.HeartbeatPath = dirTarget
	h.scheduler().beat(task, TaskSubmitting, true)
	if info, err := os.Stat(dirTarget); err != nil || !info.IsDir() {
		t.Fatalf("心跳重命名失败后目录被破坏: %v", err)
	}
}

func TestNextOutputPathExhausted(t *testing.T) {
	h := newHarness(t)
	for round := 1; round <= 100; round++ {
		name := "job-x_s7.png"
		if round > 1 {
			name = fmt.Sprintf("job-x_s7_r%d.png", round)
		}
		if err := os.WriteFile(filepath.Join(h.outDir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("占用同名产物: %v", err)
		}
	}
	if _, err := h.scheduler().nextOutputPath("job-x", 7); err == nil {
		t.Fatalf("100 个同名产物后应报错")
	}
}

func TestSanitizeFileNameFallback(t *testing.T) {
	if got := sanitizeFileName(""); got != "task" {
		t.Fatalf("空文件名回退 = %q, want task", got)
	}
	if got := sanitizeFileName("a/b c"); got != "a_b_c" {
		t.Fatalf("非法字符 = %q, want a_b_c", got)
	}
}

func TestCopyFileErrors(t *testing.T) {
	dir := t.TempDir()
	if err := copyFile(filepath.Join(dir, "missing.png"), filepath.Join(dir, "out.png")); err == nil {
		t.Fatalf("源文件不存在时 copyFile 应报错")
	}
	source := filepath.Join(dir, "source.png")
	if err := os.WriteFile(source, []byte("new"), 0o644); err != nil {
		t.Fatalf("写入源文件: %v", err)
	}
	occupied := filepath.Join(dir, "occupied.png")
	if err := os.WriteFile(occupied, []byte("old"), 0o644); err != nil {
		t.Fatalf("写入已存在目标: %v", err)
	}
	if err := copyFile(source, occupied); err == nil {
		t.Fatalf("目标已存在时 copyFile 必须报错，不许覆盖")
	}
	if raw, err := os.ReadFile(occupied); err != nil || string(raw) != "old" {
		t.Fatalf("已存在目标被改写: %q, %v", string(raw), err)
	}
}

func TestEtaKnownAndFormat(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		_, err := h.store.db.ExecContext(ctx, `INSERT INTO zmf_run_tasks
(idem_key, plan_id, job_id, seed, render_line, negative_full, status, duration_ms, finished_at)
VALUES (?,?,?,?,?,?,?,?,?)`,
			IdemKey("job-k"+itoa(i), int64(i)), "plan-eta-known", "job-k"+itoa(i), int64(i),
			"line", "neg", string(TaskDone), int64(30000),
			time.Now().UTC().Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano))
		if err != nil {
			t.Fatalf("插入耗时样本: %v", err)
		}
	}

	eta, err := h.store.ETA(ctx, "plan-eta-known")
	if err != nil {
		t.Fatalf("ETA: %v", err)
	}
	if !eta.Known || eta.Samples != 10 || eta.Seconds != 30 {
		t.Fatalf("ETA = %+v, want known/10/30", eta)
	}
	if eta.Text != "30 秒" {
		t.Fatalf("ETA 文案 = %q, want 30 秒", eta.Text)
	}

	if got := formatETA(45); got != "45 秒" {
		t.Fatalf("formatETA(45) = %q", got)
	}
	if got := formatETA(125); got != "2 分 5 秒" {
		t.Fatalf("formatETA(125) = %q", got)
	}
}

func TestReconcileStatusBranches(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	if _, err := h.store.Reconcile(ctx, "", h.outDir); err == nil {
		t.Fatalf("空 plan_id 应报错")
	}
	if _, err := h.store.Reconcile(ctx, "plan-recon-b", "   "); err == nil {
		t.Fatalf("空产物目录应报错")
	}

	mustStatus := func(key string, steps ...TaskStatus) {
		t.Helper()
		for _, status := range steps {
			if err := h.store.UpdateStatus(ctx, key, status, TaskPatch{}); err != nil {
				t.Fatalf("状态转换 %s: %v", status, err)
			}
		}
	}

	keys := h.seed("plan-recon-b", 5)
	mustStatus(keys[0], TaskSubmitting, TaskFailed)
	mustStatus(keys[1], TaskSubmitting, TaskUnknown)
	mustStatus(keys[2], TaskSkipped)
	prompt := "pid-recon-b"
	if err := h.store.UpdateStatus(ctx, keys[3], TaskSubmitting, TaskPatch{}); err != nil {
		t.Fatalf("提交态: %v", err)
	}
	if err := h.store.UpdateStatus(ctx, keys[3], TaskAccepted, TaskPatch{PromptID: &prompt}); err != nil {
		t.Fatalf("接受态: %v", err)
	}
	mustStatus(keys[3], TaskRunning, TaskDone)
	// keys[4] 保持 queued。

	report, err := h.store.Reconcile(ctx, "plan-recon-b", h.outDir)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if report.Planned != 5 || report.Completed != 1 || report.Failed != 1 ||
		report.Unknown != 1 || report.Skipped != 1 || report.Queued != 1 {
		t.Fatalf("计数 = %+v, want 5/1/1/1/1/1", report)
	}
	if len(report.MissingArtifacts) != 1 || report.MissingArtifacts[0] != keys[3] {
		t.Fatalf("缺失产物 = %v, want [%s]（done 但没有产物路径）", report.MissingArtifacts, keys[3])
	}

	// 产物目录不存在：只返回计数，不报错。
	missingDir := filepath.Join(t.TempDir(), "nope")
	report, err = h.store.Reconcile(ctx, "plan-recon-b", missingDir)
	if err != nil {
		t.Fatalf("产物目录不存在时不应报错: %v", err)
	}
	if len(report.OrphanArtifacts) != 0 {
		t.Fatalf("目录不存在时孤儿 = %v, want 空", report.OrphanArtifacts)
	}

	// 子目录与非图片文件不算孤儿，只有未认领的图片算。
	if err := os.MkdirAll(filepath.Join(h.outDir, "sub"), 0o755); err != nil {
		t.Fatalf("创建子目录: %v", err)
	}
	if err := os.WriteFile(filepath.Join(h.outDir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入非图片: %v", err)
	}
	if err := os.WriteFile(filepath.Join(h.outDir, "stray.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入孤儿图片: %v", err)
	}
	report, err = h.store.Reconcile(ctx, "plan-recon-b", h.outDir)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(report.OrphanArtifacts) != 1 || report.OrphanArtifacts[0] != "stray.jpg" {
		t.Fatalf("孤儿产物 = %v, want [stray.jpg]", report.OrphanArtifacts)
	}
}

func TestReconcileStoreError(t *testing.T) {
	h := newHarness(t)
	h.seed("plan-recon-err", 1)
	if err := h.store.Close(); err != nil {
		t.Fatalf("关闭状态库: %v", err)
	}
	if _, err := h.store.Reconcile(context.Background(), "plan-recon-err", h.outDir); err == nil {
		t.Fatalf("状态库关闭后 Reconcile 应报错")
	}
}
