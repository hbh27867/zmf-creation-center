package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func TestDeviceLoginRoutesDisabledBeforeSiteCalls(t *testing.T) {
	var siteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siteCalls.Add(1)
		http.Error(w, "site must not be called", http.StatusBadGateway)
	}))
	defer mockSite.Close()

	srv, cancel := setupTestServer(t, mockSite.URL)
	defer cancel()
	if err := secrets.Set(secrets.SiteToken, "hwt_disabled_login"); err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	for _, tc := range []struct {
		method string
		target string
	}{
		{http.MethodGet, "/api/account"},
		{http.MethodPost, "/api/account/login"},
		{http.MethodGet, "/api/account/login?check=1"},
		{http.MethodPost, "/api/account/login/cancel"},
		{http.MethodPost, "/api/account/logout"},
		{http.MethodGet, "/api/account/balance"},
		{http.MethodGet, "/api/account/level"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			rr := doReq(t, h, srv.Token, tc.method, tc.target, nil)
			requireWebsiteFeatureDisabled(t, rr)
		})
	}
	if got := siteCalls.Load(); got != 0 {
		t.Fatalf("disabled account flows made %d website requests", got)
	}
}
