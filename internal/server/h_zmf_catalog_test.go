package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestZMFCatalogReferenceRouteServesReadOnlyRows(t *testing.T) {
	handler := (&Server{}).h((&Server{}).zmfReferenceList)
	mux := http.NewServeMux()
	mux.Handle("GET /api/zmf/reference/{kind}", handler)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/zmf/reference/styles", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"not_for_production":true`) || !strings.Contains(body, `"number":"FA-001"`) {
		t.Fatalf("reference rows missing: %s", body[:min(200, len(body))])
	}
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/zmf/reference/bogus", nil))
	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "unknown_reference_kind") {
		t.Fatalf("unknown kind status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestZMFCatalogCardsRejectsUnknownTrack(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	mux.Handle("GET /api/zmf/catalog/{track}", s.h(s.zmfCatalogCards))
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/zmf/catalog/bogus", nil))
	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "unknown_v3_track") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
