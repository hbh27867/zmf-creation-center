package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

func TestIsLocalOriginExactHostMatch(t *testing.T) {
	ok := []string{
		"http://127.0.0.1", "http://127.0.0.1:18520", "http://localhost:18520",
		"https://wails.localhost", "http://[::1]:18520", "wails://wails",
	}
	bad := []string{
		"http://127.0.0.1.attacker.example", "http://127.0.0.1.attacker.example:18520",
		"http://localhost.attacker.example", "https://wails.localhost.attacker.example",
		"http://attacker.example", "https://handraw-style.com", "file://", "null", "",
		"http://127.0.0.1@attacker.example",
	}
	for _, o := range ok {
		if !isLocalOrigin(o) {
			t.Errorf("expected local origin: %q", o)
		}
	}
	for _, o := range bad {
		if isLocalOrigin(o) {
			t.Errorf("must reject origin: %q", o)
		}
	}
	if !isClipOrigin("chrome-extension://abcdefghijklmnop") {
		t.Errorf("paired extension origin should be accepted on clip paths")
	}
	if isClipOrigin("http://localhost.attacker.example") {
		t.Errorf("clip origin must not accept look-alike hosts")
	}
}

func rawReq(h http.Handler, method, target, host string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://127.0.0.1:18520"+target, bytes.NewBufferString(body))
	req.Host = host
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// #171: the DNS-rebinding chain reproduced during the security review.
func TestLocalServerRejectsRebindingAndSimpleRequestBypass(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	defer cancel()
	srv.Web = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}}
	h := srv.Handler()
	tok := srv.Token

	// 1. A foreign Host (rebinding page) must not get the UI or the token cookie.
	rr := rawReq(h, "GET", "/", "127.0.0.1.attacker.example:18520", nil, "")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("foreign Host should be rejected, got %d", rr.Code)
	}
	if strings.Contains(rr.Header().Get("Set-Cookie"), "hw=") {
		t.Fatalf("token cookie must not be issued to a foreign Host")
	}

	// 2. Look-alike Origin with a valid token in the query, text/plain body.
	rr = rawReq(h, "POST", "/api/posts?t="+tok, "127.0.0.1:18520",
		map[string]string{"Origin": "http://127.0.0.1.attacker.example", "Content-Type": "text/plain"}, `{"platform":"xiaohongshu"}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("look-alike origin must be rejected, got %d %s", rr.Code, rr.Body.String())
	}

	// 3. Even without an Origin header, a write that carries the token only in
	//    the query/cookie (what a cross-site "simple" request can do) is refused.
	rr = rawReq(h, "POST", "/api/posts?t="+tok, "127.0.0.1:18520",
		map[string]string{"Content-Type": "text/plain"}, `{"platform":"xiaohongshu"}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("write without token header must be rejected, got %d", rr.Code)
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:18520/api/posts", bytes.NewBufferString(`{}`))
	req.Host = "127.0.0.1:18520"
	req.AddCookie(&http.Cookie{Name: "hw", Value: tok})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cookie-only write must be rejected, got %d", rec.Code)
	}

	// 4. The desktop UI's own requests keep working.
	rr = rawReq(h, "POST", "/api/posts", "127.0.0.1:18520",
		map[string]string{"Origin": "http://127.0.0.1:18520", "X-Handraw-Token": tok, "Content-Type": "application/json"}, `{"platform":"xiaohongshu"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("legitimate UI write should succeed, got %d %s", rr.Code, rr.Body.String())
	}
	rr = rawReq(h, "GET", "/api/posts?t="+tok, "localhost:18520", nil, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("token-in-query reads (image src) should still work, got %d", rr.Code)
	}
	rr = rawReq(h, "GET", "/", "127.0.0.1:18520", nil, "")
	if !strings.Contains(rr.Header().Get("Set-Cookie"), "hw=") {
		t.Fatalf("UI on a local Host should still receive the token cookie")
	}
}

// #171: HTML/SVG from library folders must not run as same-origin pages.
func TestActiveDocumentsServedSandboxed(t *testing.T) {
	for _, p := range []string{"a.svg", "b.HTML", "c.xml"} {
		if !isActiveDocumentExt(p) {
			t.Errorf("%s should be sandboxed", p)
		}
	}
	for _, p := range []string{"a.png", "b.jpg", "c.webp", "d.mp4", "e.pdf"} {
		if isActiveDocumentExt(p) {
			t.Errorf("%s should be served normally", p)
		}
	}
}

func TestLocalOpenActionRemainsAvailable(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	host := &recordingHost{}
	srv.Host = host
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/open", map[string]any{"path": `C:\Users\test\Pictures`})
	if rr.Code != http.StatusOK || host.openedPath != `C:\Users\test\Pictures` {
		t.Fatalf("local open action was blocked or did not reach host: %d %s", rr.Code, rr.Body.String())
	}
}

func TestWebsiteFeaturesAreBlockedBeforeDispatch(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()
	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()

	for _, target := range []string{
		"/api/account", "/api/account/login", "/api/deeplink/pending", "/api/site/history",
		"/api/quote", "/api/resources/community", "/api/resources/ranking",
		"/api/mine/sync", "/api/mine/styles/ST-001/publish",
		"/api/works/1/publish", "/api/inspirations/1/publish", "/api/canvas/sync",
		"/api/skills/check-updates", "/api/plugins/check", "/api/plugins/updates", "/api/update/check",
		"/api/galleries/packs", "/api/article/obsidian/market", "/files/market-icon", "/files/remote",
		"/api/telemetry/event", "/api/extensions/submissions",
	} {
		rr := doReq(t, h, srv.Token, "POST", target, map[string]any{})
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "website_feature_disabled") {
			t.Fatalf("%s was not blocked: %d %s", target, rr.Code, rr.Body.String())
		}
	}
	if rr := doReq(t, h, srv.Token, "GET", "/api/models", nil); rr.Code != http.StatusOK {
		t.Fatalf("local models endpoint failed: %d %s", rr.Code, rr.Body.String())
	}
	if calls.Load() != 0 {
		t.Fatalf("website endpoints made %d network calls", calls.Load())
	}
}

func TestRemoteInstallsRejectedLocally(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	h := srv.Handler()
	for _, tc := range []struct {
		path       string
		body       map[string]any
		wantStatus int
		wantText   string
	}{
		{"/api/skills/install", map[string]any{"source": "https://example.invalid/skill.zip"}, http.StatusForbidden, "website_feature_disabled"},
		{"/api/plugins/install", map[string]any{"source": "https://example.invalid/plugin.zip"}, http.StatusBadRequest, "仅允许本机固定磁盘"},
		{"/api/article/obsidian/install", map[string]any{"sourceType": "github", "repo": "owner/repo"}, http.StatusForbidden, "website_feature_disabled"},
	} {
		rr := doReq(t, h, srv.Token, http.MethodPost, tc.path, tc.body)
		if rr.Code != tc.wantStatus || !strings.Contains(rr.Body.String(), tc.wantText) {
			t.Fatalf("%s remote install was not rejected: %d %s", tc.path, rr.Code, rr.Body.String())
		}
	}
	for _, path := range []string{
		"/api/skills/discover", "/api/plugins/dsh/discover", "/api/article/obsidian/discover",
		"/api/skills/install", "/api/plugins/install", "/api/galleries/packs/local/uninstall",
	} {
		if isWebsiteFeaturePath(path) {
			t.Fatalf("local-only path must remain reachable: %s", path)
		}
	}
}

func TestLegacyGenerateAndSiteAIAreDisabled(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	h := srv.Handler()
	rr := doReq(t, h, srv.Token, "POST", "/api/generate", map[string]any{"modelRef": "local:image"})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "结构化提示词生成已停用") {
		t.Fatalf("structured generate was not blocked: %d %s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, srv.Token, "POST", "/api/generate", map[string]any{"modelRef": "site:auto", "directPrompt": true})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "停用网站生图模型") {
		t.Fatalf("site generate was not blocked: %d %s", rr.Code, rr.Body.String())
	}
	if _, err := resolveAIRoute("text", "site:auto"); err == nil {
		t.Fatal("site AI override was accepted")
	}
	rr = doReq(t, h, srv.Token, "PATCH", "/api/settings", map[string]any{"autoCheckUpdate": true})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("auto-update re-enable was accepted: %d %s", rr.Code, rr.Body.String())
	}
}
