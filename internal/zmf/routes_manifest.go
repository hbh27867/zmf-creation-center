// Package zmf holds the single source of truth for the ZMF 创作中心 HTTP
// surface. The server builds its mux by walking ZMFRoutes, and the tests read
// the same table, so the route list cannot drift from what is actually mounted.
package zmf

// HTTP methods used by ZMFRoutes. Only these two appear: every write endpoint
// is a POST and every read endpoint is a GET.
const (
	MethodGet  = "GET"
	MethodPost = "POST"
)

// Route is one endpoint of the 抽卡 API.
//
// Path parameters use the Go 1.22 mux form {name}. The front end writes them as
// :name or ${name}; TestFrontendPathsAllMounted normalises both sides, so a
// front-end call without a matching manifest entry fails the build.
type Route struct {
	Method string
	Path   string
}

// ZMFRoutes is the complete P7 route table: the 24 endpoints listed in
// 《ZMF 创作中心最终施工方案》第八节 plus the five P7-B review endpoints.
//
// Order follows the plan's stage order (P0, P1, P2, P3, P3.5, P5) and then the
// P7-B block, so a missing entry is easy to spot by eye.
var ZMFRoutes = []Route{
	// P0 预检
	{MethodGet, "/api/zmf/nightrun/preflight"},
	{MethodPost, "/api/zmf/nightrun/manifest/accept"},

	// P1 基因卡与候选缓存
	{MethodGet, "/api/zmf/gene/cards"},
	{MethodGet, "/api/zmf/gene/cards/{id}"},
	{MethodPost, "/api/zmf/gene/candidate-cache/init"},
	{MethodGet, "/api/zmf/gene/candidate-cache"},

	// P2 高质量卡池
	{MethodPost, "/api/zmf/pool/like"},
	{MethodPost, "/api/zmf/pool/hide"},
	{MethodPost, "/api/zmf/pool/unhide"},
	{MethodPost, "/api/zmf/pool/pin"},
	{MethodGet, "/api/zmf/pool/cards"},
	{MethodPost, "/api/zmf/pool/recover"},

	// P3 导演层
	{MethodPost, "/api/zmf/gacha/plan"},
	{MethodGet, "/api/zmf/gacha/plan/{plan_id}"},
	{MethodPost, "/api/zmf/gacha/approve"},
	{MethodPost, "/api/zmf/gacha/cancel-job"},

	// P3.5 基因提取
	{MethodPost, "/api/zmf/gene/extract"},
	{MethodPost, "/api/zmf/gene/extract/batch"},
	{MethodGet, "/api/zmf/gene/extract/queue"},
	{MethodPost, "/api/zmf/gene/extract/vision"},

	// P5 夜跑执行
	{MethodPost, "/api/zmf/gacha/run"},
	{MethodGet, "/api/zmf/gacha/run/{plan_id}/status"},
	{MethodPost, "/api/zmf/gacha/run/{plan_id}/stop"},
	{MethodGet, "/api/zmf/gacha/run/{plan_id}/reconcile"},

	// P7-B 审图会话
	{MethodPost, "/api/zmf/review/session/start"},
	{MethodPost, "/api/zmf/review/judge"},
	{MethodPost, "/api/zmf/review/undo"},
	{MethodPost, "/api/zmf/review/session/end"},
	{MethodGet, "/api/zmf/review/session/{id}/summary"},

	// P8 任务五：设置页的 AI 服务配置。读写分成两条路径：P7 的 T-P7-03 要求
	// 同一路径上「另一个方法」必须 405，所以一条路径只能挂一个方法。
	{MethodGet, "/api/zmf/settings/cloud"},
	{MethodPost, "/api/zmf/settings/cloud/save"},

	// P8 任务六：建表核对结果
	{MethodGet, "/api/zmf/system/schema"},

	// P8 任务七：历史 406 批候选缓存初始化
	{MethodPost, "/api/zmf/gene/init-406"},

	// P8 任务八：本次启动的预检结果
	{MethodGet, "/api/zmf/nightrun/preflight/startup-result"},
}
