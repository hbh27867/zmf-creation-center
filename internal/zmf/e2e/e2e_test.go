package e2e

// P7-C 桩端到端冒烟。
//
// 两个测试都从「预检」一路走到「卡池出现新卡」，顺序与前端完全一致，每一步都是
// 一次 HTTP 请求打到 internal/server 的真实路由表上；除了断言持久化状态（审图
// 事件表、frozen_plan.json、sidecar）之外，不直接调用任何包内函数来驱动流程。
//
//   T-P7-12 TestE2EStubClosedLoop  主流程 13 步
//   T-P7-13 TestE2EUnknownThenResume 故障流程 4 步
//
// 所有夹具都在 t.TempDir() 里现造：5 张 8x8 纯色 PNG 与对应的 spec_json。不读
// 406 批真实 ledger，不碰 %APPDATA%\zmf-client，不连 127.0.0.1:8188，不占 3415。

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/profile"
	"github.com/hbh27867/zmf-creation-center/client/internal/server"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/review"
)

const (
	// testHost 是请求头里的回环 Host，server.Handler 的 DNS rebinding 守卫
	// 只放行回环名字。
	testHost = "127.0.0.1:8787"
	// pollEvery 是测试自己轮询「运行是否结束」的间隔，与调度器的轮询无关。
	pollEvery = 5 * time.Millisecond
	// stepWait 是单个轮询动作的上限。超时只会失败，不会被吞掉。
	stepWait = 40 * time.Second
)

// fixture 是一张测试内生成的 406 批历史图。
type fixture struct {
	ImageID   string
	ImagePath string
	SHA256    string
}

// env 是一个完整的测试环境：临时数据目录、五个夹具、两个桩、一台 server。
type env struct {
	t        *testing.T
	root     string
	dataDir  string
	worksDir string
	images   []fixture

	comfy    *comfyStub
	cloud    *cloudStub
	director *director.Client

	srv     *server.Server
	handler http.Handler
	db      *store.DB
}

// newEnv 造夹具、起桩、建 server。TaskTimeout 由调用方给：主流程 3 秒，故障
// 流程 400 毫秒；生产默认的 30 分钟没有被改动。
func newEnv(t *testing.T, opts comfyOptions, taskTimeout time.Duration) *env {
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

	e := &env{
		t:        t,
		root:     root,
		dataDir:  filepath.Join(root, "gacha"),
		worksDir: filepath.Join(root, "works"),
	}
	e.images = e.writeFixtures()

	e.comfy = newComfyStub(t, filepath.Join(root, "comfy-output"), opts)
	e.cloud = newCloudStub(t)
	e.director = newDirectorClient(t, e.cloud)
	e.checkStubView()

	e.build(taskTimeout)
	t.Cleanup(func() {
		if e.srv != nil {
			e.srv.CloseV2()
		}
		if e.db != nil {
			_ = e.db.Close()
		}
	})
	return e
}

// checkStubView 确认 ComfyUI 桩的 /view 真的回 PNG 字节。夜跑不走这个端点
// （它从 output 目录复制产物），但桩的端点集合要与真实 ComfyUI 一致。
func (e *env) checkStubView() {
	e.t.Helper()
	resp, err := http.Get(e.comfy.baseURL() + "/view?filename=x.png")
	if err != nil {
		e.t.Fatalf("请求桩 /view: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("读桩 /view 响应: %v", err)
	}
	if resp.StatusCode != http.StatusOK || len(raw) < 8 || !bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
		e.t.Fatalf("桩 /view 没有返回 PNG: status=%d bytes=%d", resp.StatusCode, len(raw))
	}
}

// writeFixtures 在临时目录里生成 5 张 PNG 与 5 份 spec_json。图片路径写进
// spec_json 的 image_path，卡池写 sidecar 时就从这里解析。
func (e *env) writeFixtures() []fixture {
	e.t.Helper()
	imageDir := filepath.Join(e.root, "images")
	specDir := filepath.Join(e.dataDir, "specs")
	for _, dir := range []string{imageDir, specDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			e.t.Fatalf("创建夹具目录: %v", err)
		}
	}

	palette := []color.RGBA{
		{R: 27, G: 42, B: 65, A: 255},
		{R: 200, G: 161, B: 101, A: 255},
		{R: 96, G: 40, B: 52, A: 255},
		{R: 40, G: 96, B: 72, A: 255},
		{R: 70, G: 70, B: 120, A: 255},
	}
	out := make([]fixture, 0, len(palette))
	for i, rgba := range palette {
		imageID := fmt.Sprintf("406-a-%02d", i+1)
		path := filepath.Join(imageDir, imageID+".png")
		png := solidPNG(e.t, rgba)
		if err := os.WriteFile(path, png, 0o644); err != nil {
			e.t.Fatalf("写夹具图片: %v", err)
		}
		sha := sha256Hex(png)
		e.writeSpec(specDir, imageID, path, sha, i)
		out = append(out, fixture{ImageID: imageID, ImagePath: path, SHA256: sha})
	}
	return out
}

