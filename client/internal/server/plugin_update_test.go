package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPluginUpdateAndRemoteMarketDisabled(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()

	for _, tc := range []struct {
		method string
		target string
		body   any
	}{
		{http.MethodGet, "/api/plugins/updates", nil},
		{http.MethodPost, "/api/plugins/check", map[string]any{}},
		{http.MethodPost, "/api/plugins/update", map[string]any{}},
		{http.MethodPost, "/api/plugins/demo-updater/update", map[string]any{}},
		{http.MethodGet, "/api/plugins/market", nil},
		{http.MethodPost, "/api/plugins/market/sources", map[string]any{"url": mockSite.URL + "/index.json"}},
		{http.MethodDelete, "/api/plugins/market/sources/mock-market", nil},
		{http.MethodPost, "/api/plugins/market/install", map[string]any{"sourceId": "mock-market", "name": "demo-updater"}},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			requireWebsiteFeatureDisabled(t, doReq(t, h, srv.Token, tc.method, tc.target, tc.body))
		})
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("disabled plugin updates made %d website requests", got)
	}

	if rr := doReq(t, h, srv.Token, http.MethodGet, "/api/plugins", nil); rr.Code != http.StatusOK {
		t.Fatalf("local plugin catalog unavailable: %d %s", rr.Code, rr.Body.String())
	}
}
