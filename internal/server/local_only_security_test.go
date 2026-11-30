package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/obsidian"
	"github.com/hbh27867/zmf-creation-center/client/internal/plugins"
	"github.com/hbh27867/zmf-creation-center/client/internal/skills"
)

func TestLocalInstallRejectsUNCBeforeFilesystemAccess(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	unc := `\\attacker.invalid\share\payload`
	skillMgr := skills.New(t.TempDir())
	if _, err := skillMgr.InstallFromLocalWithSource(unc, "test"); err == nil || !strings.Contains(err.Error(), "仅允许本机固定磁盘") {
		t.Fatalf("local skill install did not reject UNC before stat: %v", err)
	}
	pluginMgr := plugins.NewRuntime(t.TempDir())
	if _, err := pluginMgr.Install(context.Background(), unc); err == nil || !strings.Contains(err.Error(), "仅允许本机固定磁盘") {
		t.Fatalf("plugin install did not reject UNC before stat: %v", err)
	}
	if _, err := pluginMgr.InstallLocal("link:" + unc); err == nil || !strings.Contains(err.Error(), "仅允许本机固定磁盘") {
		t.Fatalf("linked plugin install did not reject UNC before stat: %v", err)
	}
	obsMgr := obsidian.New(t.TempDir())
	if _, err := obsMgr.ImportLocalPlugin(unc, true, "local"); err == nil || !strings.Contains(err.Error(), "仅允许本机固定磁盘") {
		t.Fatalf("Obsidian import did not reject UNC before stat: %v", err)
	}

	for _, def := range chatAgentToolDefs(false) {
		if def.Function.Name == "install_skill" || def.Function.Name == "install_plugin" {
			t.Fatalf("provider tool definitions still advertise automatic %s install", def.Function.Name)
		}
	}

	h := srv.Handler()
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/plugins/install", map[string]any{"source": unc}},
		{http.MethodPost, "/api/article/obsidian/install", map[string]any{"sourceType": "local", "dir": unc}},
		{http.MethodPost, "/api/article/obsidian/import-batch", map[string]any{"items": []map[string]any{{"dir": unc}}}},
	} {
		rr := doReq(t, h, srv.Token, tc.method, tc.path, tc.body)
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "仅允许本机固定磁盘") {
			t.Fatalf("%s did not reject UNC: %d %s", tc.path, rr.Code, rr.Body.String())
		}
	}
	rr := doReq(t, h, srv.Token, http.MethodPost, "/api/skills/import-local", map[string]any{
		"items": []map[string]any{{"dir": unc}},
	})
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "仅允许本机固定磁盘") {
		t.Fatalf("skill import did not report UNC rejection: %d %s", rr.Code, rr.Body.String())
	}

	// Provider-controlled chat tools cannot install or enable anything, even for
	// an otherwise valid local path.
	for _, name := range []string{"install_skill", "install_plugin"} {
		out, trace := (&chatExecContext{srv: srv, resp: &chatTurnResponse{}}).runTool(context.Background(), name,
			fmt.Sprintf(`{"source":%q}`, filepath.Join(t.TempDir(), "local")))
		if trace.OK || !strings.Contains(out, "自动安装已禁用") {
			t.Fatalf("%s was not disabled: trace=%+v out=%s", name, trace, out)
		}
	}
}

