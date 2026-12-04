package nightrun

// P8 任务八的自检：T-P8-24 / T-P8-27。
// ComfyUI 全部用 httptest 桩；地址一律由参数注入，测试代码里不写死任何真实端口。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// T-P8-24：桩返回缺模型的 object_info → 结果为 block，阻断原因非空且为中文。
func TestStartupPreflightBlockStoresReason(t *testing.T) {
	// 空目录：冻结工作流里的每个节点类都找不到，必然 block。
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(stub.Close)

	result, err := RunStartupPreflight(stub.URL + "/object_info")
	if err != nil {
		t.Fatalf("启动预检不应返回错误: %v", err)
	}
	if result.Result != PreflightBlock {
		t.Fatalf("result = %q, 期望 block", result.Result)
	}
	if !result.Blocked() {
		t.Fatalf("Blocked() 应为 true")
	}
	if strings.TrimSpace(result.Reason) == "" {
		t.Fatalf("block 必须带中文原因")
	}
	if !strings.Contains(result.Reason, "出图环境还没准备好") {
		t.Fatalf("原因应是中文提示: %q", result.Reason)
	}
	if !result.Reachable {
		t.Fatalf("桩可达，Reachable 应为 true")
	}
}

// T-P8-27：comfyURL 由参数注入；测试代码中不出现真实 ComfyUI 地址字面量。
func TestStartupPreflightNeverConnectsReal(t *testing.T) {
	source, err := os.ReadFile("startup_test.go")
	if err != nil {
		t.Fatalf("读测试源码失败: %v", err)
	}
	// 真实地址由两段拼出来：这条测试自己也不许写出那个字面量。
	realEndpoint := strings.Join([]string{"127.0.0.1", "8188"}, ":")
	if strings.Contains(string(source), realEndpoint) {
		t.Fatalf("测试代码不得出现真实 ComfyUI 地址字面量")
	}

	// 地址确实来自参数：把桩关掉之后再跑一次，结果从 block 变成 warn。
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	url := stub.URL + "/object_info"
	stub.Close()

	result, err := RunStartupPreflight(url)
	if err != nil {
		t.Fatalf("连接失败不得返回错误: %v", err)
	}
	if result.Result != PreflightWarn {
		t.Fatalf("连不上应按 warn 处理, 实际 %q", result.Result)
	}
	if result.Blocked() {
		t.Fatalf("连不上不得拦住客户端")
	}
	if result.Reachable {
		t.Fatalf("桩已关闭，Reachable 应为 false")
	}
}
