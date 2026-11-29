package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAccountAvatarEndpointsDisabledWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/account"},
		{http.MethodPost, "/api/account/logout"},
	} {
		rr := doReq(t, h, srv.Token, tc.method, tc.path, nil)
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
			t.Fatalf("%s %s was not disabled: %d %s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled account endpoints made %d website calls", got)
	}
}
