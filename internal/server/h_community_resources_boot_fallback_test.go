package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/secrets"
)

func TestCommunityCatalogNeverContactsWebsite(t *testing.T) {
	var calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer mock.Close()

	srv, _ := setupTestServer(t, mock.URL)
	if err := secrets.Set(secrets.SiteToken, "hwt_logged_in_187"); err != nil {
		t.Fatalf("set test site token: %v", err)
	}
	t.Cleanup(func() { _ = secrets.Delete(secrets.SiteToken) })

	snap := srv.communityCatalog(context.Background(), true)
	if calls.Load() != 0 {
		t.Fatalf("standalone community catalog made %d website requests", calls.Load())
	}
	if len(snap.Styles) != 0 || len(snap.Layouts) != 0 {
		t.Fatalf("standalone catalog exposed remote resources: %+v", snap)
	}
}
