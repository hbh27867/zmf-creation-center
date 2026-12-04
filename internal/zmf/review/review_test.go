package review_test

// P7-B 审图口径的机器证据：
//   T-P7-05 TestViewedCountsAllVerdicts      喜欢 2、不要 1、跳过 1 → viewed=4
//   T-P7-06 TestLikeRateExcludesSkip         同一批数据 → like_rate=2/3
//   T-P7-07 TestLikeRateNullWhenNoDenominator 只有跳过 → like_rate 为 null
//   T-P7-08 TestUndoAppendsNotDeletes        撤回后事件 +1，原事件仍在，统计回退
//   T-P7-09 TestUndoLikeRemovesFreshCard     撤回刚产生的喜欢 → 卡、权重、sidecar 全消失
//   T-P7-10 TestUndoLikeHidesReusedCard      卡已被复用 → 变 hidden，不删除
//
// 另外两条守门：会话结束时入队并只跑一次提取（且零云端调用），以及缺出图单
// 的图记为 failed 而不是写出半张卡。
//
// 全部在 t.TempDir() 内，用真实 pool / gene 存储；不连真实 ComfyUI，不发任何
// 云端请求（云端桩只计数，期望值为 0）。

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/review"
)

type fixture struct {
	t          *testing.T
	dir        string
	pool       *pool.Pool
	genes      *gene.Store
	queue      *gene.ExtractQueue
	review     *review.Reviewer
	events     *sql.DB
	poolDB     *sql.DB
	imagesDir  string
	specs      *gene.FileSpecSource
	cloudCalls *int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gacha.sqlite")

	genes, err := gene.Open(dbPath)
	if err != nil {
		t.Fatalf("打开基因库失败: %v", err)
	}
	t.Cleanup(func() { _ = genes.Close() })

	cards, err := pool.Open(dbPath)
	if err != nil {
		t.Fatalf("打开卡池失败: %v", err)
	}
	t.Cleanup(func() { _ = cards.Close() })

	imagesDir := filepath.Join(dir, "images")
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		t.Fatalf("创建图片目录失败: %v", err)
	}
	specs := gene.NewFileSpecSource(filepath.Join(dir, "specs"))

	// 与 h_gacha.go 的装配一致：图片路径决定 sidecar 的位置。
	resolve := func(imageID string) (string, error) {
		path := filepath.Join(imagesDir, imageID+".png")
		if _, err := os.Stat(path); err != nil {
			return "", nil
		}
		return path, nil
	}
	cards.SetImageResolver(resolve)

	queue, err := gene.NewExtractQueue(genes, specs, poolLiked{pool: cards})
	if err != nil {
		t.Fatalf("构造提取队列失败: %v", err)
	}

	reviewPath := filepath.Join(dir, "review.sqlite")
	reviewer, err := review.Open(review.Config{
		DBPath:  reviewPath,
		Cards:   &review.PoolCards{Pool: cards, Genes: genes, ImagePath: resolve},
		Extract: &review.GeneExtract{Queue: queue},
	})
	if err != nil {
		t.Fatalf("打开审图库失败: %v", err)
	}
	t.Cleanup(func() { _ = reviewer.Close() })

	events, err := sql.Open("sqlite", "file:"+filepath.ToSlash(reviewPath)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("打开审图事件库失败: %v", err)
	}
	t.Cleanup(func() { _ = events.Close() })

	poolDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("打开卡池库失败: %v", err)
	}
	t.Cleanup(func() { _ = poolDB.Close() })

	// 云端桩：任何一次出站请求都会被计数。默认路径的期望值恒为 0。
	var calls int64
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&calls, 1)
		http.Error(w, "云端不该被调用", http.StatusTeapot)
	}))
	t.Cleanup(cloud.Close)
	t.Setenv("ZMF_CLOUD_ENDPOINT", cloud.URL)

	return &fixture{
		t:          t,
		dir:        dir,
		pool:       cards,
		genes:      genes,
		queue:      queue,
		review:     reviewer,
		events:     events,
		poolDB:     poolDB,
		imagesDir:  imagesDir,
		specs:      specs,
		cloudCalls: &calls,
	}
}

