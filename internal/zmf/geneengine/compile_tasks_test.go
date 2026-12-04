package geneengine

// P8 任务一的自检：T-P8-01 / T-P8-02 / T-P8-03。
// 全部用临时目录里的 run.sqlite 与内存里的题目列表，不连云端、不连 ComfyUI。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
)

type fakeJobSource struct{ jobs []director.Job }

func (f fakeJobSource) FrozenJobs(string) ([]director.Job, error) { return f.jobs, nil }

type fakeLineRenderer struct{ bad map[string]bool }

func (f fakeLineRenderer) RenderLines(job director.Job) (string, string, error) {
	if f.bad[job.JobID] {
		return "", "", fmt.Errorf("来源卡 %s 不在活跃卡池", job.AnchorCardID)
	}
	return "Style: cinematic film-still; Subject: " + job.JobID, "2D anime, text, watermark", nil
}

func compileJobs(ids ...string) []director.Job {
	jobs := make([]director.Job, 0, len(ids))
	for _, id := range ids {
		jobs = append(jobs, director.Job{
			JobID:        id,
			PlanID:       "plan-compile",
			AnchorCardID: "card-" + id,
			Action:       "静立",
			StoryShort:   "雨夜归人",
			SeedCount:    1,
		})
	}
	return jobs
}

func newCompileService(t *testing.T, jobs []director.Job, bad map[string]bool) (*CompileService, *nightrun.RunStore, string) {
	t.Helper()
	root := t.TempDir()
	store, err := nightrun.OpenRunStore(filepath.Join(root, "run.sqlite"), nil)
	if err != nil {
		t.Fatalf("打开夜跑状态库失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	manifest := filepath.Join(root, "plans", "plan-compile", "tasks.json")
	service := &CompileService{
		Jobs:         fakeJobSource{jobs: jobs},
		Renderer:     fakeLineRenderer{bad: bad},
		Store:        store,
		ManifestPath: func(string) string { return manifest },
	}
	return service, store, manifest
}

func postCompile(t *testing.T, service *CompileService) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/zmf/gacha/run", strings.NewReader(`{"plan_id":"plan-compile"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	service.Handle(rr, req)
	return rr
}

func decodeBody(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, rr.Body.String())
	}
	return body
}

// T-P8-01：5 个 job 里 1 个不合法 → 200，queued=4、failed=1，坏 job 落库为 failed。
func TestCompileSingleBadJobNotBlocks(t *testing.T) {
	jobs := compileJobs("job-1", "job-2", "job-3", "job-4", "job-5")
	service, store, _ := newCompileService(t, jobs, map[string]bool{"job-3": true})

	rr := postCompile(t, service)
	if rr.Code != http.StatusOK {
		t.Fatalf("部分失败应 200，实际 %d，body=%s", rr.Code, rr.Body.String())
	}
	body := decodeBody(t, rr)
	if got := int(body["total"].(float64)); got != 5 {
		t.Fatalf("total = %d, 期望 5", got)
	}
	if got := int(body["queued"].(float64)); got != 4 {
		t.Fatalf("queued = %d, 期望 4（坏 job 不许拖垮整批）", got)
	}
	if got := int(body["failed"].(float64)); got != 1 {
		t.Fatalf("failed = %d, 期望 1", got)
	}

	task, ok, err := store.GetTask(t.Context(), nightrun.IdemKey("job-3", 0))
	if err != nil {
		t.Fatalf("读取坏 job 任务行失败: %v", err)
	}
	if !ok {
		t.Fatalf("坏 job 必须写进 zmf_run_tasks")
	}
	if task.Status != nightrun.TaskFailed {
		t.Fatalf("坏 job 状态 = %q, 期望 failed", task.Status)
	}
	if strings.TrimSpace(task.ErrorReason) == "" {
		t.Fatalf("坏 job 必须带 error_reason")
	}
}

