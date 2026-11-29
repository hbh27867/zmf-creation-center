package telemetry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSanitizeErrorTextAndStack(t *testing.T) {
	raw := `Get https://handraw-style.com/api/me?token=secret123: open C:\Users\Alice\handraw\settings.json failed; Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload123456.sig123456; contact alice@example.com 13800138000 hwc_abcdef1234567890 sk-testkey12345678`
	got := SanitizeErrorText(raw)
	for _, forbidden := range []string{"Alice", "secret123", "eyJhbGciOiJIUzI1NiJ9", "alice@example.com", "13800138000", "hwc_abcdef1234567890", "sk-testkey12345678"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("SanitizeErrorText leaked %q in %q", forbidden, got)
		}
	}
	if !strings.Contains(got, `C:\Users\<USER>\`) || !strings.Contains(got, "<EMAIL>") || !strings.Contains(got, "<PHONE>") {
		t.Fatalf("expected redaction placeholders, got %q", got)
	}

	stack := "goroutine 1 [running]:\n" +
		"github.com/yang0/handraw-client/internal/server.(*Server).h.func1()\n" +
		"\tE:/projectHome/handraw-client/internal/server/server.go:350 +0x123\n" +
		"net/http.HandlerFunc.ServeHTTP(...)\n" +
		"\t/Users/bob/sdk/go/src/net/http/server.go:2220\n"
	sanStack := SanitizeStack(stack)
	if strings.Contains(sanStack, "bob") || strings.Contains(sanStack, "E:/projectHome/") {
		t.Fatalf("SanitizeStack leaked local path: %q", sanStack)
	}
	if !strings.Contains(sanStack, "handraw-client/internal/server/server.go:350") {
		t.Fatalf("SanitizeStack lost project frame: %q", sanStack)
	}
}

func TestReportErrorIsDisabledRegardlessOfConsent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	for _, tc := range []struct {
		name    string
		enabled func() bool
	}{
		{name: "consent_unknown"},
		{name: "consent_denied", enabled: func() bool { return false }},
		{name: "consent_granted", enabled: func() bool { return true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New("v1")
			c.HTTP = srv.Client()
			c.SiteBase = func() string { return srv.URL }
			c.AnonID = func() string { return "dc_test" }
			c.Token = func() string { return "token" }
			c.Enabled = tc.enabled

			for _, report := range []ErrorReport{
				{Category: "api_5xx", Source: "frontend", Route: "POST /api/generate", Status: 500, Message: "boom"},
				{Category: "media_broken", Source: "frontend", Domain: "cdn.example.com", Message: "image failed"},
				{Category: "http_panic", Source: "backend", Route: "GET /api/works", Status: 500, Message: "nil pointer"},
			} {
				if c.ReportError(report) {
					t.Fatalf("disabled telemetry accepted error report: %+v", report)
				}
			}
			c.mu.Lock()
			queued := len(c.queue)
			c.mu.Unlock()
			c.errMu.Lock()
			seen, tierTimes := len(c.errSeen), len(c.errTierTimes)
			c.errMu.Unlock()
			if queued != 0 || seen != 0 || tierTimes != 0 {
				t.Fatalf("disabled error reporting retained state: queued=%d seen=%d tierTimes=%d", queued, seen, tierTimes)
			}
			if c.Snapshot().Enabled {
				t.Fatal("telemetry must remain disabled")
			}
			if got := calls.Load(); got != 0 {
				t.Fatalf("disabled error reporting sent %d requests, want 0", got)
			}
		})
	}
}

func TestSanitizeNonUsersPathsAndGroupIdenticalUpdaterErrors(t *testing.T) {
	msgA := `替换程序失败：rename D:\download\handraw-windows-amd64.exe D:\download\handraw-windows-amd64.exe.old: Access is denied.`
	msgB := `替换程序失败：rename C:\Users\Alice\Downloads\handraw-windows-amd64 (1).exe C:\Users\Alice\Downloads\handraw-windows-amd64 (1).exe.old: Access is denied.`

	sanA := SanitizeErrorText(msgA)
	if strings.Contains(sanA, `D:\download\`) {
		t.Fatalf("expected non-Users drive folder redacted, got %q", sanA)
	}
	if !strings.Contains(sanA, `<WIN_PATH>\handraw-windows-amd64.exe`) {
		t.Fatalf("expected filename preserved with <WIN_PATH>, got %q", sanA)
	}

	sanB := SanitizeErrorText(msgB)
	if strings.Contains(sanB, "Alice") {
		t.Fatalf("expected Windows username redacted, got %q", sanB)
	}

	fpA := errorFingerprint(ErrorReport{Category: "updater_apply", Source: "backend", Message: msgA})
	fpB := errorFingerprint(ErrorReport{Category: "updater_apply", Source: "backend", Message: msgB})
	if fpA != fpB {
		t.Fatalf("expected identical fingerprint across different install paths, got %q vs %q", fpA, fpB)
	}
}

func TestSanitizeDomain(t *testing.T) {
	if got := SanitizeDomain("https://user:pass@PBS.TWIMG.COM:443/media/abc.jpg?name=large"); got != "pbs.twimg.com" {
		t.Fatalf("SanitizeDomain got %q, want pbs.twimg.com", got)
	}
	if got := SanitizeDomain("http://127.0.0.1:18520/files/local?p=C:/secret"); got != "localhost" {
		t.Fatalf("SanitizeDomain loopback got %q, want localhost", got)
	}
}