// poolLiked 是 gene.LikedChecker 的真实实现：卡池里有一行就算喜欢。
type poolLiked struct{ pool *pool.Pool }

func (l poolLiked) IsLiked(imageID string) (bool, error) {
	_, err := l.pool.Get(pool.CardIDForImage(strings.TrimSpace(imageID)))
	if errors.Is(err, pool.ErrCardNotFound) {
		return false, nil
	}
	return err == nil, err
}

// like 是 /review/judge handler 注入同一个端口的替身：只有喜欢会写卡池。
func (f *fixture) like() review.HumanLike {
	return func(imageID, taskID string) error {
		return f.pool.Like(imageID, taskID, pool.ReviewerHuman)
	}
}

func (f *fixture) startSession() string {
	f.t.Helper()
	session, err := f.review.StartSession(review.SourceHistory406, "")
	if err != nil {
		f.t.Fatalf("开始会话失败: %v", err)
	}
	if strings.TrimSpace(session.SessionID) == "" {
		f.t.Fatal("会话号为空")
	}
	return session.SessionID
}

func (f *fixture) judge(sessionID, imageID, verdict string) review.Judgement {
	f.t.Helper()
	result, err := f.review.Judge(review.JudgeRequest{
		SessionID: sessionID,
		ImageID:   imageID,
		TaskID:    "task-" + imageID,
		Verdict:   verdict,
	}, f.like())
	if err != nil {
		f.t.Fatalf("判定 %s=%s 失败: %v", imageID, verdict, err)
	}
	return result
}

func (f *fixture) summary(sessionID string) review.Summary {
	f.t.Helper()
	summary, err := f.review.Summary(sessionID)
	if err != nil {
		f.t.Fatalf("读取统计失败: %v", err)
	}
	return summary
}

func (f *fixture) eventCount() int {
	f.t.Helper()
	var count int
	if err := f.events.QueryRow(`SELECT COUNT(*) FROM zmf_review_events`).Scan(&count); err != nil {
		f.t.Fatalf("统计事件行失败: %v", err)
	}
	return count
}

func (f *fixture) eventExists(eventID int64) bool {
	f.t.Helper()
	var one int
	err := f.events.QueryRow(`SELECT 1 FROM zmf_review_events WHERE event_id = ?`, eventID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		f.t.Fatalf("查询事件失败: %v", err)
	}
	return true
}

// writeImage 造一张占位图，只为让 sidecar 有落点。
func (f *fixture) writeImage(imageID string) string {
	f.t.Helper()
	path := filepath.Join(f.imagesDir, imageID+".png")
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		f.t.Fatalf("写占位图失败: %v", err)
	}
	return path
}

