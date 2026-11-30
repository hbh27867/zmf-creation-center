package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/prompt"
	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
)

func TestPlanningWithoutProvidersUsesLocalFallbackWithoutSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		_, _ = w.Write([]byte(`{"source":"site","items":[{"subject":"网站分镜"}]}`))
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_planning"); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Update(func(st *settings.Settings) error {
		st.Providers = nil
		st.Harnesses = nil
		st.DefaultTextModel = ""
		st.DefaultVisionModel = ""
		st.SceneModels = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	batch := doReq(t, h, srv.Token, http.MethodPost, "/api/series/plan", map[string]any{
		"topic": "咖啡", "count": 3, "layoutMode": "fixed", "fixedLayout": "SC-001",
		"layoutRequirement": "步骤图", "styleId": "FA-001",
	})
	if batch.Code != http.StatusOK {
		t.Fatalf("batch planning: %d %s", batch.Code, batch.Body.String())
	}
	var batchResponse struct {
		Source string
		Cards  []map[string]string
	}
	if err := json.Unmarshal(batch.Body.Bytes(), &batchResponse); err != nil {
		t.Fatal(err)
	}
	if batchResponse.Source != "local" || len(batchResponse.Cards) != 3 {
		t.Fatalf("expected disclosed three-card local fallback: %s", batch.Body.String())
	}
	for _, card := range batchResponse.Cards {
		if !strings.Contains(card["theme"], "咖啡") || card["layout"] != "SC-001" || card["title"] == "" {
			t.Fatalf("local batch fallback lost its card contract: %+v", card)
		}
	}

	content := "# 手冲\n\n控制水温与萃取时间。"
	article := doReq(t, h, srv.Token, http.MethodPost, "/api/article/plan", map[string]any{
		"title": "手冲", "content": content, "styleId": "FA-002",
		"coverRatio": "5:2", "inlineRatio": "3:4", "includeCover": true,
	})
	if article.Code != http.StatusOK {
		t.Fatalf("article planning: %d %s", article.Code, article.Body.String())
	}
	var articleResponse struct {
		Source         string `json:"source"`
		FallbackReason string `json:"fallbackReason"`
		Slots          []struct {
			ID     string `json:"id"`
			Role   string `json:"role"`
			Theme  string `json:"theme"`
			Anchor string `json:"anchor"`
			Ratio  string `json:"ratio"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(article.Body.Bytes(), &articleResponse); err != nil {
		t.Fatal(err)
	}
	if articleResponse.Source != "local" || articleResponse.FallbackReason == "" || len(articleResponse.Slots) < 2 {
		t.Fatalf("expected disclosed valid local article fallback: %s", article.Body.String())
	}
	if articleResponse.Slots[0].Role != "cover" || articleResponse.Slots[0].Ratio != "5:2" || articleResponse.Slots[0].Anchor != "" {
		t.Fatalf("local article fallback lost cover contract: %+v", articleResponse.Slots[0])
	}
	for _, slot := range articleResponse.Slots {
		if slot.ID == "" || slot.Theme == "" || (slot.Role != "cover" && slot.Role != "inline") {
			t.Fatalf("invalid local article slot: %+v", slot)
		}
		if slot.Role == "inline" && (slot.Ratio != "3:4" || !strings.Contains(content, slot.Anchor)) {
			t.Fatalf("local article fallback lost ratio or exact anchor: %+v", slot)
		}
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("local planning made %d website requests", got)
	}
}

func TestPlanningUsesConfiguredProviderWithoutSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	var providerCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()
	mockProvider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		providerCalls.Add(1)
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		last := ""
		if len(body.Messages) > 0 {
			last = body.Messages[len(body.Messages)-1].Content
		}
		content := `[{"theme":"晨光咖啡馆","layout":"SC-001"}]`
		if !strings.Contains(last, "分镜") {
			content = `{"recommendedStyles":["FA-001"],"slots":[{"role":"cover","anchor":"","theme":"暖光封面"},{"role":"inline","anchor":"控制水温","theme":"萃取流程"}]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
		})
	}))
	defer mockProvider.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_provider_planning"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	rrProvider := doReq(t, h, srv.Token, http.MethodPost, "/api/providers", map[string]any{
		"id": "local-text", "name": "本地文本接口", "kind": "openai", "purpose": "text",
		"baseUrl": mockProvider.URL + "/v1", "apiKey": "test-key", "enabled": true,
		"models": []map[string]any{{"id": "planner", "label": "planner", "kind": "text"}},
	})
	if rrProvider.Code != http.StatusOK {
		t.Fatalf("save provider failed: %d %s", rrProvider.Code, rrProvider.Body.String())
	}

	batch := doReq(t, h, srv.Token, http.MethodPost, "/api/series/plan", map[string]any{
		"topic": "咖啡", "count": 1, "modelRef": "local-text:planner",
	})
	var batchOut struct {
		Source string
		Cards  []map[string]string
	}
	if batch.Code != http.StatusOK || json.Unmarshal(batch.Body.Bytes(), &batchOut) != nil || batchOut.Source != "provider" || len(batchOut.Cards) != 1 {
		t.Fatalf("provider batch planning failed: %d %s", batch.Code, batch.Body.String())
	}

	content := "# 手冲\n\n控制水温与萃取时间。"
	article := doReq(t, h, srv.Token, http.MethodPost, "/api/article/plan", map[string]any{
		"title": "手冲", "content": content, "includeCover": true, "modelRef": "local-text:planner",
	})
	var articleOut struct {
		Source string           `json:"source"`
		Slots  []map[string]any `json:"slots"`
	}
	if article.Code != http.StatusOK || json.Unmarshal(article.Body.Bytes(), &articleOut) != nil || articleOut.Source != "provider" || len(articleOut.Slots) != 2 {
		t.Fatalf("provider article planning failed: %d %s", article.Code, article.Body.String())
	}
	if articleOut.Slots[1]["anchor"] != "控制水温" {
		t.Fatalf("provider article plan lost its exact anchor: %+v", articleOut.Slots)
	}
	if got := providerCalls.Load(); got != 2 {
		t.Fatalf("expected two provider calls, got %d", got)
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("provider planning made %d website requests", got)
	}
}

