package zmf_test

// P7-A 路由挂载的机器证据：
//   T-P7-01 路由表恰好 29 条且方法+路径不重复
//   T-P7-02 表里每一条都真的挂上了（不是 404、不是 405，也不是被 SPA 兜底吞掉）
//   T-P7-03 写接口发 GET、只读接口发 POST 一律 405
//   T-P7-04 前端调用的每条 /api/zmf/ 路径都能在表里找到
//
// 全部用 httptest，不连真实 ComfyUI，不占 3415 端口。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/profile"
	"github.com/hbh27867/zmf-creation-center/client/internal/server"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf"
)

const wantRouteCount = 34

// newGachaTestServer builds a server whose 抽卡 ports are all local: the data
// directory is a temp dir and the preflight object_info endpoint is a stub, so
// nothing outside the test process is contacted.
func newGachaTestServer(t *testing.T) (*server.Server, http.Handler) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("ZMF_HOME", root)
	appdir.SetRoot(root)
	settings.Reset()
	profile.SetHome(filepath.Join(root, "profile"))
	t.Cleanup(func() {
		settings.Reset()
		profile.SetHome("")
	})

	objectInfo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(objectInfo.Close)

	db, err := store.Open(filepath.Join(root, "db.sqlite"))
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	srv := server.New("0.0.0-test")
	t.Cleanup(srv.CloseV2)
	srv.DB = db
	srv.Gacha = &server.GachaWiring{
		DataDir:       filepath.Join(root, "gacha"),
		ObjectInfoURL: objectInfo.URL + "/object_info",
		WorksDir:      filepath.Join(root, "works"),
	}
	return srv, srv.Handler()
}

// probePath replaces every path parameter with a concrete value, the way a real
// client would.
var probeParam = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)

func probePath(path string) string {
	return probeParam.ReplaceAllString(path, "probe-value")
}

func doGacha(t *testing.T, handler http.Handler, token, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		payload = strings.NewReader(string(raw))
	} else {
		payload = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, payload)
	req.Host = "127.0.0.1:8787"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Handraw-Token", token)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

// TestRoutesManifestHas29 是 T-P7-01。
func TestRoutesManifestHas29(t *testing.T) {
	if len(zmf.ZMFRoutes) != wantRouteCount {
		t.Fatalf("路由表应恰好 %d 条，实际 %d 条", wantRouteCount, len(zmf.ZMFRoutes))
	}
	seen := make(map[string]struct{}, len(zmf.ZMFRoutes))
	for _, route := range zmf.ZMFRoutes {
		if route.Method != zmf.MethodGet && route.Method != zmf.MethodPost {
			t.Fatalf("%s %s: 方法只能是 GET 或 POST", route.Method, route.Path)
		}
		if !strings.HasPrefix(route.Path, "/api/zmf/") {
			t.Fatalf("%s %s: 路径必须以 /api/zmf/ 开头", route.Method, route.Path)
		}
		key := route.Method + " " + route.Path
		if _, dup := seen[key]; dup {
			t.Fatalf("路由重复: %s", key)
		}
		seen[key] = struct{}{}
	}
}

// TestAllManifestRoutesMounted 是 T-P7-02。
func TestAllManifestRoutesMounted(t *testing.T) {
	srv, handler := newGachaTestServer(t)
	for _, route := range zmf.ZMFRoutes {
		path := probePath(route.Path)
		var body any
		if route.Method == zmf.MethodPost {
			body = map[string]any{}
		}
		rr := doGacha(t, handler, srv.Token, route.Method, path, body)
		if rr.Code == http.StatusMethodNotAllowed {
			t.Fatalf("%s %s 方法不匹配，路由没有按表挂载: %d %s", route.Method, path, rr.Code, rr.Body.String())
		}
		// routes.go 末尾有一个 "/" 兜底：未挂载的路径不会 404，而是落到首页
		// 处理器（测试里没有嵌入前端资源，于是变成纯文本 404）。因此用
		// 「响应是 JSON」作为真正进到 API handler 的证据；资源级 404（例如
		// 查不到某张卡）是 JSON，合法。
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("%s %s 没有进 API handler（%d，Content-Type=%q，疑似被首页兜底吞掉）",
				route.Method, path, rr.Code, ct)
		}
	}
}