// writeSpec 造一份完整的出图单：字段取自 gene.SpecSourceData.check 的最低要求。
func (f *fixture) writeSpec(imageID string) {
	f.t.Helper()
	dir := filepath.Join(f.dir, "specs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatalf("创建出图单目录失败: %v", err)
	}
	doc := map[string]any{
		"image_id":            imageID,
		"source_image_sha256": "sha256-" + imageID,
		"ratio":               "16:9",
		"prompt_compiled":     "Style: 绢本设色; Subject: 女剑客 at top",
		"negative_full":       "lowres, extra fingers",
		"negative_baseline":   []string{"lowres"},
		"palette":             []string{"#1B2A41", "#C8A165"},
		"mood":                "雨夜",
		"story":               "她在等一场雪",
		"spec": map[string]any{
			"subject_type":  "女剑客",
			"shot":          "中景",
			"composition":   "三分法",
			"pose":          "回望",
			"bg_type":       "雨夜长街",
			"key_family":    "冷光",
			"costume_outer": "披风",
		},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		f.t.Fatalf("编码出图单失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, imageID+".json"), raw, 0o644); err != nil {
		f.t.Fatalf("写出图单失败: %v", err)
	}
}

// TestViewedCountsAllVerdicts 是 T-P7-05。
func TestViewedCountsAllVerdicts(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	f.judge(sessionID, "img-a", review.VerdictLike)
	f.judge(sessionID, "img-b", review.VerdictLike)
	f.judge(sessionID, "img-c", review.VerdictReject)
	f.judge(sessionID, "img-d", review.VerdictSkip)

	summary := f.summary(sessionID)
	if summary.Viewed != 4 {
		t.Fatalf("viewed 应为 4，实际 %d（%+v）", summary.Viewed, summary)
	}
	if summary.Liked != 2 || summary.Rejected != 1 || summary.Skipped != 1 {
		t.Fatalf("liked/rejected/skipped 应为 2/1/1，实际 %d/%d/%d", summary.Liked, summary.Rejected, summary.Skipped)
	}
	if summary.ActiveCards != 2 {
		t.Fatalf("卡池活跃数应为 2，实际 %d", summary.ActiveCards)
	}
}

// TestLikeRateExcludesSkip 是 T-P7-06。
func TestLikeRateExcludesSkip(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	f.judge(sessionID, "img-a", review.VerdictLike)
	f.judge(sessionID, "img-b", review.VerdictLike)
	f.judge(sessionID, "img-c", review.VerdictReject)
	f.judge(sessionID, "img-d", review.VerdictSkip)

	summary := f.summary(sessionID)
	if summary.LikeRate == nil {
		t.Fatal("有分母时 like_rate 不应为 null")
	}
	if want := 2.0 / 3.0; math.Abs(*summary.LikeRate-want) > 1e-9 {
		t.Fatalf("like_rate 应为 2/3=%v，实际 %v（跳过不能进分母）", want, *summary.LikeRate)
	}
}

// TestLikeRateNullWhenNoDenominator 是 T-P7-07。
func TestLikeRateNullWhenNoDenominator(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	f.judge(sessionID, "img-a", review.VerdictSkip)
	f.judge(sessionID, "img-b", review.VerdictSkip)

	summary := f.summary(sessionID)
	if summary.Viewed != 2 {
		t.Fatalf("跳过要计入 viewed，实际 viewed=%d", summary.Viewed)
	}
	if summary.LikeRate != nil {
		t.Fatalf("分母为 0 时 like_rate 必须是 null，实际 %v", *summary.LikeRate)
	}

	// 接口层也必须输出 JSON null，而不是 0。
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("序列化统计失败: %v", err)
	}
	if !strings.Contains(string(raw), `"like_rate":null`) {
		t.Fatalf("like_rate 必须序列化为 null，实际 %s", raw)
	}
}

// TestUndoAppendsNotDeletes 是 T-P7-08。
func TestUndoAppendsNotDeletes(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	f.judge(sessionID, "img-a", review.VerdictLike)
	f.judge(sessionID, "img-b", review.VerdictLike)
	f.judge(sessionID, "img-c", review.VerdictReject)
	last := f.judge(sessionID, "img-d", review.VerdictSkip)

	before := f.eventCount()
	if before != 4 {
		t.Fatalf("四次判定应有 4 条事件，实际 %d", before)
	}
	if got := f.summary(sessionID).Viewed; got != 4 {
		t.Fatalf("撤回前 viewed 应为 4，实际 %d", got)
	}

	result, err := f.review.Undo(sessionID)
	if err != nil {
		t.Fatalf("撤回失败: %v", err)
	}
	if result.UndoneEventID != last.EventID {
		t.Fatalf("应撤回最近一条判定 %d，实际 %d", last.EventID, result.UndoneEventID)
	}
	if after := f.eventCount(); after != before+1 {
		t.Fatalf("撤回必须追加事件行：撤回前 %d，撤回后 %d", before, after)
	}
	if !f.eventExists(last.EventID) {
		t.Fatal("原判定事件被删掉了，撤回只能追加补偿事件")
	}
	if !f.eventExists(result.UndoEventID) {
		t.Fatal("没有写入 undo 补偿事件")
	}

	summary := f.summary(sessionID)
	if summary.Viewed != 3 {
		t.Fatalf("撤回后 viewed 应回退到 3，实际 %d", summary.Viewed)
	}
	if summary.Skipped != 0 {
		t.Fatalf("撤回后 skipped 应为 0，实际 %d", summary.Skipped)
	}
}