// writeSpec 写一份 P3.5 出图单。字段集合与 gene.SpecSourceData.check() 要求的
// 最低集合一致：少一个就会变成 source incomplete，绝不会写出半张卡。
func (e *env) writeSpec(specDir, imageID, imagePath, sha string, index int) {
	e.t.Helper()
	doc := map[string]any{
		"image_id":            imageID,
		"source_image_sha256": sha,
		"ratio":               "16:9",
		"prompt_compiled":     fmt.Sprintf("Style: cinematic film-still; Subject: 女剑客 %02d; Lighting: 暖金", index+1),
		"negative_full":       "2D anime, text, watermark, blurry, logo",
		"negative_baseline":   []string{"2D anime", "text", "watermark"},
		"palette":             []string{"#1B2A41", "#C8A165"},
		"post":                "轻微暗角",
		"mood":                "克制",
		"story":               fmt.Sprintf("第 %02d 张：她在雨后的长廊等一个人", index+1),
		"image_path":          imagePath,
		"spec": map[string]any{
			"subject_type":         "女剑客",
			"subject_position":     "center",
			"shot":                 "medium",
			"pose":                 "静立",
			"expression":           "平静",
			"gaze":                 "镜头",
			"hair_style":           "高马尾",
			"hair_color":           "墨黑",
			"makeup":               "淡妆",
			"ornament_head":        []string{"银簪"},
			"ornament_face":        []string{},
			"costume_outer":        "长袍",
			"costume_inner":        "里衣",
			"costume_color_main":   "#1B2A41",
			"costume_color_accent": "#C8A165",
			"accessory":            []string{"腰带"},
			"fabric_texture":       "粗麻",
			"bg_type":              "长廊",
			"bg_layers":            []string{"雨幕"},
			"allowed_elements":     []string{"雨"},
			"key_family":           "暖金",
			"key_light":            "侧逆光",
			"rim_light":            "轮廓光",
			"fill_light":           "柔光",
			"composition":          "三分",
			"focal_length":         "50mm",
		},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		e.t.Fatalf("编码出图单: %v", err)
	}
	if err := os.WriteFile(filepath.Join(specDir, imageID+".json"), raw, 0o644); err != nil {
		e.t.Fatalf("写出图单: %v", err)
	}
}

// build 用同一份 DataDir 建一台 server。restart 就是「再 build 一次」。
func (e *env) build(taskTimeout time.Duration) {
	e.t.Helper()
	db, err := store.Open(filepath.Join(e.root, "db.sqlite"))
	if err != nil {
		e.t.Fatalf("打开测试库: %v", err)
	}
	srv := server.New("0.0.0-p7c")
	srv.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	srv.DB = db
	srv.Gacha = &server.GachaWiring{
		DataDir:           e.dataDir,
		ObjectInfoURL:     e.comfy.objectInfoURL(),
		WorksDir:          e.worksDir,
		ComfyBaseURL:      e.comfy.baseURL(),
		ComfyOutputDir:    e.comfy.outputDir,
		Cloud:             e.director,
		PollInterval:      time.Millisecond,
		HeartbeatInterval: 5 * time.Millisecond,
		SubmitTimeout:     5 * time.Second,
		TaskTimeout:       taskTimeout,
		MinFreeBytes:      1 << 20,
	}
	e.srv = srv
	e.db = db
	e.handler = srv.Handler()
}

// restart 模拟进程重启：关掉这台 server 的全部 SQLite 句柄，再用同一个数据目录
// 建一台新的。冻结快照、任务表、审图事件都留在磁盘上。
func (e *env) restart(taskTimeout time.Duration) {
	e.t.Helper()
	e.srv.CloseV2()
	if err := e.db.Close(); err != nil {
		e.t.Fatalf("关闭测试库: %v", err)
	}
	e.build(taskTimeout)
}

// ---------------------------------------------------------------------------
// HTTP 辅助
// ---------------------------------------------------------------------------