// TestWrongMethodReturns405 是 T-P7-03。
func TestWrongMethodReturns405(t *testing.T) {
	srv, handler := newGachaTestServer(t)
	for _, route := range zmf.ZMFRoutes {
		wrong := zmf.MethodGet
		if route.Method == zmf.MethodGet {
			wrong = zmf.MethodPost
		}
		path := probePath(route.Path)
		var body any
		if wrong == zmf.MethodPost {
			body = map[string]any{}
		}
		rr := doGacha(t, handler, srv.Token, wrong, path, body)
		if rr.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s 应该 405，实际 %d %s", wrong, path, rr.Code, rr.Body.String())
		}
		if allow := rr.Header().Get("Allow"); allow != route.Method {
			t.Fatalf("%s %s: Allow 应为 %q，实际 %q", wrong, path, route.Method, allow)
		}
	}
}

// gachaFamilies are the path families this feature owns. web/js/v2-api.js is a
// shared adapter that also serves series / h3 / publish endpoints from other
// stages, so only these families are compared there. View files under
// views/gacha*.js are scanned without any filter.
var gachaFamilies = []string{
	"/api/zmf/pool/",
	"/api/zmf/gene/",
	"/api/zmf/gacha/",
	"/api/zmf/nightrun/preflight",
	"/api/zmf/nightrun/manifest/",
	"/api/zmf/review/session",
	"/api/zmf/review/judge",
	"/api/zmf/review/undo",
}

var (
	templateExpr = regexp.MustCompile(`\$\{[^}]*\}`)
	zmfLiteral   = regexp.MustCompile(`/api/zmf/[A-Za-z0-9_\-/*:.]*`)
)

// frontendZMFPaths extracts every /api/zmf/ literal from one file. Template
// interpolations are collapsed to "*" first, so `${id}` and `:id` and `{id}`
// all normalise to the same placeholder.
func frontendZMFPaths(t *testing.T, path string, familyFilter bool) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取前端文件失败 %s: %v", path, err)
	}
	text := templateExpr.ReplaceAllString(string(raw), "*")
	var out []string
	for _, literal := range zmfLiteral.FindAllString(text, -1) {
		literal = strings.TrimRight(literal, "./-")
		if literal == "/api/zmf" || literal == "/api/zmf/" {
			continue
		}
		if familyFilter && !inGachaFamily(literal) {
			continue
		}
		out = append(out, literal)
	}
	return out
}

func inGachaFamily(path string) bool {
	for _, family := range gachaFamilies {
		if strings.HasPrefix(path, family) {
			return true
		}
	}
	return false
}

// normaliseSegments splits a path and turns every parameter segment into "*".
func normaliseSegments(path string) []string {
	path = strings.TrimSuffix(path, "/")
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		switch {
		case segment == "*",
			strings.HasPrefix(segment, ":"),
			strings.HasPrefix(segment, "{"),
			strings.HasSuffix(segment, "}"):
			segments[i] = "*"
		}
	}
	return segments
}

