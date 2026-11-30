package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAttributionRouteReturnsEmptyListNotNull(t *testing.T) {
	db, _, _ := openCompareFixture(t)
	handler := NewZMFAttributionAPI(db).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/zmf/attribution", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"segments":[]`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("attribution must not be cached: %v", recorder.Header())
	}
}
