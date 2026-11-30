package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func TestResourceRankingDisabledBeforeSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_ranking"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	for _, target := range []string{
		"/api/resources/ranking?kind=style",
		"/api/resources/ranking?kind=layout",
		"/api/resources/ranking?kind=style&refresh=1",
	} {
		rr := doReq(t, h, srv.Token, http.MethodGet, target, nil)
		requireWebsiteFeatureDisabled(t, rr)
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("disabled ranking made %d website requests", got)
	}
}
