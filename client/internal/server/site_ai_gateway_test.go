package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHostChatAndDesktopChatRejectSiteAI(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()

	for _, tc := range []struct {
		target string
		body   any
	}{
		{"/api/host/models/chat", map[string]any{"capability": "text", "modelRef": "site:auto", "messages": []map[string]any{{"role": "user", "content": "你好"}}}},
		{"/api/host/models/chat", map[string]any{"capability": "vision", "modelRef": "site:vision", "messages": []map[string]any{{"role": "user", "content": "看看这张图"}}}},
		{"/api/chat/turn", map[string]any{"textModelRef": "site:auto", "messages": []map[string]string{{"role": "user", "content": "帮我构思一张雨夜咖啡馆插画"}}}},
		{"/api/prompt/expand", map[string]any{"theme": "咖啡屋", "modelRef": "site:text"}},
		{"/api/series/plan", map[string]any{"topic": "咖啡日记", "count": 1, "layoutMode": "ai", "modelRef": "site:text"}},
		{"/api/article/plan", map[string]any{"title": "咖啡", "content": "第一段内容。", "modelRef": "site:text"}},
		{"/api/canvas/assistant", map[string]any{"prompt": "搭建咖啡工作流", "modelRef": "site:text"}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			rr := doReq(t, h, srv.Token, http.MethodPost, tc.target, tc.body)
			if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "停用网站 AI") {
				t.Fatalf("expected 400 site AI rejection, got %d %s", rr.Code, rr.Body.String())
			}
		})
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("rejected site AI made %d website requests", got)
	}
}

func TestHostChatEmptyConfigurationReturnsNoProviderError(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/host/models/chat", map[string]any{
		"capability": "text",
		"messages":   []map[string]any{{"role": "user", "content": "你好"}},
	})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "第三方接口") || !strings.Contains(rr.Body.String(), "本地 AI Harness") {
		t.Fatalf("expected no-provider guidance for empty configuration, got %d %s", rr.Code, rr.Body.String())
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("empty host chat configuration made %d website requests", got)
	}
}

func TestHostChatAndDesktopChatUseLocalProvider(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	var providerCalls atomic.Int32
	mockProvider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-local-chat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		providerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"本地接口回复"}}]}`))
	}))
	defer mockProvider.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	if rr := doReq(t, h, srv.Token, http.MethodPost, "/api/providers", map[string]any{
		"id":      "local-chat",
		"name":    "本地聊天接口",
		"kind":    "openai",
		"purpose": "text",
		"baseUrl": mockProvider.URL + "/v1",
		"apiKey":  "sk-local-chat",
		"enabled": true,
		"models":  []map[string]any{{"id": "chat-model", "label": "Chat Model", "canVision": true}},
	}); rr.Code != http.StatusOK {
		t.Fatalf("configure local provider failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(t, h, srv.Token, http.MethodPatch, "/api/settings", map[string]any{
		"defaultTextModel":   "local-chat:chat-model",
		"defaultVisionModel": "local-chat:chat-model",
	}); rr.Code != http.StatusOK {
		t.Fatalf("select local provider failed: %d %s", rr.Code, rr.Body.String())
	}

	for _, tc := range []struct {
		target string
		body   any
	}{
		{"/api/host/models/chat", map[string]any{"capability": "text", "messages": []map[string]any{{"role": "user", "content": "你好"}}}},
		{"/api/chat/turn", map[string]any{"messages": []map[string]string{{"role": "user", "content": "你好"}}}},
	} {
		rr := doReq(t, h, srv.Token, http.MethodPost, tc.target, tc.body)
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"source":"provider"`) || !strings.Contains(rr.Body.String(), "本地接口回复") {
			t.Fatalf("local provider route failed for %s: %d %s", tc.target, rr.Code, rr.Body.String())
		}
	}
	if providerCalls.Load() != 2 {
		t.Fatalf("expected 2 local provider calls, got %d", providerCalls.Load())
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("local provider routing made %d website requests", got)
	}
}

func TestHostChatAndDesktopChatUseLocalHarness(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HANDRAW_SRV_HARNESS_ROLE", "chatter")

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	if rr := doReq(t, h, srv.Token, http.MethodPut, "/api/harnesses/mock-chatter", map[string]any{
		"name":       "模拟聊天 Harness",
		"driver":     "custom",
		"enabled":    true,
		"command":    exe,
		"extraArgs":  []string{"-test.run=TestHelperServerHarness"},
		"timeoutSec": 30,
	}); rr.Code != http.StatusOK {
		t.Fatalf("configure local harness failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(t, h, srv.Token, http.MethodPatch, "/api/settings", map[string]any{
		"sceneModels": map[string]string{"chat": "harness:mock-chatter"},
	}); rr.Code != http.StatusOK {
		t.Fatalf("select local harness failed: %d %s", rr.Code, rr.Body.String())
	}

	for _, tc := range []struct {
		target string
		body   any
	}{
		{"/api/host/models/chat", map[string]any{"scene": "chat", "capability": "text", "messages": []map[string]any{{"role": "user", "content": "你好"}}}},
		{"/api/chat/turn", map[string]any{"messages": []map[string]string{{"role": "user", "content": "你好"}}}},
	} {
		rr := doReq(t, h, srv.Token, http.MethodPost, tc.target, tc.body)
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"source":"harness"`) || !strings.Contains(rr.Body.String(), "CHATTER-REPLY") {
			t.Fatalf("local harness route failed for %s: %d %s", tc.target, rr.Code, rr.Body.String())
		}
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("local harness routing made %d website requests", got)
	}
}