// do 发一次真实请求。写请求带 X-Handraw-Token，与前端一致。
func (e *env) do(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader = http.NoBody
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("编码请求体: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "http://"+testHost+path, reader)
	req.Host = testHost
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Handraw-Token", e.srv.Token)
	rr := httptest.NewRecorder()
	e.handler.ServeHTTP(rr, req)

	out := map[string]any{}
	if rr.Body.Len() > 0 && strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			e.t.Fatalf("%s %s 响应不是 JSON 对象: %v（%s）", method, path, err, rr.Body.String())
		}
	}
	return rr.Code, out
}

// ok 发请求并要求 200。
func (e *env) ok(method, path string, body any) map[string]any {
	e.t.Helper()
	code, out := e.do(method, path, body)
	if code != http.StatusOK {
		e.t.Fatalf("%s %s 应 200，实际 %d %v", method, path, code, out)
	}
	return out
}

func num(value any) int {
	number, _ := value.(float64)
	return int(number)
}

func text(value any) string {
	out, _ := value.(string)
	return strings.TrimSpace(out)
}

func mapOf(value any) map[string]any {
	out, _ := value.(map[string]any)
	return out
}

func listOf(value any) []any {
	out, _ := value.([]any)
	return out
}

// ---------------------------------------------------------------------------
// 流程片段
// ---------------------------------------------------------------------------

// judgeAll 把 5 张图判成 喜欢 3、跳过 1、不要 1，其中「不要」放在最后，好让
// 第 4 步的撤回正好撤回它。
func (e *env) judgeAll(sessionID string) {
	e.t.Helper()
	verdicts := []string{"like", "like", "like", "skip", "reject"}
	for i, verdict := range verdicts {
		body := map[string]any{
			"session_id": sessionID,
			"image_id":   e.images[i].ImageID,
			"task_id":    fmt.Sprintf("task-%02d", i+1),
			"verdict":    verdict,
		}
		if code, out := e.do("POST", "/api/zmf/review/judge", body); code != http.StatusOK {
			e.t.Fatalf("判定第 %d 张（%s）应 200，实际 %d %v", i+1, verdict, code, out)
		}
	}
}

// planBatch 发一次规划请求（第 7 步），返回 plan_id 与题目视图。
func (e *env) planBatch(count int) (string, []any) {
	e.t.Helper()
	plan := e.ok("POST", "/api/zmf/gacha/plan", map[string]any{
		"world_id": "w-rain",
		"count":    count,
	})
	planID := text(plan["plan_id"])
	if planID == "" {
		e.t.Fatalf("规划没有返回 plan_id: %v", plan)
	}
	jobs := listOf(plan["jobs"])
	if len(jobs) != count {
		e.t.Fatalf("规划题目数 = %d, want %d", len(jobs), count)
	}
	return planID, jobs
}

// approve 走第 8 步的人工批准，返回批准响应。
func (e *env) approve(planID string) map[string]any {
	e.t.Helper()
	approved := e.ok("POST", "/api/zmf/gacha/approve", map[string]any{"plan_id": planID})
	if text(approved["approved_by"]) != director.ApprovedByHuman {
		e.t.Fatalf("approved_by = %q, want human", text(approved["approved_by"]))
	}
	if text(approved["frozen_path"]) == "" {
		e.t.Fatalf("批准没有返回 frozen_path: %v", approved)
	}
	return approved
}

// writeTaskManifest 写冻结任务清单，返回任务行数。
//
// tasks.json 是 P4 编译产物（把冻结题目展开成 seed 级任务行）。当前工作树里
// 还没有这一步的写入方，所以测试按冻结题目自己生成它——这是夹具，不是结果：
// 任务真的会被 P5 调度器逐条提交给 ComfyUI 桩。
func (e *env) writeTaskManifest(planID string, jobs []any) int {
	e.t.Helper()
	tasks := make([]map[string]any, 0, len(jobs))
	for _, raw := range jobs {
		job := mapOf(raw)
		jobID := text(job["job_id"])
		seeds := num(job["seed_count"])
		if seeds < 1 {
			seeds = 1
		}
		for seedIndex := 0; seedIndex < seeds; seedIndex++ {
			tasks = append(tasks, map[string]any{
				"job_id": jobID,
				"seed":   100 + seedIndex,
				"render_line": fmt.Sprintf("Style: cinematic film-still; Subject: %s; Action: %s; Story: %s",
					text(job["anchor_card_id"]), text(job["action"]), text(job["story_short"])),
				"negative_full": "2D anime, text, watermark",
			})
		}
	}

	manifest := map[string]any{"plan_id": planID, "tasks": tasks}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		e.t.Fatalf("编码冻结任务清单: %v", err)
	}
	manifestPath := filepath.Join(e.dataDir, "plans", planID, "tasks.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		e.t.Fatalf("创建任务清单目录: %v", err)
	}
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		e.t.Fatalf("写冻结任务清单: %v", err)
	}
	return len(tasks)
}

