package director

// P3 director tests: T-P3-01 .. T-P3-12. Every test opens its own database and
// snapshot root under t.TempDir(); every cloud call goes to an httptest server.
// No real cloud, no port 3415, no network.
//
// The api key used here is a fake sentinel value, never a real secret.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testAPIKey = "sk-SENTINEL-P3-DO-NOT-LEAK-9f3c"

var testNow = func() time.Time {
	return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
}

// ---------------------------------------------------------------------------
// Test doubles
// ---------------------------------------------------------------------------

type fakeCards struct {
	mu    sync.Mutex
	cards map[string]CardBrief
	order []string
}

func newFakeCards() *fakeCards {
	f := &fakeCards{cards: map[string]CardBrief{}}
	roles := []string{"女剑客", "游侠", "乐师", "画师", "药师"}
	for i := 0; i < 5; i++ {
		f.add(CardBrief{
			CardID:         fmt.Sprintf("PC-%03d", i+1),
			ShortName:      fmt.Sprintf("卡%d", i+1),
			Role:           roles[i],
			PrimaryColor:   "月白",
			Shot:           "中景",
			Pose:           "回望",
			BackgroundType: "庭院",
			LightFamily:    "柔光",
			Score:          3.5,
			LastUsedAt:     time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC),
		})
	}
	return f
}

func (f *fakeCards) add(card CardBrief) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.cards[card.CardID]; !exists {
		f.order = append(f.order, card.CardID)
	}
	f.cards[card.CardID] = card
}

func (f *fakeCards) ActiveCard(id string) (CardBrief, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	card, ok := f.cards[id]
	if !ok {
		return CardBrief{}, ErrCardNotFound
	}
	return card, nil
}

func (f *fakeCards) ActiveCards() ([]CardBrief, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]CardBrief, 0, len(f.order))
	for _, id := range f.order {
		out = append(out, f.cards[id])
	}
	return out, nil
}

// scriptedCloud answers with a fixed queue of assistant contents. A non-2xx
// status or echoAuth is used by the key-leak test.
type scriptedCloud struct {
	mu        sync.Mutex
	responses []string
	index     int
	status    int
	echoAuth  bool
}

func (s *scriptedCloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	status := s.status
	echo := s.echoAuth
	var content string
	switch {
	case s.index < len(s.responses):
		content = s.responses[s.index]
		s.index++
	case len(s.responses) > 0:
		content = s.responses[len(s.responses)-1]
	}
	s.mu.Unlock()

	if status >= 400 {
		w.WriteHeader(status)
		if echo {
			_, _ = fmt.Fprintf(w, "provider auth=%s", r.Header.Get("Authorization"))
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []any{
			map[string]any{"message": map[string]any{"role": "assistant", "content": content}},
		},
	})
}

// ---------------------------------------------------------------------------
// Harness
// ---------------------------------------------------------------------------

type harness struct {
	svc     *Service
	api     *DirectorAPI
	client  *Client
	cards   *fakeCards
	cloud   *scriptedCloud
	server  *httptest.Server
	logBuf  *bytes.Buffer
	dataDir string
}

func newHarness(t *testing.T, responses []string) *harness {
	t.Helper()
	dataDir := t.TempDir()
	cards := newFakeCards()
	cloud := &scriptedCloud{responses: responses}
	server := httptest.NewServer(cloud)
	t.Cleanup(server.Close)

	logBuf := &bytes.Buffer{}
	client, err := NewClient(CloudConfig{
		BaseURL: server.URL,
		Model:   "test-model",
		APIKey:  testAPIKey,
		Timeout: 5 * time.Second,
		Log:     logBuf,
	})
	if err != nil {
		t.Fatalf("构造云端客户端: %v", err)
	}
	svc, err := NewService(ServiceConfig{
		DBPath:  filepath.Join(dataDir, "director.db"),
		DataDir: dataDir,
		Client:  client,
		Cards:   cards,
		Settings: Settings{
			Aspect:            "2:3",
			AllowedElements:   []string{"月门", "灯市"},
			ForbiddenElements: []string{"现代建筑"},
			History:           []string{"旧题一", "旧题二"},
		},
		Now: testNow,
	})
	if err != nil {
		t.Fatalf("构造导演服务: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	return &harness{
		svc:     svc,
		api:     &DirectorAPI{Service: svc},
		client:  client,
		cards:   cards,
		cloud:   cloud,
		server:  server,
		logBuf:  logBuf,
		dataDir: dataDir,
	}
}

func (h *harness) do(t *testing.T, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return doJSON(t, h.api.Handler(), method, target, body)
}

func doJSON(t *testing.T, handler http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("编码请求体: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func decodePlan(t *testing.T, rr *httptest.ResponseRecorder) planView {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %s", rr.Code, rr.Body.String())
	}
	var view planView
	if err := json.Unmarshal(rr.Body.Bytes(), &view); err != nil {
		t.Fatalf("解析计划响应: %v (%s)", err, rr.Body.String())
	}
	return view
}

func decodeErrorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误响应: %v (%s)", err, rr.Body.String())
	}
	code, _ := body["code"].(string)
	return code
}

// jobMap is one cloud job with sane defaults; overrides replace single keys.
func jobMap(overrides map[string]any) map[string]any {
	job := map[string]any{
		"title":              "默认题目",
		"anchor_card_id":     "PC-001",
		"subject_source":     "PC-001",
		"costume_source":     "PC-001",
		"background_source":  "PC-003",
		"composition_source": "PC-001",
		"locked_layers":      []string{"subject", "costume"},
		"action":             "右手扶剑",
		"allowed_env":        []string{"月门", "灯市"},
		"added":              []string{},
		"story_short":        "回望来路",
		"seed_count":         1,
	}
	for key, value := range overrides {
		job[key] = value
	}
	return job
}

func jobsContent(jobs ...map[string]any) string {
	data, err := json.Marshal(map[string]any{"jobs": jobs})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func manyJobs(count, seed int) []map[string]any {
	jobs := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		jobs = append(jobs, jobMap(map[string]any{
			"title":      fmt.Sprintf("题目%03d", i+1),
			"seed_count": seed,
		}))
	}
	return jobs
}

// ---------------------------------------------------------------------------
// T-P3-01 .. T-P3-12
// ---------------------------------------------------------------------------

func TestDirectorOneCallPerBatch(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(20, 1)...)})
	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 20})
	view := decodePlan(t, rr)
	if len(view.Jobs) != 20 {
		t.Fatalf("期望 20 个 job，实际 %d", len(view.Jobs))
	}
	if got := h.client.CallCount(); got != 1 {
		t.Fatalf("规划 20 个 job 只应发起 1 次云端请求，实际 %d", got)
	}
}

func TestDirectorAddedTriggersRetry(t *testing.T) {
	withAdded := jobMap(map[string]any{"added": []string{"凭空出现的花枝"}})
	clean := jobMap(map[string]any{"added": []string{}})
	h := newHarness(t, []string{jobsContent(withAdded), jobsContent(clean)})

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 1})
	view := decodePlan(t, rr)
	if len(view.Jobs) != 1 {
		t.Fatalf("期望 1 个 job，实际 %d", len(view.Jobs))
	}
	if len(view.Jobs[0].Added) != 0 {
		t.Fatalf("重写后 added 应为空，实际 %v", view.Jobs[0].Added)
	}
	if got := h.client.CallCount(); got != 2 {
		t.Fatalf("added 非空应触发 1 次重写，云端调用应为 2，实际 %d", got)
	}
}

func TestDirectorAddedTwiceCancels(t *testing.T) {
	withAdded := jobMap(map[string]any{"added": []string{"凭空出现的花枝"}})
	// Initial answer + two rewrites all carry added: three calls total.
	h := newHarness(t, []string{
		jobsContent(withAdded),
		jobsContent(withAdded),
		jobsContent(withAdded),
	})

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 1})
	view := decodePlan(t, rr)
	if len(view.Jobs) != 1 {
		t.Fatalf("期望 1 个 job，实际 %d", len(view.Jobs))
	}
	if view.Jobs[0].Status != JobCancelled {
		t.Fatalf("两次重写后 added 仍非空，status 应为 cancelled，实际 %q", view.Jobs[0].Status)
	}
	if view.Jobs[0].Code != "director_added_rejected" {
		t.Fatalf("cancelled job 应带 director_added_rejected，实际 %q", view.Jobs[0].Code)
	}
	if got := h.client.CallCount(); got != 3 {
		t.Fatalf("应为 1 次初稿 + 2 次重写 = 3 次调用，实际 %d", got)
	}
}

