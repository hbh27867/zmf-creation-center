package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSiteSpecQuoteDisabledAndChatPromptCaching(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	var capturedSystems []string
	var capturedCacheKey string
	mockRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var req struct {
			PromptCacheKey string `json:"prompt_cache_key"`
			Messages       []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		capturedCacheKey = req.PromptCacheKey
		for _, m := range req.Messages {
			if m.Role == "system" {
				capturedSystems = append(capturedSystems, m.Content)
				break
			}
		}
		_, _ = w.Write([]byte(`{
			"choices":[{"finish_reason":"stop","message":{"content":"缓存测试回复"}}],
			"usage":{
				"prompt_tokens": 1800,
				"completion_tokens": 40,
				"total_tokens": 1840,
				"prompt_tokens_details": {"cached_tokens": 1500}
			}
		}`))
	}))
	defer mockRelay.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()

	requireWebsiteFeatureDisabled(t, doReq(t, h, srv.Token, http.MethodPost, "/api/quote", map[string]any{
		"modelRef":   "site:gpt-image-2.5",
		"resolution": "2k",
		"count":      1,
	}))

	if rr := doReq(t, h, srv.Token, http.MethodPost, "/api/providers", map[string]any{
		"id":      "cacherelay",
		"name":    "缓存中转",
		"kind":    "openai",
		"purpose": "text",
		"baseUrl": mockRelay.URL + "/v1",
		"apiKey":  "sk-cache",
		"enabled": true,
		"models":  []map[string]any{{"id": "gpt-4o", "name": "GPT-4o"}},
	}); rr.Code != http.StatusOK {
		t.Fatalf("configure cache relay failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(t, h, srv.Token, http.MethodPost, "/api/providers", map[string]any{
		"id":      "local-image",
		"name":    "本地图片接口",
		"kind":    "openai",
		"purpose": "image",
		"baseUrl": mockRelay.URL + "/v1",
		"apiKey":  "sk-cache",
		"enabled": true,
		"models":  []map[string]any{{"id": "gpt-image-1", "name": "GPT Image 1"}},
	}); rr.Code != http.StatusOK {
		t.Fatalf("configure local image provider failed: %d %s", rr.Code, rr.Body.String())
	}

	rrT1 := doReq(t, h, srv.Token, http.MethodPost, "/api/chat/turn", map[string]any{
		"sessionId":     "sess_cache_1",
		"messages":      []map[string]string{{"role": "user", "content": "第一轮聊聊咖啡"}},
		"textModelRef":  "cacherelay:gpt-4o",
		"imageModelRef": "local-image:gpt-image-1",
		"ratio":         "3:4",
		"skillIds":      []string{},
	})
	if rrT1.Code != http.StatusOK {
		t.Fatalf("turn 1 failed: %d %s", rrT1.Code, rrT1.Body.String())
	}
	var res1 chatTurnResponse
	if err := json.Unmarshal(rrT1.Body.Bytes(), &res1); err != nil {
		t.Fatal(err)
	}
	if res1.Usage == nil || res1.Usage.CacheReadTokens != 1500 {
		t.Fatalf("expected cache_read_tokens=1500 in usage, got %+v", res1.Usage)
	}
	if capturedCacheKey != "handraw-chat:sess_cache_1" {
		t.Fatalf("expected prompt_cache_key handraw-chat:sess_cache_1, got %q", capturedCacheKey)
	}

	rrT2 := doReq(t, h, srv.Token, http.MethodPost, "/api/chat/turn", map[string]any{
		"sessionId":     "sess_cache_1",
		"messages":      []map[string]string{{"role": "user", "content": "第一轮聊聊咖啡"}, {"role": "assistant", "content": "缓存测试回复"}, {"role": "user", "content": "换个横屏比例"}},
		"textModelRef":  "cacherelay:gpt-4o",
		"imageModelRef": "local-image:gpt-image-2",
		"ratio":         "16:9",
		"skillIds":      []string{},
	})
	if rrT2.Code != http.StatusOK {
		t.Fatalf("turn 2 failed: %d %s", rrT2.Code, rrT2.Body.String())
	}
	if len(capturedSystems) != 2 {
		t.Fatalf("expected 2 captured system prompts, got %d", len(capturedSystems))
	}
	if capturedSystems[0] != capturedSystems[1] {
		t.Fatal("system prompt must remain byte-identical across ratio/imageModel changes for prompt caching")
	}
	if !strings.Contains(capturedSystems[0], "FA-001:") {
		t.Fatal("expected compact static catalog inside cached system prompt prefix")
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("disabled quote and local prompt cache made %d website requests", got)
	}
}
