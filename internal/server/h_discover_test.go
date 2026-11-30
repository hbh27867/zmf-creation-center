package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func requireWebsiteFeatureDisabled(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 website_feature_disabled, got %d %s", rr.Code, rr.Body.String())
	}
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil || payload.Code != "website_feature_disabled" {
		t.Fatalf("expected website_feature_disabled, got %s (decode error: %v)", rr.Body.String(), err)
	}
}

func TestSiteDiscoverDisabledBeforeSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_discover"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	for _, target := range []string{"/api/site/discover", "/api/site/discover?refresh=1"} {
		rr := doReq(t, h, srv.Token, http.MethodGet, target, nil)
		requireWebsiteFeatureDisabled(t, rr)
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("disabled discovery made %d website requests", got)
	}
}

func TestDiscoveryCacheIsNotServedWhenFeatureDisabled(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_discover_cache"); err != nil {
		t.Fatal(err)
	}
	cached := discoveryFeed{
		SiteBase: mockSite.URL,
		CachedAt: time.Now(),
		Items:    []discoveryCard{{ID: "legacy_cached_work", Kind: "work"}},
	}
	if err := srv.DB.SetKV(discoveryCacheKey, cached); err != nil {
		t.Fatal(err)
	}

	rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, "/api/site/discover", nil)
	requireWebsiteFeatureDisabled(t, rr)
	var after discoveryFeed
	if err := srv.DB.GetKV(discoveryCacheKey, &after); err != nil {
		t.Fatal(err)
	}
	if len(after.Items) != 1 || after.Items[0].ID != cached.Items[0].ID || !after.CachedAt.Equal(cached.CachedAt) {
		t.Fatalf("disabled discovery changed the legacy cache: %+v", after)
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("disabled discovery made %d website requests", got)
	}
}