func TestDirectorInvalidSourceRejected(t *testing.T) {
	bad := jobMap(map[string]any{"subject_source": "PC-999"})
	h := newHarness(t, []string{jobsContent(bad)})

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 1})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("source 引用不存在卡应 422，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if code := decodeErrorCode(t, rr); code != "director_invalid_source" {
		t.Fatalf("期望 code=director_invalid_source，实际 %q", code)
	}
}

func TestDirectorNoPromptInResponse(t *testing.T) {
	const promptSentinel = "PROMPT-SENTINEL-P3-SHOULD-BE-DROPPED"
	const negativeSentinel = "NEGATIVE-SENTINEL-P3-SHOULD-BE-DROPPED"
	job := jobMap(map[string]any{
		"prompt":   promptSentinel,
		"cfg":      7.5,
		"steps":    30,
		"negative": negativeSentinel,
	})
	h := newHarness(t, []string{jobsContent(job)})

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 1})
	view := decodePlan(t, rr)
	if len(view.Jobs) != 1 {
		t.Fatalf("期望 1 个 job，实际 %d", len(view.Jobs))
	}
	if strings.Contains(rr.Body.String(), promptSentinel) || strings.Contains(rr.Body.String(), negativeSentinel) {
		t.Fatalf("创建响应体不应包含云端 prompt/negative: %s", rr.Body.String())
	}

	detail := h.do(t, http.MethodGet, "/api/zmf/gacha/plan/"+view.PlanID, nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("读取计划详情失败: %d %s", detail.Code, detail.Body.String())
	}
	if strings.Contains(detail.Body.String(), promptSentinel) || strings.Contains(detail.Body.String(), negativeSentinel) {
		t.Fatalf("计划详情不应包含云端 prompt/negative: %s", detail.Body.String())
	}

	stored, err := h.svc.GetJob(view.Jobs[0].JobID)
	if err != nil {
		t.Fatalf("读取落库 job: %v", err)
	}
	raw, err := json.Marshal(toJobView(stored))
	if err != nil {
		t.Fatalf("编码 job view: %v", err)
	}
	if strings.Contains(string(raw), `"prompt"`) || strings.Contains(string(raw), `"negative"`) {
		t.Fatalf("落库 job 不应含 prompt/negative 字段: %s", string(raw))
	}
}

func TestDirectorSeedCountClamped(t *testing.T) {
	jobs := []map[string]any{
		jobMap(map[string]any{"title": "九张", "seed_count": 9}),
		jobMap(map[string]any{"title": "零张", "seed_count": 0}),
		jobMap(map[string]any{"title": "三张", "seed_count": 3}),
	}
	h := newHarness(t, []string{jobsContent(jobs...)})

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 3})
	view := decodePlan(t, rr)
	got := map[string]int{}
	for _, job := range view.Jobs {
		got[job.Title] = job.SeedCount
	}
	if got["九张"] != 4 {
		t.Fatalf("seed_count=9 应截断为 4，实际 %d", got["九张"])
	}
	if got["零张"] != 2 {
		t.Fatalf("seed_count=0 应设为 2，实际 %d", got["零张"])
	}
	if got["三张"] != 3 {
		t.Fatalf("seed_count=3 应保持 3，实际 %d", got["三张"])
	}
}

func TestDirectorBatchCapped(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(120, 4)...)})

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 120})
	view := decodePlan(t, rr)
	total := 0
	for _, job := range view.Jobs {
		total += job.SeedCount
	}
	if total > MaxBatchImages {
		t.Fatalf("总出图数 %d 超过上限 %d", total, MaxBatchImages)
	}
	if len(view.Jobs) >= 120 {
		t.Fatalf("120×4=480 应被截断，实际仍保留 %d 个 job", len(view.Jobs))
	}
	if len(view.Jobs) != 101 || total != 404 {
		t.Fatalf("期望保留 101 个 job / 404 张，实际 %d 个 / %d 张", len(view.Jobs), total)
	}
	if view.TotalJobs != 101 {
		t.Fatalf("total_jobs 应为 101，实际 %d", view.TotalJobs)
	}
}

