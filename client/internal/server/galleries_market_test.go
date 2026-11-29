package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestGalleryMarketAndRemotePacksDisabled(t *testing.T) {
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
		{http.MethodGet, "/api/galleries/market", nil},
		{http.MethodPost, "/api/galleries/market/sources", map[string]any{"url": mockSite.URL + "/index.json"}},
		{http.MethodDelete, "/api/galleries/market/sources/custom", nil},
		{http.MethodPost, "/api/galleries/market/install", map[string]any{"id": "demo-hairs"}},
		{http.MethodPost, "/api/galleries/market/install", map[string]any{"url": mockSite.URL + "/packs/hairs.json", "id": "direct-hairs"}},
		{http.MethodPost, "/api/galleries/market/demo-hairs/uninstall", map[string]any{"purgeCache": true}},
		{http.MethodGet, "/api/galleries/packs", nil},
		{http.MethodPost, "/api/galleries/packs/install", map[string]any{"ids": []string{"ruic-poses"}, "mirror": "gitee"}},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			requireWebsiteFeatureDisabled(t, doReq(t, h, srv.Token, tc.method, tc.target, tc.body))
		})
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("disabled gallery market made %d website requests", got)
	}

	// Local declarative galleries remain available without the remote market.
	if rr := doReq(t, h, srv.Token, http.MethodGet, "/api/galleries", nil); rr.Code != http.StatusOK {
		t.Fatalf("local galleries unavailable: %d %s", rr.Code, rr.Body.String())
	}
}
