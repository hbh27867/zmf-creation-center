package server

// P8 任务二的自检：T-P8-04 / T-P8-05。
// ComfyUI 用 httptest 桩，不连真实 127.0.0.1:8188，不占 3415 端口。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
)

// newOutputDirEnv builds a run store, a ComfyUI stub whose /system_stats
// answers with the given status, and the deps the two handlers need.
func newOutputDirEnv(t *testing.T, systemStats int, systemStatsBody string) (*gachaDeps, *nightrun.RunStore, string) {
	t.Helper()
	dir := t.TempDir()
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/system_stats" {
			if systemStats != http.StatusOK {
				w.WriteHeader(systemStats)
				_, _ = w.Write([]byte(`{"error":"boom"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(systemStatsBody))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(stub.Close)

	store, err := nightrun.OpenRunStore(filepath.Join(dir, "run.sqlite"), nil)
	if err != nil {
		t.Fatalf("打开夜跑状态库失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	client, err := nightrun.NewHTTPComfy(stub.URL, nil)
	if err != nil {
		t.Fatalf("构造 ComfyUI 客户端失败: %v", err)
	}
	outDir := filepath.Join(dir, "out")
	scheduler, err := nightrun.NewScheduler(nightrun.SchedulerConfig{
		Store:     store,
		Client:    client,
		OutputDir: outDir,
	})
	if err != nil {
		t.Fatalf("构造调度器失败: %v", err)
	}
	if _, err := scheduler.Run(t.Context(), "plan-out"); err != nil {
		t.Fatalf("调度器运行失败: %v", err)
	}
	deps := &gachaDeps{run: &gachaRun{
		store:     store,
		client:    client,
		dataDir:   dir,
		outputDir: outDir,
	}}
	return deps, store, outDir
}

func gachaGET(t *testing.T, handler http.HandlerFunc, path, planID string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil)
	req.SetPathValue("plan_id", planID)
	rr := httptest.NewRecorder()
	handler(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("%s 状态码 = %d, 期望 200, body=%s", path, rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析 %s 响应失败: %v, body=%s", path, err, rr.Body.String())
	}
	return body
}

// T-P8-04：/system_stats 报告产物目录 → status 的 output_dir 等于该值，事件表有
// output_dir_resolved。
func TestOutputDirReadFromComfy(t *testing.T) {
	deps, store, _ := newOutputDirEnv(t, http.StatusOK, `{"system":{"output_directory":"C:/ComfyUI/output"}}`)

	body := gachaGET(t, deps.handleRunStatus, "/api/zmf/gacha/run/plan-out/status", "plan-out")
	if body["output_dir"] != "C:/ComfyUI/output" {
		t.Fatalf("status output_dir = %v, 期望 C:/ComfyUI/output", body["output_dir"])
	}

	events, err := store.Events(t.Context(), "plan-out", 0)
	if err != nil {
		t.Fatalf("读取夜跑事件失败: %v", err)
	}
	found := false
	for _, event := range events {
		if event.EventType == "output_dir_resolved" && strings.Contains(event.Detail, "C:/ComfyUI/output") {
			found = true
		}
	}
	if !found {
		t.Fatalf("事件表缺 output_dir_resolved: %+v", events)
	}
}

// T-P8-05：/system_stats 返回 500 → 夜跑照常跑完，output_dir 为 null，对账的
// missing 是 "unknown" 而不是「零缺失」。
func TestOutputDirUnknownNotFalseAlarm(t *testing.T) {
	deps, store, outDir := newOutputDirEnv(t, http.StatusInternalServerError, "")

	body := gachaGET(t, deps.handleRunStatus, "/api/zmf/gacha/run/plan-out/status", "plan-out")
	if value, present := body["output_dir"]; !present || value != nil {
		t.Fatalf("status output_dir = %v（present=%v）, 期望 null", value, present)
	}

	// 一条 done 任务，产物路径指向不存在的文件：来源未知时不得报成缺失。
	if err := store.SaveTask(t.Context(), nightrun.RunTask{
		IdemKey:      nightrun.IdemKey("job-1", 100),
		PlanID:       "plan-out",
		JobID:        "job-1",
		Seed:         100,
		RenderLine:   "Style: cinematic film-still",
		NegativeFull: "text, watermark",
		Status:       nightrun.TaskDone,
		OutputPath:   filepath.Join(outDir, "job-1_s100.png"),
	}); err != nil {
		t.Fatalf("写入 done 任务失败: %v", err)
	}

	report := gachaGET(t, deps.handleRunReconcile, "/api/zmf/gacha/run/plan-out/reconcile", "plan-out")
	if report["missing"] != nightrun.ArtifactsUnknown {
		t.Fatalf("对账 missing = %v, 期望 %q（来源未知不得报成零缺失）", report["missing"], nightrun.ArtifactsUnknown)
	}
	if report["orphan"] != nightrun.ArtifactsUnknown {
		t.Fatalf("对账 orphan = %v, 期望 %q", report["orphan"], nightrun.ArtifactsUnknown)
	}
	if list, ok := report["missing_artifacts"].([]any); ok && len(list) != 0 {
		t.Fatalf("来源未知时 missing_artifacts 必须为空，实际 %v", list)
	}
}