func TestFreezeWritesSha256(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(3, 2)...)})
	plan := decodePlan(t, h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 3}))

	approveRR := h.do(t, http.MethodPost, "/api/zmf/gacha/approve", map[string]any{"plan_id": plan.PlanID})
	approved := decodePlan(t, approveRR)
	if approved.FrozenPath == "" {
		t.Fatalf("审核通过后应返回冻结快照路径")
	}
	slashPath := filepath.ToSlash(approved.FrozenPath)
	if !strings.HasSuffix(slashPath, "/plans/2026-12-04/B1/frozen_plan.json") {
		t.Fatalf("冻结路径格式应为 plans/{date}/B{n}/frozen_plan.json，实际 %s", slashPath)
	}
	data, err := os.ReadFile(approved.FrozenPath)
	if err != nil {
		t.Fatalf("读取冻结快照: %v", err)
	}
	shaBytes, err := os.ReadFile(approved.FrozenPath + ".sha256")
	if err != nil {
		t.Fatalf("读取 .sha256: %v", err)
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	if strings.TrimSpace(string(shaBytes)) != want {
		t.Fatalf(".sha256 与快照实际哈希不一致: 文件=%q 实际=%q", strings.TrimSpace(string(shaBytes)), want)
	}
	if want != approved.PlanSHA256 {
		t.Fatalf("快照哈希与计划记录不一致: 快照=%q 计划=%q", want, approved.PlanSHA256)
	}
}

func TestFrozenPlanImmutable(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(2, 1)...)})
	plan := decodePlan(t, h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 2}))
	if len(plan.Jobs) != 2 {
		t.Fatalf("期望 2 个 job，实际 %d", len(plan.Jobs))
	}
	approveRR := h.do(t, http.MethodPost, "/api/zmf/gacha/approve", map[string]any{"plan_id": plan.PlanID})
	if approveRR.Code != http.StatusOK {
		t.Fatalf("审核冻结失败: %d %s", approveRR.Code, approveRR.Body.String())
	}

	cancelRR := h.do(t, http.MethodPost, "/api/zmf/gacha/cancel-job", map[string]any{"job_id": plan.Jobs[0].JobID})
	if cancelRR.Code != http.StatusConflict {
		t.Fatalf("冻结后修改应 409，实际 %d: %s", cancelRR.Code, cancelRR.Body.String())
	}
	if code := decodeErrorCode(t, cancelRR); code != "plan_frozen" {
		t.Fatalf("期望 code=plan_frozen，实际 %q", code)
	}
}

func TestApproveRequiresHuman(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(1, 1)...)})
	plan := decodePlan(t, h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 1}))

	rr := h.do(t, http.MethodPost, "/api/zmf/gacha/approve", map[string]any{"plan_id": plan.PlanID, "approved_by": "agent"})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("approved_by 非 human 应 422，实际 %d: %s", rr.Code, rr.Body.String())
	}
	if code := decodeErrorCode(t, rr); code != "plan_not_approved" {
		t.Fatalf("期望 code=plan_not_approved，实际 %q", code)
	}

	detail := decodePlan(t, h.do(t, http.MethodGet, "/api/zmf/gacha/plan/"+plan.PlanID, nil))
	if detail.ApprovedBy != "" {
		t.Fatalf("非 human 审核不应写入 approved_by，实际 %q", detail.ApprovedBy)
	}
	if detail.Frozen {
		t.Fatalf("非 human 审核不应冻结计划")
	}
}