func TestGalleryRemoteCacheRequiresExplicitOptIn(t *testing.T) {
	var requests atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(tinyPNG(t))
	}))
	defer remote.Close()

	srv, _ := setupTestServer(t, "")
	galDir := appdir.Galleries()
	manifest := fmt.Sprintf(`{
		"id":"remote-only","name":"远程测试","supportsRefImage":true,
		"items":[{"id":"R-1","name":"远程图片","traits":"远程参考","image":"images/r1.png","remoteImage":%q,"remoteThumb":%q}]
	}`, remote.URL+"/image.png", remote.URL+"/thumb.png")
	if err := os.WriteFile(filepath.Join(galDir, "remote-only.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.Galleries.InvalidateFileCache()
	target, ok := srv.resolveGalleryImageTarget("remote-only", "R-1", "", false)
	if !ok || target.CachePath == "" || len(target.RemoteURLs) == 0 {
		t.Fatalf("expected remote-only target, got %+v ok=%v", target, ok)
	}
	h := srv.Handler()
	if rr := doReq(t, h, srv.Token, http.MethodGet, "/api/galleries/remote-only/items/R-1/image", nil); rr.Code != http.StatusNotFound {
		t.Fatalf("uncached image browse should be 404, got %d", rr.Code)
	}
	if _, err := srv.readGalleryImageDataURL(context.Background(), "remote-only", "R-1", "", "full", false); err == nil {
		t.Fatal("uncached data URL unexpectedly succeeded without allowRemote")
	}
	if _, err := srv.materializeGalleryItem(context.Background(), "remote-only", "R-1", "", false); err == nil {
		t.Fatal("materialize unexpectedly downloaded without allowRemote")
	}
	rrPrompt := doReq(t, h, srv.Token, http.MethodPost, "/api/prompt", map[string]any{
		"theme": "本地提示词", "galleryRefs": []map[string]any{{"kind": "remote-only", "id": "R-1"}},
	})
	if rrPrompt.Code != http.StatusOK || strings.Contains(rrPrompt.Body.String(), target.CachePath) {
		t.Fatalf("prompt parsing used an uncached remote image: %d %s", rrPrompt.Code, rrPrompt.Body.String())
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("browse/data URL/prompt made %d remote requests without opt-in", got)
	}

	// The dedicated user materialize endpoint is the explicit download operation.
	rrMat := doReq(t, h, srv.Token, http.MethodPost, "/api/galleries/remote-only/items/R-1/materialize", map[string]any{})
	if rrMat.Code != http.StatusOK || requests.Load() != 1 {
		t.Fatalf("explicit materialize failed: code=%d requests=%d body=%s", rrMat.Code, requests.Load(), rrMat.Body.String())
	}
	if st, err := os.Stat(target.CachePath); err != nil || st.Size() == 0 {
		t.Fatalf("materialized cache missing: %v", err)
	}
	if rr := doReq(t, h, srv.Token, http.MethodGet, "/api/galleries/remote-only/items/R-1/image", nil); rr.Code != http.StatusOK {
		t.Fatalf("cached image browse failed: %d %s", rr.Code, rr.Body.String())
	}
	if requests.Load() != 1 {
		t.Fatalf("cached browse downloaded again: %d requests", requests.Load())
	}
}

func TestRemoteImageImportSSRFMIMEAndSizeGuards(t *testing.T) {
	var requests atomic.Int32
	png := tinyPNG(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(png)
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not an image</html>"))
		case "/fake":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0, 'I', 'H', 'D', 'R'})
		case "/mismatch":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(png)
		case "/large":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", fmt.Sprint(maxRemoteImageBytes+1))
			_, _ = w.Write(bytes.Repeat([]byte{0}, maxRemoteImageBytes+1))
		case "/redirect":
			http.Redirect(w, r, "/png", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer remote.Close()

	orig := allowPrivateURLFetchForTest
	allowPrivateURLFetchForTest = false
	t.Cleanup(func() { allowPrivateURLFetchForTest = orig })
	for _, raw := range []string{remote.URL + "/png", "http://localhost:8080/png", "http://10.0.0.1/png", "http://169.254.169.254/latest"} {
		if _, err := fetchRemoteImageBytes(context.Background(), raw); err == nil {
			t.Fatalf("private/loopback import %q unexpectedly succeeded", raw)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("blocked imports made %d requests", requests.Load())
	}
	client := newSafeExtractHTTPClient(1)
	privateReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	viaURL, _ := url.Parse(remote.URL)
	if err := client.CheckRedirect(privateReq, []*http.Request{{URL: viaURL}}); err == nil {
		t.Fatal("redirect to loopback was not rejected")
	}

	// Loopback opt-in is test-only and lets us exercise positive public-import
	// semantics without any external network access.
	allowPrivateURLFetchForTest = true
	if raw, err := fetchRemoteImageBytes(context.Background(), remote.URL+"/png"); err != nil || !bytes.Equal(raw, png) {
		t.Fatalf("valid image import failed: %v", err)
	}
	if raw, err := fetchRemoteImageBytes(context.Background(), remote.URL+"/redirect"); err != nil || !bytes.Equal(raw, png) {
		t.Fatalf("valid redirected image import failed: %v", err)
	}
	for _, path := range []string{"/html", "/fake", "/mismatch", "/large"} {
		if _, err := fetchRemoteImageBytes(context.Background(), remote.URL+path); err == nil {
			t.Fatalf("invalid/oversized image %s unexpectedly succeeded", path)
		}
	}

	srv, _ := setupTestServer(t, "")
	h := srv.Handler()
	allowPrivateURLFetchForTest = false
	before := requests.Load()
	rr := doReq(t, h, srv.Token, http.MethodPost, "/api/inspirations/materialize-refs", map[string]any{
		"refSpecs": []map[string]any{{"index": 1, "source": "media_ref", "url": remote.URL + "/png"}},
	})
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "下载参考图 1 失败") || requests.Load() != before {
		t.Fatalf("materialize-refs SSRF guard failed: %d %s", rr.Code, rr.Body.String())
	}
	allowPrivateURLFetchForTest = true
	for _, path := range []string{"/html", "/large", "/png"} {
		rr = doReq(t, h, srv.Token, http.MethodPost, "/api/inspirations/materialize-refs", map[string]any{
			"refSpecs": []map[string]any{{"index": 1, "source": "media_ref", "url": remote.URL + path}},
		})
		if rr.Code != http.StatusOK {
			t.Fatalf("materialize-refs %s returned %d: %s", path, rr.Code, rr.Body.String())
		}
		if path == "/png" {
			if !strings.Contains(rr.Body.String(), `"localPath"`) {
				t.Fatalf("valid materialize-refs did not cache image: %s", rr.Body.String())
			}
		} else if strings.Contains(rr.Body.String(), `"localPath"`) || !strings.Contains(rr.Body.String(), "下载参考图 1 失败") {
			t.Fatalf("invalid materialize-refs %s was accepted: %s", path, rr.Body.String())
		}
	}
}

func TestInspirationsListWithNilSite(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	srv.Site = nil
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/inspirations", nil)
	out, err := srv.inspirationsList(rr, req)
	if err != nil {
		t.Fatalf("nil-site inspiration list failed: %v", err)
	}
	data, _ := out.(map[string]any)
	if data == nil || data["siteBase"] != "" {
		t.Fatalf("nil-site list must return empty siteBase: %#v", out)
	}
}

func TestExplicitSlashLocalPluginInstallStillWorks(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"local-slash-plugin","version":"1.0.0","handraw":{"id":"local-slash-plugin","name":"本地插件"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	resp := &chatTurnResponse{}
	handled, err := srv.handleChatSlashCommand(context.Background(), "/install-plugin "+dir, resp)
	if err != nil || !handled || !resp.PluginsChanged {
		t.Fatalf("explicit local plugin install failed: handled=%v changed=%v err=%v", handled, resp.PluginsChanged, err)
	}
	if _, err := srv.Plugins.Community("local-slash-plugin"); err != nil {
		t.Fatalf("installed plugin missing: %v", err)
	}
	if _, err := srv.handleChatSlashCommand(context.Background(), "/install-plugin "+`\\attacker.invalid\share`, &chatTurnResponse{}); err == nil {
		t.Fatal("explicit slash install accepted UNC path")
	}
}