// servedByManifest reports whether some manifest route would serve this
// front-end path. "*" on either side matches any single segment, which is how a
// concrete id, a :param and a {param} all compare equal.
func servedByManifest(frontend string, routes []zmf.Route) bool {
	wanted := normaliseSegments(frontend)
	for _, route := range routes {
		have := normaliseSegments(route.Path)
		if len(have) != len(wanted) {
			continue
		}
		match := true
		for i := range have {
			if have[i] != "*" && wanted[i] != "*" && have[i] != wanted[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// TestFrontendPathsAllMounted 是 T-P7-04。
func TestFrontendPathsAllMounted(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	views, err := filepath.Glob(filepath.Join(repoRoot, "web", "js", "views", "gacha*.js"))
	if err != nil {
		t.Fatalf("扫描抽卡视图失败: %v", err)
	}
	if len(views) == 0 {
		t.Fatal("没有找到 web/js/views/gacha*.js，扫描范围失效")
	}

	found := 0
	for _, view := range views {
		if strings.HasSuffix(view, "_test.js") || strings.HasSuffix(view, ".test.js") {
			continue
		}
		for _, path := range frontendZMFPaths(t, view, false) {
			found++
			if !servedByManifest(path, zmf.ZMFRoutes) {
				t.Fatalf("%s 调用了 %s，但 ZMFRoutes 里没有对应路由", filepath.Base(view), path)
			}
		}
	}

	adapters := []string{filepath.Join(repoRoot, "web", "js", "v2-api.js")}
	for _, adapter := range adapters {
		if _, err := os.Stat(adapter); err != nil {
			continue
		}
		for _, path := range frontendZMFPaths(t, adapter, true) {
			found++
			if !servedByManifest(path, zmf.ZMFRoutes) {
				t.Fatalf("%s 调用了 %s，但 ZMFRoutes 里没有对应路由", filepath.Base(adapter), path)
			}
		}
	}

	if found == 0 {
		t.Fatal("前端一个 /api/zmf/ 路径都没扫到，扫描规则失效")
	}

}

// decodeGachaBody parses a JSON response body of one review request.
func decodeGachaBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("响应不是 JSON 对象: %v（%s）", err, string(body))
	}
	return out
}

// TestReviewRoutesJudgeAndUndo 是 P7-B 的接口层证据：五个审图接口经 HTTP 真的
// 跑通，喜欢由 handler 写进卡池，撤回后卡池回到 0，结束会话只入队仍有效的喜欢。
func TestReviewRoutesJudgeAndUndo(t *testing.T) {
	srv, handler := newGachaTestServer(t)

	start := doGacha(t, handler, srv.Token, "POST", "/api/zmf/review/session/start", map[string]any{"source": "history_406"})
	if start.Code != http.StatusOK {
		t.Fatalf("开始会话应 200，实际 %d %s", start.Code, start.Body.String())
	}
	sessionID := strings.TrimSpace(decodeGachaBody(t, start.Body.Bytes())["session_id"].(string))
	if sessionID == "" {
		t.Fatal("开始会话没有返回 session_id")
	}

	judge := doGacha(t, handler, srv.Token, "POST", "/api/zmf/review/judge", map[string]any{
		"session_id": sessionID, "image_id": "img-1", "task_id": "task-1", "verdict": "like",
	})
	if judge.Code != http.StatusOK {
		t.Fatalf("判定喜欢应 200，实际 %d %s", judge.Code, judge.Body.String())
	}

	summaryPath := "/api/zmf/review/session/" + sessionID + "/summary"
	after := doGacha(t, handler, srv.Token, "GET", summaryPath, nil)
	if after.Code != http.StatusOK {
		t.Fatalf("读统计应 200，实际 %d %s", after.Code, after.Body.String())
	}
	stats := decodeGachaBody(t, after.Body.Bytes())
	if stats["viewed"].(float64) != 1 || stats["liked"].(float64) != 1 || stats["active_cards"].(float64) != 1 {
		t.Fatalf("喜欢一张后统计应为 viewed=1 liked=1 active_cards=1，实际 %v", stats)
	}
	if stats["like_rate"].(float64) != 1 {
		t.Fatalf("只喜欢不要时 like_rate 应为 1，实际 %v", stats["like_rate"])
	}

	undo := doGacha(t, handler, srv.Token, "POST", "/api/zmf/review/undo", map[string]any{"session_id": sessionID})
	if undo.Code != http.StatusOK {
		t.Fatalf("撤回应 200，实际 %d %s", undo.Code, undo.Body.String())
	}
	undoBody := decodeGachaBody(t, undo.Body.Bytes())
	if undoBody["card_action"] != "removed" {
		t.Fatalf("刚产生的喜欢应被删除，实际 %v", undoBody["card_action"])
	}

	afterUndo := decodeGachaBody(t, doGacha(t, handler, srv.Token, "GET", summaryPath, nil).Body.Bytes())
	if afterUndo["viewed"].(float64) != 0 || afterUndo["active_cards"].(float64) != 0 {
		t.Fatalf("撤回后统计应清零，实际 %v", afterUndo)
	}
	if afterUndo["like_rate"] != nil {
		t.Fatalf("分母为 0 时 like_rate 必须是 null，实际 %v", afterUndo["like_rate"])
	}

	end := doGacha(t, handler, srv.Token, "POST", "/api/zmf/review/session/end", map[string]any{"session_id": sessionID})
	if end.Code != http.StatusOK {
		t.Fatalf("结束会话应 200，实际 %d %s", end.Code, end.Body.String())
	}
	if queued := decodeGachaBody(t, end.Body.Bytes())["queued"].(float64); queued != 0 {
		t.Fatalf("喜欢已被撤回，结束时不应入队，实际 queued=%v", queued)
	}

	bad := doGacha(t, handler, srv.Token, "POST", "/api/zmf/review/judge", map[string]any{
		"session_id": sessionID, "image_id": "img-2", "task_id": "task-2", "verdict": "maybe",
	})
	if bad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法判定应 422，实际 %d %s", bad.Code, bad.Body.String())
	}
	if code := decodeGachaBody(t, bad.Body.Bytes())["code"]; code != "review_invalid_verdict" {
		t.Fatalf("非法判定应返回 review_invalid_verdict，实际 %v", code)
	}
}