func TestNoCloudCallDuringRun(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(3, 2)...)})
	plan := decodePlan(t, h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 3}))
	if plan.TotalJobs != 3 {
		t.Fatalf("期望 3 个 job，实际 %d", plan.TotalJobs)
	}
	approveRR := h.do(t, http.MethodPost, "/api/zmf/gacha/approve", map[string]any{"plan_id": plan.PlanID})
	if approveRR.Code != http.StatusOK {
		t.Fatalf("审核冻结失败: %d %s", approveRR.Code, approveRR.Body.String())
	}

	// Dedicated cloud handle for the run phase. If the frozen run ever calls
	// the cloud, both counters rise above zero.
	var tripwireHits atomic.Int64
	tripwire := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tripwireHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(tripwire.Close)
	runClient, err := NewClient(CloudConfig{
		BaseURL: tripwire.URL,
		Model:   "run-model",
		APIKey:  testAPIKey,
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("构造夜跑客户端: %v", err)
	}

	runner := NewRunner(h.svc.db, h.dataDir, runClient)
	result, err := runner.Run(context.Background(), plan.PlanID)
	if err != nil {
		t.Fatalf("冻结运行失败: %v", err)
	}
	if len(result.Jobs) != 3 {
		t.Fatalf("冻结运行应读到 3 个 job，实际 %d", len(result.Jobs))
	}
	if got := runClient.CallCount(); got != 0 {
		t.Fatalf("夜跑期间云端 client 调用计数应恒为 0，实际 %d", got)
	}
	if got := runner.CloudCalls(); got != 0 {
		t.Fatalf("夜跑 Runner 云端调用计数应恒为 0，实际 %d", got)
	}
	if got := tripwireHits.Load(); got != 0 {
		t.Fatalf("夜跑不应命中云端，实际 %d 次", got)
	}
}

func TestApiKeyNeverInResponse(t *testing.T) {
	h := newHarness(t, []string{jobsContent(manyJobs(2, 1)...)})
	var bodies bytes.Buffer
	collect := func(rr *httptest.ResponseRecorder) {
		bodies.WriteString(rr.Body.String())
		if strings.Contains(rr.Body.String(), testAPIKey) {
			t.Fatalf("响应体泄露 api_key: %s", rr.Body.String())
		}
	}

	planRR := h.do(t, http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 2})
	collect(planRR)
	plan := decodePlan(t, planRR)
	collect(h.do(t, http.MethodGet, "/api/zmf/gacha/plan/"+plan.PlanID, nil))
	collect(h.do(t, http.MethodPost, "/api/zmf/gacha/approve", map[string]any{"plan_id": plan.PlanID}))
	collect(h.do(t, http.MethodPost, "/api/zmf/gacha/cancel-job", map[string]any{"job_id": plan.Jobs[0].JobID}))
	collect(h.do(t, http.MethodPost, "/api/zmf/gacha/approve", map[string]any{"plan_id": plan.PlanID, "approved_by": "agent"}))

	// Failure path: the provider echoes the Authorization header into a 500
	// body. The client must redact it before it becomes an error or response.
	failDir := t.TempDir()
	failCloud := &scriptedCloud{status: http.StatusInternalServerError, echoAuth: true}
	failServer := httptest.NewServer(failCloud)
	t.Cleanup(failServer.Close)
	var failLog bytes.Buffer
	failClient, err := NewClient(CloudConfig{
		BaseURL: failServer.URL,
		Model:   "test-model",
		APIKey:  testAPIKey,
		Timeout: 5 * time.Second,
		Log:     &failLog,
	})
	if err != nil {
		t.Fatalf("构造失败路径客户端: %v", err)
	}
	failSvc, err := NewService(ServiceConfig{
		DBPath:  filepath.Join(failDir, "director.db"),
		DataDir: failDir,
		Client:  failClient,
		Cards:   newFakeCards(),
		Now:     testNow,
	})
	if err != nil {
		t.Fatalf("构造失败路径服务: %v", err)
	}
	t.Cleanup(func() { _ = failSvc.Close() })
	collect(doJSON(t, (&DirectorAPI{Service: failSvc}).Handler(), http.MethodPost, "/api/zmf/gacha/plan", map[string]any{"world_id": "world-1", "count": 1}))

	if strings.Contains(bodies.String(), testAPIKey) {
		t.Fatalf("所有 director 接口响应体合计泄露 api_key")
	}
	for name, buf := range map[string]*bytes.Buffer{"success": h.logBuf, "failure": &failLog} {
		if strings.Contains(buf.String(), testAPIKey) {
			t.Fatalf("%s 日志泄露 api_key: %s", name, buf.String())
		}
		if !strings.Contains(buf.String(), Redacted) {
			t.Fatalf("%s 日志应包含脱敏标记 %q，实际: %s", name, Redacted, buf.String())
		}
	}
}
