package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestUpdateAPIDisabledBeforeFeedAndAssetRequests(t *testing.T) {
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
	}{
		{http.MethodGet, "/api/update"},
		{http.MethodPost, "/api/update/check"},
		{http.MethodPost, "/api/update/download"},
		{http.MethodPost, "/api/update/apply"},
		{http.MethodPost, "/api/update/resources"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			requireWebsiteFeatureDisabled(t, doReq(t, h, srv.Token, tc.method, tc.target, map[string]any{}))
		})
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("disabled updater made %d website requests", got)
	}
}
