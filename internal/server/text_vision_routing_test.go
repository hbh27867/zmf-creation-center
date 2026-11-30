package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTextAndVisionModelsDiscoveryAndCustomRelayRouting(t *testing.T) {
	var relayChatCalls, relayVisionCalls atomic.Int32
	var lastRelayModel string
	var lastRelayHadImage atomic.Bool

	mockRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-relay-vision" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid key"}}`))
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-chat","owned_by":"ds"},{"id":"gpt-4o","owned_by":"oai"},{"id":"flux-pro","owned_by":"bfl"}]}`))
		case "/v1/chat/completions":
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			lastRelayModel = req.Model
			hasImage := false
			for _, m := range req.Messages {
				if parts, ok := m.Content.([]any); ok {
					for _, p := range parts {
						if pm, ok := p.(map[string]any); ok && pm["type"] == "image_url" {
							hasImage = true
						}
					}
				}
			}
			if hasImage {
				relayVisionCalls.Add(1)
				lastRelayHadImage.Store(true)
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"name\":\"暖纸墨线\",\"traitsZh\":\"松散黑线、暖纸感\",\"traitsEn\":\"loose black ink on warm paper\"}"}}]}`))
				return
			}
			relayChatCalls.Add(1)
			lastUser := ""
			if len(req.Messages) > 0 {
				lastUser, _ = req.Messages[len(req.Messages)-1].Content.(string)
			}
			switch {
			case lastUser == "ping":
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
			case strings.Contains(lastUser, "分镜"):
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[{\"title\":\"第一幕\",\"theme\":\"中转站规划咖啡清晨\",\"text\":\"早安\",\"layout\":\"SC-001\"}]"}}]}`))
			case strings.Contains(lastUser, "分析下面文章"):
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"recommendedStyles\":[\"FA-001\"],\"slots\":[{\"role\":\"cover\",\"anchor\":\"\",\"title\":\"封面\",\"theme\":\"中转站封面\"},{\"role\":\"inline\",\"anchor\":\"第一段\",\"title\":\"正文\",\"theme\":\"中转站正文配图\"}]}"}}]}`))
			case strings.Contains(lastUser, "节点画布"):
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"nodes\":[{\"id\":\"n1\",\"type\":\"themes\",\"x\":80,\"y\":120,\"data\":{\"label\":\"主题\",\"items\":[\"雨夜咖啡\"]}}],\"edges\":[]}"}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"中转站扩写：清晨窗台暖阳下的手冲咖啡"}}]}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockRelay.Close()

	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()

	rrProv := doReq(t, h, srv.Token, http.MethodPost, "/api/providers", map[string]any{
		"id":      "relay1",
		"name":    "我的中转站",
		"kind":    "openai",
		"purpose": "text",
		"baseUrl": mockRelay.URL + "/v1",
		"apiKey":  "sk-relay-vision",
		"enabled": true,
		"models": []map[string]any{
			{"id": "deepseek-chat", "label": "deepseek-chat", "canVision": false},
			{"id": "gpt-4o", "label": "gpt-4o", "canVision": true},
		},
	})
	if rrProv.Code != http.StatusOK || strings.Contains(rrProv.Body.String(), "sk-relay-vision") {
		t.Fatalf("provider configuration failed or leaked key: %d %s", rrProv.Code, rrProv.Body.String())
	}

	rrFetch := doReq(t, h, srv.Token, http.MethodPost, "/api/providers/relay1/models", nil)
	if rrFetch.Code != http.StatusOK {
		t.Fatalf("fetch models failed: %d %s", rrFetch.Code, rrFetch.Body.String())
	}
	var fetchOut struct {
		Models []struct {
			ID       string `json:"id"`
			IsImage  bool   `json:"isImage"`
			IsVision bool   `json:"isVision"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rrFetch.Body.Bytes(), &fetchOut); err != nil {
		t.Fatal(err)
	}
	visionFound := false
	for _, m := range fetchOut.Models {
		if m.ID == "gpt-4o" && m.IsVision && !m.IsImage {
			visionFound = true
		}
	}
	if !visionFound {
		t.Fatalf("expected gpt-4o to be detected as vision=true, image=false: %+v", fetchOut.Models)
	}

	if rrTest := doReq(t, h, srv.Token, http.MethodPost, "/api/providers/relay1/test", map[string]any{"model": "deepseek-chat"}); rrTest.Code != http.StatusOK || !strings.Contains(rrTest.Body.String(), `"ok":true`) {
		t.Fatalf("text test failed: %d %s", rrTest.Code, rrTest.Body.String())
	}
	if rrVisTest := doReq(t, h, srv.Token, http.MethodPost, "/api/providers/relay1/test", map[string]any{"model": "gpt-4o", "vision": true}); rrVisTest.Code != http.StatusOK || !strings.Contains(rrVisTest.Body.String(), `"ok":true`) {
		t.Fatalf("vision test failed: %d %s", rrVisTest.Code, rrVisTest.Body.String())
	}
	if relayChatCalls.Load() == 0 || relayVisionCalls.Load() == 0 || !lastRelayHadImage.Load() {
		t.Fatal("expected separate local text and vision connectivity tests")
	}

	rrMods := doReq(t, h, srv.Token, http.MethodGet, "/api/models", nil)
	if rrMods.Code != http.StatusOK {
		t.Fatalf("/api/models failed: %d %s", rrMods.Code, rrMods.Body.String())
	}
	var modsOut struct {
		Site          []map[string]any `json:"site"`
		SiteAI        []map[string]any `json:"siteAI"`
		TextProviders []map[string]any `json:"textProviders"`
		LoggedIn      bool             `json:"loggedIn"`
	}
	if err := json.Unmarshal(rrMods.Body.Bytes(), &modsOut); err != nil {
		t.Fatal(err)
	}
	if modsOut.Site == nil || modsOut.SiteAI == nil || len(modsOut.Site) != 0 || len(modsOut.SiteAI) != 0 || modsOut.LoggedIn || len(modsOut.TextProviders) != 1 {
		t.Fatalf("unexpected local-only /api/models output: %s", rrMods.Body.String())
	}

	rrExpandSite := doReq(t, h, srv.Token, http.MethodPost, "/api/prompt/expand", map[string]any{
		"theme":    "咖啡屋",
		"modelRef": "site:deepseek-v3",
	})
	if rrExpandSite.Code != http.StatusBadRequest || !strings.Contains(rrExpandSite.Body.String(), "停用网站 AI") {
		t.Fatalf("expected explicit site AI rejection, got %d %s", rrExpandSite.Code, rrExpandSite.Body.String())
	}

	rrPatch := doReq(t, h, srv.Token, http.MethodPatch, "/api/settings", map[string]any{
		"defaultTextModel":   "relay1:deepseek-chat",
		"defaultVisionModel": "relay1:gpt-4o",
	})
	if rrPatch.Code != http.StatusOK {
		t.Fatalf("patch settings failed: %d %s", rrPatch.Code, rrPatch.Body.String())
	}

	rrExpandRelay := doReq(t, h, srv.Token, http.MethodPost, "/api/prompt/expand", map[string]any{"theme": "手冲咖啡"})
	if rrExpandRelay.Code != http.StatusOK || !strings.Contains(rrExpandRelay.Body.String(), `"source":"provider"`) || lastRelayModel != "deepseek-chat" {
		t.Fatalf("expected local relay expand, got %d %s (model=%q)", rrExpandRelay.Code, rrExpandRelay.Body.String(), lastRelayModel)
	}

	rrSeriesRelay := doReq(t, h, srv.Token, http.MethodPost, "/api/series/plan", map[string]any{"topic": "咖啡日记", "count": 1, "layoutMode": "ai"})
	if rrSeriesRelay.Code != http.StatusOK || !strings.Contains(rrSeriesRelay.Body.String(), `"source":"provider"`) || !strings.Contains(rrSeriesRelay.Body.String(), "中转站规划咖啡清晨") {
		t.Fatalf("expected local relay series plan, got %d %s", rrSeriesRelay.Code, rrSeriesRelay.Body.String())
	}

	rrArticleRelay := doReq(t, h, srv.Token, http.MethodPost, "/api/article/plan", map[string]any{"title": "咖啡", "content": "第一段内容。"})
	if rrArticleRelay.Code != http.StatusOK || !strings.Contains(rrArticleRelay.Body.String(), `"source":"provider"`) || !strings.Contains(rrArticleRelay.Body.String(), "中转站正文配图") {
		t.Fatalf("expected local relay article plan, got %d %s", rrArticleRelay.Code, rrArticleRelay.Body.String())
	}

	rrCanvasRelay := doReq(t, h, srv.Token, http.MethodPost, "/api/canvas/assistant", map[string]any{"prompt": "搭建咖啡工作流"})
	if rrCanvasRelay.Code != http.StatusOK || !strings.Contains(rrCanvasRelay.Body.String(), `"source":"provider"`) || !strings.Contains(rrCanvasRelay.Body.String(), "雨夜咖啡") {
		t.Fatalf("expected local relay canvas assistant, got %d %s", rrCanvasRelay.Code, rrCanvasRelay.Body.String())
	}

	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("local model discovery and routing made %d website requests", got)
	}
}

func TestAnalyzeWithoutLocalVisionReturnsGuidanceAndNeverUsesSite(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/mine/analyze", map[string]any{
		"images":  []string{"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="},
		"purpose": "find",
	})
	if rr.Code != http.StatusServiceUnavailable || !strings.Contains(rr.Body.String(), "analyze_unavailable") {
		t.Fatalf("expected local vision guidance, got %d %s", rr.Code, rr.Body.String())
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("local analysis made %d website requests", got)
	}
}