// TestUndoLikeRemovesFreshCard 是 T-P7-09。
func TestUndoLikeRemovesFreshCard(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	imagePath := f.writeImage("img-a")
	f.judge(sessionID, "img-a", review.VerdictLike)

	cardID := pool.CardIDForImage("img-a")
	if _, err := f.pool.Get(cardID); err != nil {
		t.Fatalf("喜欢后卡池应有这张卡: %v", err)
	}
	if _, err := f.pool.Weight(cardID); err != nil {
		t.Fatalf("喜欢后应有权重行: %v", err)
	}
	sidecar := pool.SidecarPath(imagePath)
	if _, err := os.Stat(sidecar); err != nil {
		t.Fatalf("喜欢后应写出同名 sidecar: %v", err)
	}

	result, err := f.review.Undo(sessionID)
	if err != nil {
		t.Fatalf("撤回喜欢失败: %v", err)
	}
	if result.CardAction != "removed" {
		t.Fatalf("未被复用且未提取的卡应被删除，实际动作 %q（%s）", result.CardAction, result.Note)
	}

	if _, err := f.pool.Get(cardID); !errors.Is(err, pool.ErrCardNotFound) {
		t.Fatalf("卡池行应被删除，实际 err=%v", err)
	}
	if _, err := f.pool.Weight(cardID); !errors.Is(err, pool.ErrCardNotFound) {
		t.Fatalf("权重行应被删除，实际 err=%v", err)
	}
	if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
		t.Fatalf("同名 sidecar 应被删除，实际 err=%v", err)
	}
	if active := f.summary(sessionID).ActiveCards; active != 0 {
		t.Fatalf("撤回后卡池活跃数应为 0，实际 %d", active)
	}
	if viewed := f.summary(sessionID).Viewed; viewed != 0 {
		t.Fatalf("撤回后 viewed 应为 0，实际 %d", viewed)
	}
}

// TestUndoLikeHidesReusedCard 是 T-P7-10。
func TestUndoLikeHidesReusedCard(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	imagePath := f.writeImage("img-a")
	f.judge(sessionID, "img-a", review.VerdictLike)

	// P3 导演层还没有接线，没有公开的「复用一次」接口，这里直接写 reuse_count，
	// 与 P3 复用卡时的效果一致。
	cardID := pool.CardIDForImage("img-a")
	if _, err := f.poolDB.Exec(`UPDATE zmf_pool_cards SET reuse_count = 1 WHERE card_id = ?`, cardID); err != nil {
		t.Fatalf("标记复用失败: %v", err)
	}

	result, err := f.review.Undo(sessionID)
	if err != nil {
		t.Fatalf("撤回喜欢失败: %v", err)
	}
	if result.CardAction != "hidden" {
		t.Fatalf("已复用的卡应改为隐藏，实际动作 %q（%s）", result.CardAction, result.Note)
	}

	card, err := f.pool.Get(cardID)
	if err != nil {
		t.Fatalf("已复用的卡不能被删除: %v", err)
	}
	if card.Status != pool.StatusHidden {
		t.Fatalf("卡状态应为 hidden，实际 %q", card.Status)
	}
	if _, err := f.pool.Weight(cardID); err != nil {
		t.Fatalf("隐藏时权重行必须保留: %v", err)
	}
	if _, err := os.Stat(pool.SidecarPath(imagePath)); err != nil {
		t.Fatalf("隐藏时 sidecar 必须保留: %v", err)
	}
}

