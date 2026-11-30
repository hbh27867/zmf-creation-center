package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/telemetry"
)

func TestFullPipelineErrorObservabilityDisabledWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	tel := telemetry.New("0.1.0-test")
	tel.SiteBase = func() string { return mockSite.URL }
	srv.Telemetry = tel
	h := srv.Handler()

	rrRemote := doReq(t, h, srv.Token, http.MethodGet,
		"/files/remote?url="+url.QueryEscape("https://pbs.twimg.com/media/secret123.jpg?name=large&token=xyz"), nil)
	if rrRemote.Code != http.StatusForbidden || !strings.Contains(rrRemote.Body.String(), `"code":"website_feature_disabled"`) {
		t.Fatalf("remote media proxy was not disabled: %d %s", rrRemote.Code, rrRemote.Body.String())
	}

	rrTel := doReq(t, h, srv.Token, http.MethodPost, "/api/telemetry/event", map[string]any{
		"event": "client_error",
		"props": map[string]any{"category": "media_broken", "severity": "warn"},
	})
	if rrTel.Code != http.StatusForbidden || !strings.Contains(rrTel.Body.String(), `"code":"website_feature_disabled"`) {
		t.Fatalf("telemetry endpoint was not disabled: %d %s", rrTel.Code, rrTel.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled remote media and telemetry made %d website calls", got)
	}
}
