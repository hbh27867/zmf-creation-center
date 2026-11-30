package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/harnesses"
	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
)

func TestCustomStyleLayoutSingleDescAndLocalPersistence(t *testing.T) {
	tmpImg := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(tmpImg, tinyPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	rr := doReq(t, h, srv.Token, "POST", "/api/mine/layouts", map[string]any{
		"name":        "双栏要点对照卡",
		"description": "左右 1:1 对称双栏，上方留白主标题区",
		"image":       tmpImg,
		"images":      []string{tmpImg},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("create custom layout failed: %d %s", rr.Code, rr.Body.String())
	}
	var layResp struct {
		Layout resources.Layout `json:"layout"`
		DocID  string           `json:"docId"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &layResp); err != nil {
		t.Fatal(err)
	}
	if layResp.Layout.ID != "MY-L-001" || layResp.Layout.PromptZh != "左右 1:1 对称双栏，上方留白主标题区" || layResp.Layout.PromptEn != layResp.Layout.PromptZh {
		t.Fatalf("unexpected custom layout: %+v", layResp.Layout)
	}
	if layResp.Layout.Image != tmpImg {
		t.Fatalf("expected cover %q, got %q", tmpImg, layResp.Layout.Image)
	}

	rrSync := doReq(t, h, srv.Token, "POST", "/api/mine/sync", nil)
	if rrSync.Code != http.StatusForbidden || !strings.Contains(rrSync.Body.String(), `"code":"website_feature_disabled"`) {
		t.Fatalf("website sync was not disabled: %d %s", rrSync.Code, rrSync.Body.String())
	}

	rrList := doReq(t, h, srv.Token, "GET", "/api/mine/layouts", nil)
	if rrList.Code != http.StatusOK || !strings.Contains(rrList.Body.String(), "MY-L-001") || !strings.Contains(rrList.Body.String(), "双栏要点对照卡") {
		t.Fatalf("local layout was not preserved: %d %s", rrList.Code, rrList.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled resource sync made %d website calls", got)
	}
}

func TestCustomStyleHarnessImageArgsAndProviderSuggestName(t *testing.T) {
	codexArgs, _ := harnesses.BuildArgsWithImages("codex", "gpt-5", nil, "analyze", "/tmp/out.txt", []string{"/tmp/a.png"})
	if !strings.Contains(strings.Join(codexArgs, " "), "-i /tmp/a.png") {
		t.Fatalf("codex should pass -i image flag, got %v", codexArgs)
	}
	ocArgs, _ := harnesses.BuildArgsWithImages("opencode", "sonnet", nil, "analyze", "", []string{"/tmp/a.png"})
	if !strings.Contains(strings.Join(ocArgs, " "), "-f /tmp/a.png") {
		t.Fatalf("opencode should pass -f image flag, got %v", ocArgs)
	}
	claudeArgs, _ := harnesses.BuildArgsWithImages("claude", "sonnet", nil, "analyze", "", []string{"/tmp/img/a.png"})
	joinedClaude := strings.Join(claudeArgs, " ")
	if !strings.Contains(joinedClaude, "--tools Read") || !strings.Contains(joinedClaude, "--add-dir") {
		t.Fatalf("claude with images should enable read-only Read tool + --add-dir, got %v", claudeArgs)
	}

	var siteCalls, providerCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()
	mockAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"name\":\"三段卡片排版\",\"description\":\"顶部通栏标题区，中部主配图，底部三列要点卡片与均衡留白\"}"}}]}`))
	}))
	defer mockAI.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	_, _ = settings.Update(func(s *settings.Settings) error {
		s.Providers = []settings.Provider{{
			ID:      "p_vision",
			Name:    "测试视觉中转",
			BaseURL: mockAI.URL + "/v1",
			Purpose: "text",
			Enabled: true,
			Models:  []settings.Model{{ID: "gpt-4o", Label: "GPT-4o", Kind: "text", CanVision: true}},
		}}
		return nil
	})
	_ = secrets.Set(secrets.ProviderKey("p_vision"), "sk-test")
	h := srv.Handler()

	rrAnalyze := doReq(t, h, srv.Token, http.MethodPost, "/api/mine/analyze", map[string]any{
		"images":   []string{"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="},
		"kind":     "layout",
		"modelRef": "p_vision:gpt-4o",
	})
	if rrAnalyze.Code != http.StatusOK || !strings.Contains(rrAnalyze.Body.String(), `"source":"provider"`) {
		t.Fatalf("local provider analysis failed: %d %s", rrAnalyze.Code, rrAnalyze.Body.String())
	}
	if providerCalls.Load() != 1 {
		t.Fatalf("local analysis made %d provider calls", providerCalls.Load())
	}

	rrName := doReq(t, h, srv.Token, http.MethodPost, "/api/mine/suggest-name", map[string]any{
		"kind":        "style",
		"description": "温润棉纸底色、淡彩水彩晕染与柔和细钢笔线条",
		"modelRef":    "p_vision:gpt-4o",
	})
	if rrName.Code != http.StatusOK {
		t.Fatalf("provider suggest-name failed: %d %s", rrName.Code, rrName.Body.String())
	}
	var nameRes struct {
		Name   string `json:"name"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(rrName.Body.Bytes(), &nameRes); err != nil {
		t.Fatal(err)
	}
	if nameRes.Name != "三段卡片排版" || nameRes.Source != "provider" || providerCalls.Load() != 2 {
		t.Fatalf("unexpected provider suggest-name response: %+v calls=%d", nameRes, providerCalls.Load())
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("local provider request made %d website calls", got)
	}
}

func TestCustomStyleSiteGenerateDisabledWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	rrPut := doReq(t, h, srv.Token, http.MethodPost, "/api/mine/styles", map[string]any{
		"name":        "宋韵摄影风格",
		"description": "孙郡古风摄影作品，工笔画、宋画美学、东方古典、诗意，大量留白",
	})
	if rrPut.Code != http.StatusOK {
		t.Fatalf("put custom style failed: %d %s", rrPut.Code, rrPut.Body.String())
	}
	var putOut struct {
		Style resources.Style `json:"style"`
	}
	if err := json.Unmarshal(rrPut.Body.Bytes(), &putOut); err != nil || putOut.Style.Number == "" {
		t.Fatalf("unexpected put style response: %s (%v)", rrPut.Body.String(), err)
	}

	rrGen := doReq(t, h, srv.Token, http.MethodPost, "/api/generate", map[string]any{
		"mode":            "single",
		"title":           "踏青的女孩",
		"originalRequest": "踏青的女孩",
		"modelRef":        "site:gpt-image-2",
		"confirmed":       true,
		"items": []map[string]any{{
			"theme": "春日草地上撑伞漫步的女孩，远山淡雾",
			"style": putOut.Style.Number,
		}},
	})
	if rrGen.Code != http.StatusBadRequest || !strings.Contains(rrGen.Body.String(), "停用网站生图模型") {
		t.Fatalf("site generation was not disabled: %d %s", rrGen.Code, rrGen.Body.String())
	}

	rrList := doReq(t, h, srv.Token, "GET", "/api/mine/styles", nil)
	if rrList.Code != http.StatusOK || !strings.Contains(rrList.Body.String(), putOut.Style.Number) {
		t.Fatalf("local custom style was not preserved: %d %s", rrList.Code, rrList.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled custom-style generation made %d website calls", got)
	}
}