// TestEndSessionEnqueuesLikesAndExtracts 守门：会话结束只入队有效喜欢，只跑
// 一次批量提取，且默认 spec 路径零云端调用。
func TestEndSessionEnqueuesLikesAndExtracts(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	for _, imageID := range []string{"img-a", "img-b", "img-c"} {
		f.writeSpec(imageID)
		f.judge(sessionID, imageID, review.VerdictLike)
	}
	f.judge(sessionID, "img-d", review.VerdictReject)

	result, err := f.review.EndSession(sessionID)
	if err != nil {
		t.Fatalf("结束会话失败: %v", err)
	}
	if result.Queued != 3 {
		t.Fatalf("应入队 3 张喜欢，实际 %d", result.Queued)
	}
	if result.Report.Pending != 3 || result.Report.Extracted != 3 || result.Report.Failed != 0 {
		t.Fatalf("三张都应提取成功，实际 %+v", result.Report)
	}
	for _, imageID := range []string{"img-a", "img-b", "img-c"} {
		if _, _, err := f.genes.Get(gene.GeneIDForImage(imageID)); err != nil {
			t.Fatalf("%s 的基因卡应已写入: %v", imageID, err)
		}
	}
	if calls := atomic.LoadInt64(f.cloudCalls); calls != 0 {
		t.Fatalf("默认 spec 路径不允许任何云端调用，实际 %d 次", calls)
	}
	if !result.Summary.Ended {
		t.Fatal("结束后 summary.ended 应为 true")
	}
	if result.Summary.LikeRate == nil || math.Abs(*result.Summary.LikeRate-0.75) > 1e-9 {
		t.Fatalf("三个喜欢一个不要，like_rate 应为 3/4=0.75，实际 %v", result.Summary.LikeRate)
	}

	// 重复结束是幂等的：没有待处理行，也没有第二张卡。
	again, err := f.review.EndSession(sessionID)
	if err != nil {
		t.Fatalf("重复结束会话失败: %v", err)
	}
	if !again.AlreadyEnded {
		t.Fatal("第二次结束应报告 already_ended")
	}
	if again.Report.Pending != 0 || again.Report.Extracted != 0 {
		t.Fatalf("第二次结束不应再提取，实际 %+v", again.Report)
	}
}

// TestEndSessionMissingSpecFailsRow 守门：没有出图单的图记为 failed 并留下原因，
// 不写出半张卡。
func TestEndSessionMissingSpecFailsRow(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	f.judge(sessionID, "img-missing", review.VerdictLike)

	result, err := f.review.EndSession(sessionID)
	if err != nil {
		t.Fatalf("结束会话失败: %v", err)
	}
	if result.Report.Failed != 1 || result.Report.Extracted != 0 {
		t.Fatalf("缺出图单应记为 failed，实际 %+v", result.Report)
	}
	if _, _, err := f.genes.Get(gene.GeneIDForImage("img-missing")); !errors.Is(err, gene.ErrGeneCardNotFound) {
		t.Fatalf("缺出图单不能写出基因卡，实际 err=%v", err)
	}
	items, err := f.queue.Snapshot()
	if err != nil {
		t.Fatalf("读取队列失败: %v", err)
	}
	if len(items) != 1 || items[0].Status != gene.QueueFailed || !strings.Contains(items[0].Reason, "出图单") {
		t.Fatalf("失败行应带原因，实际 %+v", items)
	}
}

// TestUndoWithoutVerdict 守门：没有判定时撤回返回明确的错误，而不是静默成功。
func TestUndoWithoutVerdict(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	if _, err := f.review.Undo(sessionID); !errors.Is(err, review.ErrNothingToUndo) {
		t.Fatalf("空会话撤回应返回 ErrNothingToUndo，实际 %v", err)
	}
}

// TestJudgeRejectsUnknownVerdict 守门：verdict 只接受 like/reject/skip。
func TestJudgeRejectsUnknownVerdict(t *testing.T) {
	f := newFixture(t)
	sessionID := f.startSession()

	for _, verdict := range []string{"undo", "LIKE?", "", "superlike"} {
		if _, err := f.review.Judge(review.JudgeRequest{
			SessionID: sessionID,
			ImageID:   "img-a",
			TaskID:    "task-a",
			Verdict:   verdict,
		}, f.like()); !errors.Is(err, review.ErrInvalidVerdict) {
			t.Fatalf("verdict=%q 应被拒绝，实际 %v", verdict, err)
		}
	}
	if count := f.eventCount(); count != 0 {
		t.Fatalf("被拒绝的判定不能写事件，实际 %d 条", count)
	}
	if _, err := f.pool.Get(pool.CardIDForImage("img-a")); !errors.Is(err, pool.ErrCardNotFound) {
		t.Fatalf("被拒绝的判定不能进卡池，实际 err=%v", err)
	}
}
