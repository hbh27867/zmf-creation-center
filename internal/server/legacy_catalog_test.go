package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
)

func TestLegacyCatalogWriteEndpointsReturnMethodNotAllowed(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	handler := srv.Handler()
	for _, target := range []string{
		"/api/zmf/legacy/style",
		"/api/zmf/legacy/style/ZM-R2-J",
	} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			rr := doReq(t, handler, "", method, target, map[string]any{"cardId": "ZM-R2-J"})
			if rr.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s status=%d want=405 body=%s", method, target, rr.Code, rr.Body.String())
			}
			if got := rr.Header().Get("Allow"); got != "GET, HEAD" {
				t.Fatalf("%s %s Allow=%q want=%q", method, target, got, "GET, HEAD")
			}
		}
	}
}

func TestProductionRejectsBuiltinReferenceLibraryLayouts(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	cancel()
	packDir := filepath.Join(t.TempDir(), "embedded-pack")
	if err := resources.EnsureBuiltin(packDir); err != nil {
		t.Fatal(err)
	}
	pack, err := resources.Load(packDir)
	if err != nil {
		t.Fatal(err)
	}
	if pack.ReferenceLibrary == nil || pack.ReferenceLibrary.Kind != "reference_library" || !pack.ReferenceLibrary.NotForProduction {
		t.Fatalf("builtin references not registered as non-production reference_library: %+v", pack.ReferenceLibrary)
	}
	previous := resources.Current()
	resources.SetCurrent(pack)
	t.Cleanup(func() { resources.SetCurrent(previous) })
	srv.PackDir = packDir

	rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, "/api/resources/layouts?q=SB-001", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("production layout read status=%d want=403 body=%s", rr.Code, rr.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "E_CATALOG_NOT_PRODUCTION" {
		t.Fatalf("production layout read code=%q want=E_CATALOG_NOT_PRODUCTION", body.Code)
	}
	for _, target := range []string{
		"/api/galleries",
		"/api/galleries/layouts/items",
		"/api/galleries/layouts/items/SB-001",
		"/api/galleries/layouts/items/SB-001/image",
	} {
		rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, target, nil)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("%s status=%d want=403 body=%s", target, rr.Code, rr.Body.String())
		}
		var bypassBody struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &bypassBody); err != nil {
			t.Fatal(err)
		}
		if bypassBody.Code != "E_CATALOG_NOT_PRODUCTION" {
			t.Fatalf("%s code=%q want=E_CATALOG_NOT_PRODUCTION", target, bypassBody.Code)
		}
	}
}