// runAndWait 开始运行并轮询到调度器退出。返回最后一次状态响应。
func (e *env) runAndWait(planID string) map[string]any {
	e.t.Helper()
	e.ok("POST", "/api/zmf/gacha/run", map[string]any{"plan_id": planID})

	statusPath := "/api/zmf/gacha/run/" + planID + "/status"
	deadline := time.Now().Add(stepWait)
	var last map[string]any
	for time.Now().Before(deadline) {
		last = e.ok("GET", statusPath, nil)
		if running, _ := last["running"].(bool); !running {
			return last
		}
		time.Sleep(pollEvery)
	}
	e.t.Fatalf("等待 %s 运行结束超时，最后状态 %v", planID, last)
	return nil
}

// waitIdle 只等 running=false，用于「停止后再确认调度器确实退出了」。
func (e *env) waitIdle(planID string) map[string]any {
	e.t.Helper()
	statusPath := "/api/zmf/gacha/run/" + planID + "/status"
	deadline := time.Now().Add(stepWait)
	var last map[string]any
	for time.Now().Before(deadline) {
		last = e.ok("GET", statusPath, nil)
		if running, _ := last["running"].(bool); !running {
			return last
		}
		time.Sleep(pollEvery)
	}
	e.t.Fatalf("等待 %s 调度器退出超时，最后状态 %v", planID, last)
	return nil
}

// ---------------------------------------------------------------------------
// T-P7-12
// ---------------------------------------------------------------------------

