package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func TestPluginMarketDisabledBeforeSourceCalls(t *testing.T) {
	var marketCalls atomic.Int32
	mockMarket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		marketCalls.Add(1)
		http.Error(w, "market must not be called", http.StatusBadGateway)
	}))
	defer mockMarket.Close()

	srv, cancel := setupTestServer(t, mockMarket.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_market"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// The local installed-plugin registry remains available without a market.
	if rr := doReq(t, h, srv.Token, http.MethodGet, "/api/plugins", nil); rr.Code != http.StatusOK {
		t.Fatalf("local plugin registry unavailable: %d %s", rr.Code, rr.Body.String())
	}

	for _, tc := range []struct {
		method string
		target string
		body   any
	}{
		{http.MethodGet, "/api/plugins/market", nil},
		{http.MethodPost, "/api/plugins/market/sources", map[string]any{"url": mockMarket.URL + "/index.json"}},
		{http.MethodDelete, "/api/plugins/market/sources/handraw-official", nil},
		{http.MethodDelete, "/api/plugins/market/sources/custom", nil},
		{http.MethodPost, "/api/plugins/market/install", map[string]any{"sourceId": "custom", "name": "demo"}},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			rr := doReq(t, h, srv.Token, tc.method, tc.target, tc.body)
			requireWebsiteFeatureDisabled(t, rr)
		})
	}
	if got := marketCalls.Load(); got != 0 {
		t.Fatalf("disabled market made %d source requests", got)
	}
}
