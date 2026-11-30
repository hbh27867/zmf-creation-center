package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestTelemetryIsDefensivelyDisabled(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	endpoint := func() string { return srv.URL }
	anonID := func() string { return "dc_test" }
	token := func() string { return "token" }
	empty := func() string { return "" }
	for _, tc := range []struct {
		name        string
		enabled     func() bool
		siteBase    func() string
		anonID      func() string
		token       func() string
		withoutHTTP bool
	}{
		{name: "default_unconfigured", withoutHTTP: true},
		{name: "configured_consent_unknown", siteBase: endpoint, anonID: anonID, token: token},
		{name: "configured_consent_denied", enabled: func() bool { return false }, siteBase: endpoint, anonID: anonID, token: token},
		{name: "configured_consent_granted", enabled: func() bool { return true }, siteBase: endpoint, anonID: anonID, token: token},
		{name: "granted_empty_endpoint", enabled: func() bool { return true }, siteBase: empty, anonID: empty, token: empty},
		{name: "granted_without_http_client", enabled: func() bool { return true }, siteBase: endpoint, anonID: anonID, token: token, withoutHTTP: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New("v1")
			if !tc.withoutHTTP {
				c.HTTP = srv.Client()
			}
			c.Enabled = tc.enabled
			c.SiteBase = tc.siteBase
			c.AnonID = tc.anonID
			c.Token = tc.token

			for i := 0; i < 10; i++ {
				c.Track("client_launch", map[string]any{"loggedIn": true})
			}
			if c.ReportError(ErrorReport{Category: "test", Message: "must not leave the machine"}) {
				t.Fatal("disabled telemetry accepted an error report")
			}
			ctx, cancel := context.WithCancel(context.Background())
			c.Start(ctx)
			c.Flush(ctx)
			cancel()

			snapshot := c.Snapshot()
			if snapshot.Enabled {
				t.Fatal("telemetry must remain disabled")
			}
			if snapshot.SessionID != "" || len(snapshot.RecentBatches) != 0 {
				t.Fatalf("disabled telemetry exposed session or sent batches: %+v", snapshot)
			}
			c.mu.Lock()
			queued := len(c.queue)
			c.mu.Unlock()
			if queued != 0 {
				t.Fatalf("disabled telemetry queued %d events, want 0", queued)
			}
			if got := calls.Load(); got != 0 {
				t.Fatalf("telemetry must send zero requests, got %d", got)
			}
		})
	}
}