func TestE2EStubClosedLoop(t *testing.T) {
	e := newEnv(t, comfyOptions{}, 3*time.Second)

	// ---- 1 GET 预检 → pass ----
	preflight := e.ok("GET", "/api/zmf/nightrun/preflight", nil)
	if text(preflight["result"]) != "pass" {
		t.Fatalf("第 1 步 预检 result = %v, want pass（items=%v）", preflight["result"], preflight["items"])
	}

	// ---- 2 开始会话 source=history_406 ----
	session := e.ok("POST", "/api/zmf/review/session/start", map[string]any{"source": review.SourceHistory406})
	sessionID := text(session["session_id"])
	if sessionID == "" {
		t.Fatalf("第 2 步 没有返回 session_id: %v", session)
	}

	// ---- 3 判定：喜欢 3、不要 1、跳过 1，每次 200 ----
	e.judgeAll(sessionID)

	// ---- 4 撤回不要的那张，再判为不要 ----
	undo := e.ok("POST", "/api/zmf/review/undo", map[string]any{"session_id": sessionID})
	if text(undo["verdict"]) != review.VerdictReject {
		t.Fatalf("第 4 步 撤回的应是「不要」，实际 %v", undo["verdict"])
	}
	if num(undo["undone_event_id"]) == 0 {
		t.Fatalf("第 4 步 撤回应指向被补偿的事件: %v", undo)
	}
	if got := e.countUndoEvents(sessionID); got != 1 {
		t.Fatalf("第 4 步 事件表 undo 行数 = %d, want 1", got)
	}
	rejudge := map[string]any{
		"session_id": sessionID,
		"image_id":   e.images[4].ImageID,
		"task_id":    "task-05",
		"verdict":    review.VerdictReject,
	}
	if code, out := e.do("POST", "/api/zmf/review/judge", rejudge); code != http.StatusOK {
		t.Fatalf("第 4 步 重新判为不要应 200，实际 %d %v", code, out)
	}

	// ---- 5 会话摘要 ----
	summary := e.ok("GET", "/api/zmf/review/session/"+sessionID+"/summary", nil)
	if num(summary["viewed"]) != 5 || num(summary["liked"]) != 3 ||
		num(summary["rejected"]) != 1 || num(summary["skipped"]) != 1 {
		t.Fatalf("第 5 步 统计 = %v, want viewed5 liked3 rejected1 skipped1", summary)
	}
	rate, _ := summary["like_rate"].(float64)
	if rate != 0.75 {
		t.Fatalf("第 5 步 like_rate = %v, want 0.75", summary["like_rate"])
	}

	// ---- 6 结束会话 → 3 张基因卡全部 Validate，云端 CallCount=0 ----
	end := e.ok("POST", "/api/zmf/review/session/end", map[string]any{"session_id": sessionID})
	if num(end["queued"]) != 3 {
		t.Fatalf("第 6 步 入队数 = %v, want 3", end["queued"])
	}
	if failed := num(mapOf(end["report"])["failed"]); failed != 0 {
		t.Fatalf("第 6 步 提取失败 %d 张: %v", failed, end["report"])
	}
	if calls := e.director.CallCount(); calls != 0 {
		t.Fatalf("第 6 步 结束会话发起了 %d 次云端调用，want 0", calls)
	}
	cards := listOf(e.ok("GET", "/api/zmf/gene/cards", nil)["items"])
	if len(cards) != 3 {
		t.Fatalf("第 6 步 基因卡 = %d 张, want 3", len(cards))
	}
	shaByImage := map[string]string{}
	for _, image := range e.images {
		shaByImage[image.ImageID] = image.SHA256
	}
	for _, raw := range cards {
		card := mapOf(raw)
		imageID := text(card["source_image_id"])
		geneID := text(card["gene_id"])
		detail := e.ok("GET", "/api/zmf/gene/cards/"+geneID, nil)
		if got := text(detail["source_image_sha256"]); got != shaByImage[imageID] {
			t.Fatalf("第 6 步 基因卡 %s 的源图摘要 %q 与夹具 %q 不一致", geneID, got, shaByImage[imageID])
		}
		encoded, err := json.Marshal(detail["card"])
		if err != nil {
			t.Fatalf("第 6 步 编码基因卡: %v", err)
		}
		parsed, err := gene.FromJSON(encoded)
		if err != nil {
			t.Fatalf("第 6 步 基因卡 %s 解析失败: %v", geneID, err)
		}
		if err := parsed.Validate(); err != nil {
			t.Fatalf("第 6 步 基因卡 %s 未通过 Validate: %v", geneID, err)
		}
	}

	// ---- 7 POST 规划 count=20 ----
	planID, jobs := e.planBatch(20)
	if calls := e.director.CallCount(); calls != 1 {
		t.Fatalf("第 7 步 云端 CallCount = %d, want 1（一批一次）", calls)
	}
	pooled := map[string]bool{}
	for _, raw := range listOf(e.ok("GET", "/api/zmf/pool/cards", nil)["cards"]) {
		pooled[text(mapOf(raw)["card_id"])] = true
	}
	if len(pooled) != 3 {
		t.Fatalf("第 7 步 活跃卡 = %d 张, want 3", len(pooled))
	}
	planDetail := e.ok("GET", "/api/zmf/gacha/plan/"+planID, nil)
	for _, raw := range listOf(planDetail["jobs"]) {
		job := mapOf(raw)
		for _, field := range []string{"anchor_card_id", "subject_source", "costume_source", "background_source", "composition_source"} {
			source := text(job[field])
			if source == "" {
				continue
			}
			if !pooled[source] {
				t.Fatalf("第 7 步 题目来源 %s=%s 不在卡池内（卡池 %v）", field, source, pooled)
			}
		}
		if added := listOf(job["added"]); len(added) != 0 {
			t.Fatalf("第 7 步 题目自行加戏: %v", added)
		}
	}

	// ---- 8 批准 → approved_by=human，sha256 文件存在；然后开始运行 ----
	approved := e.approve(planID)
	frozenPath := text(approved["frozen_path"])
	shaFile := frozenPath + ".sha256"
	rawSHA, err := os.ReadFile(shaFile)
	if err != nil {
		t.Fatalf("第 8 步 读 sha256 文件: %v", err)
	}
	step8SHA := strings.TrimSpace(string(rawSHA))
	if step8SHA == "" || step8SHA != text(approved["plan_sha256"]) {
		t.Fatalf("第 8 步 sha256 文件 %q 与计划 %q 不一致", step8SHA, approved["plan_sha256"])
	}
	taskCount := e.writeTaskManifest(planID, jobs)
	if taskCount != 20 {
		t.Fatalf("第 8 步 任务行 = %d, want 20", taskCount)
	}

	// ---- 9 轮询到结束：全部 done，云端仍 1 次，/prompt 次数 = 任务数 ----
	status := e.runAndWait(planID)
	counts := mapOf(status["counts"])
	if num(counts[string(nightrun.TaskDone)]) != taskCount {
		t.Fatalf("第 9 步 done = %v, want %d（状态 %v）", counts[string(nightrun.TaskDone)], taskCount, status)
	}
	if num(status["planned"]) != taskCount {
		t.Fatalf("第 9 步 planned = %v, want %d", status["planned"], taskCount)
	}
	if calls := e.director.CallCount(); calls != 1 {
		t.Fatalf("第 9 步 运行期间云端 CallCount = %d, want 1（夜跑零云端调用）", calls)
	}
	if got := e.comfy.count("prompt"); got != taskCount {
		t.Fatalf("第 9 步 /prompt 次数 = %d, want %d（任务数）", got, taskCount)
	}

	// ---- 10 读 frozen_plan.json → 哈希与第 8 步一致 ----
	frozenRaw, err := os.ReadFile(frozenPath)
	if err != nil {
		t.Fatalf("第 10 步 读冻结快照: %v", err)
	}
	sum := sha256.Sum256(frozenRaw)
	if got := hex.EncodeToString(sum[:]); got != step8SHA {
		t.Fatalf("第 10 步 冻结快照哈希 %s 与第 8 步 %s 不一致", got, step8SHA)
	}
	if strings.Contains(string(frozenRaw), "prompt") {
		t.Fatalf("第 10 步 冻结快照里出现了生成参数: %s", string(frozenRaw))
	}

	// ---- 11 对账：缺失 0，孤儿 0 ----
	reconcile := e.ok("GET", "/api/zmf/gacha/run/"+planID+"/reconcile", nil)
	if missing := listOf(reconcile["missing_artifacts"]); len(missing) != 0 {
		t.Fatalf("第 11 步 缺失产物 %v", missing)
	}
	if orphan := listOf(reconcile["orphan_artifacts"]); len(orphan) != 0 {
		t.Fatalf("第 11 步 孤儿产物 %v", orphan)
	}
	if num(reconcile["completed"]) != taskCount {
		t.Fatalf("第 11 步 对账 completed = %v, want %d", reconcile["completed"], taskCount)
	}

	// ---- 12 新会话 source=batch → 待审队列包含本批全部产物 ----
	artifacts := e.artifacts(planID)
	if len(artifacts) != taskCount {
		t.Fatalf("第 12 步 产物文件 = %d, want %d", len(artifacts), taskCount)
	}
	init := e.ok("POST", "/api/zmf/gene/candidate-cache/init", map[string]any{
		"image_ids":  artifacts,
		"batch_date": time.Now().UTC().Format("2006-01-02"),
	})
	if num(init["inserted"]) != taskCount {
		t.Fatalf("第 12 步 候选缓存写入 = %v, want %d", init["inserted"], taskCount)
	}
	batchSession := e.ok("POST", "/api/zmf/review/session/start", map[string]any{
		"source":  review.SourceBatch,
		"plan_id": planID,
	})
	if text(batchSession["session_id"]) == "" || text(batchSession["source"]) != review.SourceBatch {
		t.Fatalf("第 12 步 batch 会话 = %v", batchSession)
	}
	queue := listOf(e.ok("GET", "/api/zmf/gene/candidate-cache", nil)["items"])
	queued := map[string]bool{}
	for _, raw := range queue {
		queued[text(mapOf(raw)["image_id"])] = true
	}
	for _, artifact := range artifacts {
		if !queued[artifact] {
			t.Fatalf("第 12 步 待审队列缺少产物 %s（队列 %v）", artifact, queued)
		}
	}

	// ---- 13 GET 卡池：活跃卡恰好 3 张，各有 sidecar ----
	pooled = map[string]bool{}
	for _, raw := range listOf(e.ok("GET", "/api/zmf/pool/cards", nil)["cards"]) {
		card := mapOf(raw)
		pooled[text(card["image_id"])] = true
	}
	if len(pooled) != 3 {
		t.Fatalf("第 13 步 活跃卡 = %d 张, want 3", len(pooled))
	}
	for index := 0; index < 3; index++ {
		image := e.images[index]
		if !pooled[image.ImageID] {
			t.Fatalf("第 13 步 卡池里没有 %s", image.ImageID)
		}
		sidecar := pool.SidecarPath(image.ImagePath)
		if _, err := os.Stat(sidecar); err != nil {
			t.Fatalf("第 13 步 %s 没有 sidecar: %v", image.ImageID, err)
		}
	}
}