// T-P8-02：5 个全部不合法 → 422 E_COMPILE_ALL_FAILED，reasons 长度 5。
func TestCompileAllFailedReturns422(t *testing.T) {
	jobs := compileJobs("job-1", "job-2", "job-3", "job-4", "job-5")
	bad := map[string]bool{"job-1": true, "job-2": true, "job-3": true, "job-4": true, "job-5": true}
	service, _, _ := newCompileService(t, jobs, bad)

	rr := postCompile(t, service)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("整批失败应 422，实际 %d，body=%s", rr.Code, rr.Body.String())
	}
	body := decodeBody(t, rr)
	if body["code"] != CodeCompileAllFailed {
		t.Fatalf("code = %v, 期望 %s", body["code"], CodeCompileAllFailed)
	}
	reasons, ok := body["reasons"].([]any)
	if !ok {
		t.Fatalf("响应缺 reasons 数组: %s", rr.Body.String())
	}
	if len(reasons) != 5 {
		t.Fatalf("reasons 长度 = %d, 期望 5", len(reasons))
	}
}

// T-P8-34（验收补漏）：端口没接全时必须 503 COMPILE_NOT_CONFIGURED，
// 覆盖 writeCompileError 这条错误渲染路径。
func TestCompileNotConfiguredReturns503(t *testing.T) {
	service := &CompileService{}
	rr := postCompile(t, service)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("端口缺失时状态码 = %d, 期望 503, body=%s", rr.Code, rr.Body.String())
	}
	body := decodeBody(t, rr)
	if body["code"] != "COMPILE_NOT_CONFIGURED" {
		t.Fatalf("code = %v, 期望 COMPILE_NOT_CONFIGURED", body["code"])
	}

	// plan_id 为空走 422，同样经过错误渲染。
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/zmf/gacha/run", strings.NewReader(`{"plan_id":"  "}`))
	req.Header.Set("Content-Type", "application/json")
	empty := httptest.NewRecorder()
	service.Handle(empty, req)
	if empty.Code != http.StatusUnprocessableEntity {
		t.Fatalf("plan_id 为空状态码 = %d, 期望 422, body=%s", empty.Code, empty.Body.String())
	}
	if decodeBody(t, empty)["code"] != "INVALID_INPUT" {
		t.Fatalf("plan_id 为空 code 应为 INVALID_INPUT, body=%s", empty.Body.String())
	}
}

// T-P8-03：部分失败时 tasks.json 里不含失败 job。
func TestCompileTasksJsonExcludesFailed(t *testing.T) {
	jobs := compileJobs("job-1", "job-2", "job-3", "job-4", "job-5")
	service, _, manifest := newCompileService(t, jobs, map[string]bool{"job-3": true})

	rr := postCompile(t, service)
	if rr.Code != http.StatusOK {
		t.Fatalf("部分失败应 200，实际 %d，body=%s", rr.Code, rr.Body.String())
	}
	raw, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatalf("读回 tasks.json 失败: %v", err)
	}
	var payload struct {
		PlanID string `json:"plan_id"`
		Tasks  []struct {
			JobID        string `json:"job_id"`
			Seed         int64  `json:"seed"`
			RenderLine   string `json:"render_line"`
			NegativeFull string `json:"negative_full"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("解析 tasks.json 失败: %v, raw=%s", err, raw)
	}
	if payload.PlanID != "plan-compile" {
		t.Fatalf("tasks.json plan_id = %q, 期望 plan-compile", payload.PlanID)
	}
	if len(payload.Tasks) != 4 {
		t.Fatalf("tasks.json 任务行 = %d, 期望 4", len(payload.Tasks))
	}
	for _, task := range payload.Tasks {
		if task.JobID == "job-3" {
			t.Fatalf("失败 job 不得进 tasks.json: %s", raw)
		}
		if strings.TrimSpace(task.RenderLine) == "" || strings.TrimSpace(task.NegativeFull) == "" {
			t.Fatalf("任务行缺渲染行或负向行: %+v", task)
		}
	}
}