func TestArticleLocalPlanRespectsSettings(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_local_article_plan"); err != nil {
		t.Fatal(err)
	}
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/article/plan", map[string]any{
		"title": "短文", "content": "第一段。\n\n第二段。", "includeCover": false, "inlineRatio": "1:1",
	})
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Body.String())
	}
	var response struct {
		Source string
		Slots  []map[string]any
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &response)
	if response.Source != "local" || len(response.Slots) == 0 {
		t.Fatalf("expected disclosed local fallback: %s", rr.Body.String())
	}
	for _, slot := range response.Slots {
		if slot["role"] == "cover" || slot["ratio"] != "1:1" {
			t.Fatalf("local plan ignored article settings: %#v", slot)
		}
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("local article planning made %d website requests", got)
	}
}

func TestSeriesCardResponseShapes(t *testing.T) {
	for _, raw := range []string{
		`[{"theme":"主题","text":"文案","layout":"SC-001"}]`,
		`{"cards":[{"theme":"主题","text":"文案","layout":"SC-001"}]}`,
		`{"items":[{"subject":"主题","text":"文案","layout":"SC-001"}]}`,
	} {
		cards := seriesCards(json.RawMessage(raw))
		if len(cards) != 1 || cards[0]["theme"] != "主题" || cards[0]["text"] != "文案" {
			t.Fatalf("unsupported plan shape %s: %#v", raw, cards)
		}
	}
	if len(seriesCards(json.RawMessage(`{"items":[{"subject":""}]}`))) != 0 {
		t.Fatal("empty themes must not become generation cards")
	}
}

func TestArticlePlanFiltersCoverAndPreservesExactAnchor(t *testing.T) {
	slots, _ := articleSlots(json.RawMessage(`{"cover":{"subject":"封面"},"illustrations":[{"subject":"配图","anchorText":"中文锚点"}]}`), "中文锚点", "5:2", "4:3", false)
	if len(slots) != 1 || slots[0]["role"] != "inline" || !strings.Contains(slots[0]["anchor"].(string), "中文锚点") {
		t.Fatalf("unexpected slots: %#v", slots)
	}
}

func TestPosterUsesGraphicTextPrompt(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	result, err := prompt.Build(srv.Pack(), srv.Rules(), prompt.Input{
		Style: "FA-001", Theme: "咖啡馆海报", Mode: "poster", Ratio: "9:16",
		Extra: "海报设计，突出主标题与视觉层级。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.GraphicText || !strings.Contains(result.Zh, "文字参与构图") || !strings.Contains(result.Zh, "突出主标题") {
		t.Fatalf("poster lost graphic-text composition: %#v", result)
	}
}

func TestPlanningTemplateProvenance(t *testing.T) {
	if planningSource(json.RawMessage(`{"source":"template"}`)) != "local" {
		t.Fatal("a template must not be presented as an AI plan")
	}
}

func TestPlanningRejectsSiteAIWithoutSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		_, _ = w.Write([]byte(`{"ok":true,"content":"网站回复"}`))
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_site_ai"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	for _, tc := range []struct {
		name   string
		target string
		body   any
	}{
		{"series", "/api/series/plan", map[string]any{"topic": "咖啡", "modelRef": "site:auto"}},
		{"article", "/api/article/plan", map[string]any{"title": "短文", "content": "正文", "modelRef": "site:auto"}},
		{"host chat", "/api/host/models/chat", map[string]any{
			"capability": "text", "modelRef": "site:auto",
			"messages": []map[string]any{{"role": "user", "content": "你好"}},
		}},
		{"desktop chat", "/api/chat/turn", map[string]any{
			"textModelRef": "site:auto",
			"messages":     []map[string]any{{"role": "user", "content": "你好"}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := doReq(t, h, srv.Token, http.MethodPost, tc.target, tc.body)
			if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "停用网站 AI") {
				t.Fatalf("expected 400 for disabled site AI, got %d %s", rr.Code, rr.Body.String())
			}
		})
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("disabled site AI made %d website requests", got)
	}
}

func TestArticleGenerateRejectsSiteImageWithoutSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		_, _ = w.Write([]byte(`{"ok":true,"taskId":"task_site"}`))
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_site_image"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	for _, mode := range []string{"single", "article"} {
		rr := doReq(t, h, srv.Token, http.MethodPost, "/api/generate", map[string]any{
			"mode": mode, "title": "网站生图", "modelRef": "site:gpt-image-2.5", "confirmed": true,
			"items": []map[string]any{{"theme": "雨夜书店", "style": "FA-001", "ratio": "3:4", "mode": "pure-image"}},
		})
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "停用网站生图") {
			t.Fatalf("%s: expected 400 for disabled site image, got %d %s", mode, rr.Code, rr.Body.String())
		}
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("disabled site image generation made %d website requests", got)
	}
}