// countUndoEvents 直接读审图事件表，作为「事件表里有 1 条 undo」的持久化证据。
// 这里只做读，不参与流程驱动。
func (e *env) countUndoEvents(sessionID string) int {
	e.t.Helper()
	db, err := openReadOnly(filepath.Join(e.dataDir, "review.sqlite"))
	if err != nil {
		e.t.Fatalf("打开审图库: %v", err)
	}
	defer func() { _ = db.Close() }()
	var count int
	err = db.QueryRow(
		`SELECT COUNT(*) FROM zmf_review_events WHERE session_id = ? AND verdict = 'undo'`, sessionID,
	).Scan(&count)
	if err != nil {
		e.t.Fatalf("统计 undo 事件: %v", err)
	}
	return count
}

// artifacts 列出本批产物目录里的图片文件名（不含扩展名），作为 image_id。
func (e *env) artifacts(planID string) []string {
	e.t.Helper()
	dir := filepath.Join(e.worksDir, "zmf-gacha", planID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		e.t.Fatalf("读取产物目录: %v", err)
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".png") {
			continue
		}
		out = append(out, strings.TrimSuffix(name, ".png"))
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------
// T-P7-13
// ---------------------------------------------------------------------------

func TestE2EUnknownThenResume(t *testing.T) {
	// TaskTimeout 只在这个测试里缩短：拿到 prompt_id 之后 /history 断连，任务
	// 会以「状态不明」收尾，而不是干等 30 分钟。
	const faultTimeout = 400 * time.Millisecond
	e := newEnv(t, comfyOptions{DropHistoryFor: 2}, faultTimeout)

	session := e.ok("POST", "/api/zmf/review/session/start", map[string]any{"source": review.SourceHistory406})
	sessionID := text(session["session_id"])
	if code, out := e.do("POST", "/api/zmf/review/judge", map[string]any{
		"session_id": sessionID,
		"image_id":   e.images[0].ImageID,
		"task_id":    "task-01",
		"verdict":    review.VerdictLike,
	}); code != http.StatusOK {
		t.Fatalf("判定喜欢应 200，实际 %d %v", code, out)
	}
	e.ok("POST", "/api/zmf/review/session/end", map[string]any{"session_id": sessionID})

	planID, jobs := e.planBatch(3)
	taskCount := e.writeTaskManifest(planID, jobs)
	if taskCount != 3 {
		t.Fatalf("任务行 = %d, want 3", taskCount)
	}
	e.approve(planID)

	// ---- 1 第 2 个任务拿到 prompt_id 后，桩在 /history 上断开连接 ----
	manifest, err := os.ReadFile(filepath.Join(e.dataDir, "plans", planID, "tasks.json"))
	if err != nil {
		t.Fatalf("读冻结任务清单: %v", err)
	}
	var frozen nightrun.FrozenTasks
	if err := json.Unmarshal(manifest, &frozen); err != nil {
		t.Fatalf("解析冻结任务清单: %v", err)
	}
	if len(frozen.Tasks) != taskCount {
		t.Fatalf("冻结任务清单 = %d 行, want %d", len(frozen.Tasks), taskCount)
	}
	secondIDem := nightrun.IdemKey(frozen.Tasks[1].JobID, frozen.Tasks[1].Seed)

	e.ok("POST", "/api/zmf/gacha/run", map[string]any{"plan_id": planID})
	if !e.comfy.waitDropped(stepWait) {
		t.Fatalf("第 1 步 等不到第 2 个任务的 /history 断连")
	}
	secondPrompt := e.comfy.promptIDFor(secondIDem)
	if secondPrompt == "" {
		t.Fatalf("第 1 步 第 2 个任务没有拿到 prompt_id")
	}
	if got := e.comfy.submitCount(secondIDem); got != 1 {
		t.Fatalf("第 1 步 第 2 个任务 /prompt 次数 = %d, want 1", got)
	}

	// ---- 2 模拟进程重启：先关调度器，再关掉全部 SQLite，重新加载同一个库 ----
	e.ok("POST", "/api/zmf/gacha/run/"+planID+"/stop", nil)
	e.waitIdle(planID)

	// 断连之后它的结果只能靠查询确认，所以此刻必须是 unknown，而不是 done：
	// 否则下面的「通过 /history 接管」就没有被真正验证。
	if status := e.taskStatus(planID, secondIDem); status != nightrun.TaskUnknown {
		t.Fatalf("第 2 步 第 2 个任务状态 = %s, want unknown", status)
	}

	beforeSHA := e.frozenSHA(planID)
	// ComfyUI 恢复可达，然后重启进程。
	e.comfy.release()
	e.restart(faultTimeout)

	// ---- 3 第 2 个任务没有被再次 POST /prompt，而是通过 /history 接管为 done ----
	e.runAndWait(planID)

	if got := e.comfy.submitCount(secondIDem); got != 1 {
		t.Fatalf("第 3 步 重启后第 2 个任务 /prompt 次数 = %d, want 1（绝不重发）", got)
	}
	if got := e.comfy.historyCount(secondPrompt); got < 2 {
		t.Fatalf("第 3 步 第 2 个任务的 /history 次数 = %d, want ≥2（断连一次 + 接管一次）", got)
	}
	tasks := e.planTasks(planID)
	if len(tasks) != taskCount {
		t.Fatalf("第 3 步 任务表 = %d 行, want %d", len(tasks), taskCount)
	}
	secondDone := false
	for _, task := range tasks {
		if task.IdemKey == secondIDem {
			secondDone = task.Status == nightrun.TaskDone
		}
	}
	if !secondDone {
		t.Fatalf("第 3 步 第 2 个任务没有通过 /history 接管为 done（任务表 %+v）", tasks)
	}

	// ---- 4 其余任务都只提交一次，frozen_plan 哈希不变 ----
	for _, task := range tasks {
		if got := e.comfy.submitCount(task.IdemKey); got != 1 {
			t.Fatalf("第 4 步 任务 %s 的 /prompt 次数 = %d, want 1", task.IdemKey, got)
		}
	}
	if got := e.comfy.count("prompt"); got != taskCount {
		t.Fatalf("第 4 步 总 /prompt 次数 = %d, want %d", got, taskCount)
	}
	if after := e.frozenSHA(planID); after != beforeSHA {
		t.Fatalf("第 4 步 frozen_plan 哈希变了: %s → %s", beforeSHA, after)
	}
}

// taskStatus 读一条任务的状态。
func (e *env) taskStatus(planID, idemKey string) nightrun.TaskStatus {
	e.t.Helper()
	for _, task := range e.planTasks(planID) {
		if task.IdemKey == idemKey {
			return task.Status
		}
	}
	e.t.Fatalf("任务 %s 不在计划 %s 里", idemKey, planID)
	return ""
}

// frozenSHA 返回冻结快照的 sha256 与同名 .sha256 文件是否一致。
func (e *env) frozenSHA(planID string) string {
	e.t.Helper()
	plan := e.ok("GET", "/api/zmf/gacha/plan/"+planID, nil)
	path := text(plan["frozen_path"])
	if path == "" {
		e.t.Fatalf("计划 %s 没有冻结快照", planID)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatalf("读冻结快照: %v", err)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	stored, err := os.ReadFile(path + ".sha256")
	if err != nil {
		e.t.Fatalf("读冻结快照哈希文件: %v", err)
	}
	if strings.TrimSpace(string(stored)) != got {
		e.t.Fatalf("冻结快照哈希文件 %q 与快照 %q 不一致", strings.TrimSpace(string(stored)), got)
	}
	return got
}

// planTasks 直接读夜跑任务表，用于断言 unknown 的接管结果。只读。
func (e *env) planTasks(planID string) []nightrun.RunTask {
	e.t.Helper()
	db, err := openReadOnly(filepath.Join(e.dataDir, "run.sqlite"))
	if err != nil {
		e.t.Fatalf("打开夜跑库: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(
		`SELECT idem_key, job_id, seed, status, COALESCE(prompt_id, '')
		   FROM zmf_run_tasks WHERE plan_id = ? ORDER BY rowid ASC`, planID)
	if err != nil {
		e.t.Fatalf("读夜跑任务: %v", err)
	}
	defer rows.Close()
	out := make([]nightrun.RunTask, 0, 8)
	for rows.Next() {
		var task nightrun.RunTask
		var status string
		if err := rows.Scan(&task.IdemKey, &task.JobID, &task.Seed, &status, &task.PromptID); err != nil {
			e.t.Fatalf("扫描夜跑任务: %v", err)
		}
		task.Status = nightrun.TaskStatus(status)
		out = append(out, task)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("遍历夜跑任务: %v", err)
	}
	return out
}

// openReadOnly 打开一个只读 SQLite 连接，避免测试侧影响被测进程的写入。
func openReadOnly(path string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro&_pragma=busy_timeout(5000)")
}
