package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAccountBalanceEndpointDisabledWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, "/api/account/balance", nil)
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
		t.Fatalf("balance endpoint was not disabled: %d %s", rr.Code, rr.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled balance endpoint made %d website calls", got)
	}
}
