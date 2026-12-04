package server

// P8 任务八的自检：T-P8-25 / T-P8-26。
// 预检结果由测试直接注入；ComfyUI 用 httptest 桩，地址不写死。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
)

func newPreflightDeps(t *testing.T) *gachaDeps {
	t.Helper()
	dir := t.TempDir()
	store, err := nightrun.OpenRunStore(filepath.Join(dir, "run.sqlite"), nil)
	if err != nil {
		t.Fatalf("打开夜跑状态库失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return &gachaDeps{
		run: &gachaRun{
			store:     store,
			dataDir:   dir,
			outputDir: filepath.Join(dir, "out"),
		},
	}
}

func postRunStart(t *testing.T, deps *gachaDeps) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/zmf/gacha/run",
		strings.NewReader(`{"plan_id":"plan-preflight"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	deps.handleRunStart(rr, req)
	return rr
}

// T-P8-25：preflightBlock 非空 → POST /gacha/run 返回 503 E_PREFLIGHT_BLOCKED，
// 其他只读接口仍返回 200。
func TestStartupPreflightBlockPreventsRun(t *testing.T) {
	deps := newPreflightDeps(t)
	deps.preflightBlock = "出图环境还没准备好：ComfyUI 缺少节点类 KSampler"
	deps.startupPreflight = nightrun.StartupPreflightResult{
		Result: nightrun.PreflightBlock,
		Reason: deps.preflightBlock,
		Items:  []nightrun.PreflightItem{},
	}

	rr := postRunStart(t, deps)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("阻断时开跑状态码 = %d, 期望 503, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体失败: %v, body=%s", err, rr.Body.String())
	}
	if body.Code != "E_PREFLIGHT_BLOCKED" {
		t.Fatalf("code = %q, 期望 E_PREFLIGHT_BLOCKED", body.Code)
	}
	if !strings.Contains(body.Message, "出图环境还没准备好") {
		t.Fatalf("阻断原因应为中文: %q", body.Message)
	}

	// 只读接口不受影响。
	statusReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/zmf/gacha/run/plan-preflight/status", nil)
	statusReq.SetPathValue("plan_id", "plan-preflight")
	statusRR := httptest.NewRecorder()
	deps.handleRunStatus(statusRR, statusReq)
	if statusRR.Code != http.StatusOK {
		t.Fatalf("只读接口应仍为 200, 实际 %d, body=%s", statusRR.Code, statusRR.Body.String())
	}
}

// T-P8-26：连不上 ComfyUI → 结果为 warn，preflightBlock 为空，/gacha/run 不被拦。
func TestStartupPreflightUnreachableIsWarn(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := stub.URL + "/object_info"
	stub.Close()

	result, err := nightrun.RunStartupPreflight(url)
	if err != nil {
		t.Fatalf("连接失败不得返回错误: %v", err)
	}
	if result.Result != nightrun.PreflightWarn {
		t.Fatalf("连不上应按 warn 处理, 实际 %q", result.Result)
	}

	deps := newPreflightDeps(t)
	deps.startupPreflight = result
	if result.Blocked() {
		deps.preflightBlock = result.Reason
	}
	if strings.TrimSpace(deps.preflightBlock) != "" {
		t.Fatalf("warn 不得拦住客户端: %q", deps.preflightBlock)
	}

	rr := postRunStart(t, deps)
	if strings.Contains(rr.Body.String(), "E_PREFLIGHT_BLOCKED") {
		t.Fatalf("warn 时开跑不得被预检拦住: %s", rr.Body.String())
	}
}

// T-P8-31（验收补漏）：guardStart 这道闸本身要守得住。
// 独立验收发现 preflightBlock 非空时 POST /gacha/plan 的 503 没有任何断言，
// 而 T-P8-25 守的是 handleRunStart 内联那道；这里正面钉住外层这道闸，
// 并反向证明未阻断时确实放行到内层 handler。
func TestStartupPreflightBlockPreventsPlan(t *testing.T) {
	deps := newPreflightDeps(t)
	deps.preflightBlock = "出图环境还没准备好：ComfyUI 缺少节点类 KSampler"

	inner := http.NewServeMux()
	inner.HandleFunc("POST /api/zmf/gacha/plan", func(w http.ResponseWriter, r *http.Request) {
		writeGachaJSON(w, http.StatusOK, map[string]any{"plan_id": "plan-inner"})
	})
	guarded := deps.guardStart(inner)

	newRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/zmf/gacha/plan",
			strings.NewReader(`{"world_id":"w-rain","count":2}`))
		req.Header.Set("Content-Type", "application/json")
		return req
	}

	rr := httptest.NewRecorder()
	guarded.ServeHTTP(rr, newRequest())
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("阻断时规划状态码 = %d, 期望 503, body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误体失败: %v, body=%s", err, rr.Body.String())
	}
	if body.Code != "E_PREFLIGHT_BLOCKED" {
		t.Fatalf("code = %q, 期望 E_PREFLIGHT_BLOCKED", body.Code)
	}
	if !strings.Contains(body.Message, "出图环境还没准备好") {
		t.Fatalf("阻断原因应为中文: %q", body.Message)
	}

	// 反向：这道闸不能是恒真拦截。未阻断时必须放行到内层 handler。
	deps.preflightBlock = ""
	passed := httptest.NewRecorder()
	guarded.ServeHTTP(passed, newRequest())
	if passed.Code != http.StatusOK {
		t.Fatalf("未阻断时必须放行, 实际 %d, body=%s", passed.Code, passed.Body.String())
	}
	if !strings.Contains(passed.Body.String(), "plan-inner") {
		t.Fatalf("未阻断时应进到内层 handler: %s", passed.Body.String())
	}
}
