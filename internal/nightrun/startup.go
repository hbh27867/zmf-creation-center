package nightrun

// P8 任务八（阻断项 B4）：启动预检。
//
// 真机首跑前最容易踩的坑是「ComfyUI 没开 / 模型没装就开始抽卡」。这里在应用启动
// 时读一次 object_info，交给 P0 已有的比对逻辑判定 pass / warn / block。
//
// 关键口径：block 绝不退出进程。客户端照常启动（自由画布等旧功能全部可用），只把
// 「开始抽卡」与夜跑拦住，并在抽卡页显示中文原因。连接失败按 warn 处理：ComfyUI
// 没开不是配置错误，用户开了再点「重新检测」即可。

import (
	"context"
	"strings"
	"time"
)

// StartupPreflightResult is what the startup check produced. Reason is the
// Chinese sentence the draw page shows when the run is blocked.
type StartupPreflightResult struct {
	Result    string          `json:"result"`
	Reason    string          `json:"reason"`
	Items     []PreflightItem `json:"items"`
	CheckedAt time.Time       `json:"checked_at"`
	Reachable bool            `json:"reachable"`
}

// Blocked reports whether the startup check forbids starting a draw or a run.
func (r StartupPreflightResult) Blocked() bool { return r.Result == PreflightBlock }

// RunStartupPreflight reads {comfyURL}/object_info with a 10 second budget and
// hands it to the existing P0 comparison.
//
// A transport failure (timeout, refused, non-200, unparsable body) is reported
// as warn, never block, and never as an error: the client must keep starting.
func RunStartupPreflight(comfyURL string) (StartupPreflightResult, error) {
	endpoint := strings.TrimSpace(comfyURL)
	if endpoint == "" {
		endpoint = DefaultObjectInfoURL
	}
	if !strings.HasSuffix(endpoint, "/object_info") {
		endpoint = strings.TrimRight(endpoint, "/") + "/object_info"
	}
	preflight, err := NewPreflight(PreflightConfig{
		ObjectInfoURL: endpoint,
		Timeout:       DefaultPreflightTimeout,
	})
	if err != nil {
		return StartupPreflightResult{}, err
	}
	result, err := preflight.Check(context.Background())
	if err != nil {
		// 连不上按 warn：这不是配置错误，不许因此拦住整个客户端。
		return StartupPreflightResult{
			Result:    PreflightWarn,
			Reason:    "还没连上 ComfyUI，开好之后在抽卡页点「重新检测」",
			Items:     []PreflightItem{},
			CheckedAt: time.Now().UTC(),
			Reachable: false,
		}, nil
	}
	out := StartupPreflightResult{
		Result:    result.Result,
		Items:     result.Items,
		CheckedAt: result.CheckedAt,
		Reachable: true,
	}
	switch result.Result {
	case PreflightBlock:
		out.Reason = "出图环境还没准备好：" + firstMessages(result.Items, PreflightBlock)
	case PreflightWarn:
		out.Reason = "出图环境有提示：" + firstMessages(result.Items, PreflightWarn)
	}
	return out, nil
}

// firstMessages joins up to three messages of one level into one Chinese line.
func firstMessages(items []PreflightItem, level string) string {
	parts := make([]string, 0, 3)
	for _, item := range items {
		if item.Level != level {
			continue
		}
		message := strings.TrimSpace(item.Message)
		if message == "" {
			continue
		}
		parts = append(parts, message)
		if len(parts) == 3 {
			break
		}
	}
	if len(parts) == 0 {
		return "请查看预检明细"
	}
	return strings.Join(parts, "；")
}
