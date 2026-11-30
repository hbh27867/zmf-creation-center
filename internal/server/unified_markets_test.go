package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestUnifiedMarketsDisabledAndPreferredMirrorStillLocal(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()

	// Mirror preference is local settings state even though remote markets are gone.
	if rr := doReq(t, h, srv.Token, http.MethodPatch, "/api/settings", map[string]any{"preferredMarketMirror": "github"}); rr.Code != http.StatusOK {
		t.Fatalf("save preferredMarketMirror failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(t, h, srv.Token, http.MethodGet, "/api/settings", nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"preferredMarketMirror":"github"`) {
		t.Fatalf("preferredMarketMirror was not persisted: %d %s", rr.Code, rr.Body.String())
	}

	for _, tc := range []struct {
		method string
		target string
		body   any
	}{
		{http.MethodGet, "/api/skills/market", nil},
		{http.MethodPost, "/api/skills/market/sources", map[string]any{"url": mockSite.URL + "/skills/index.json"}},
		{http.MethodDelete, "/api/skills/market/sources/handraw-skills-official", nil},
		{http.MethodPost, "/api/skills/market/install", map[string]any{"id": "test-polish-skill", "mirror": "gitee"}},
		{http.MethodGet, "/api/article/obsidian/market", nil},
		{http.MethodPost, "/api/article/obsidian/market/sources", map[string]any{"url": mockSite.URL + "/obs/index.json"}},
		{http.MethodDelete, "/api/article/obsidian/market/sources/handraw-obsidian-official", nil},
		{http.MethodPost, "/api/article/obsidian/install", map[string]any{"sourceType": "market", "id": "demo-writer-plugin", "mirror": "gitee"}},
		{http.MethodPost, "/api/article/obsidian/install", map[string]any{"sourceType": "github", "repo": "tester/demo-writer-plugin"}},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			requireWebsiteFeatureDisabled(t, doReq(t, h, srv.Token, tc.method, tc.target, tc.body))
		})
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("disabled unified markets made %d website requests", got)
	}

	for _, target := range []string{"/api/skills", "/api/article/obsidian/plugins"} {
		if rr := doReq(t, h, srv.Token, http.MethodGet, target, nil); rr.Code != http.StatusOK {
			t.Fatalf("local endpoint %s unavailable: %d %s", target, rr.Code, rr.Body.String())
		}
	}
}
