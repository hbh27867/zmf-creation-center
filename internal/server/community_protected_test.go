package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCommunityProtectedResourcesAndSiteModelGateDisabled(t *testing.T) {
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
		{http.MethodGet, "/api/resources/community"},
		{http.MethodPost, "/api/resources/community/CS-001/unlock"},
		{http.MethodPost, "/api/mine/styles/doc-my-style/publish"},
	} {
		rr := doReq(t, h, srv.Token, tc.method, tc.path, map[string]any{})
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
			t.Fatalf("%s %s was not disabled: %d %s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}

	rrGen := doReq(t, h, srv.Token, http.MethodPost, "/api/generate", map[string]any{
		"modelRef": "site:seedream-4.5",
		"input":    map[string]any{"style": "CS-001"},
	})
	if rrGen.Code != http.StatusBadRequest || !strings.Contains(rrGen.Body.String(), "停用网站生图模型") {
		t.Fatalf("site generation was not disabled: %d %s", rrGen.Code, rrGen.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled community features made %d website calls", got)
	}
}
