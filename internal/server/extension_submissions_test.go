package server

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestExtensionSubmissionsProxyDisabledWithoutNetwork(t *testing.T) {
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
		{http.MethodPost, "/api/extensions/submissions"},
		{http.MethodGet, "/api/extensions/submissions/mine"},
	} {
		rr := doReq(t, h, srv.Token, tc.method, tc.path, map[string]any{})
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
			t.Fatalf("%s %s was not disabled: %d %s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled extension submissions made %d website calls", got)
	}
}

func TestExtensionSubmissionInspectDisabledAndTagsDeduplicated(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/extensions/submissions/inspect", map[string]any{
		"repoUrl": "alice/handraw-sketch-board",
	})
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
		t.Fatalf("extension inspection was not disabled: %d %s", rr.Code, rr.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled extension inspection made %d network calls", got)
	}

	got := dedupeShortTags([]string{"白板", "手绘", "白板", "流程图", "手绘", "Obsidian", "卡片", "图表", "模板", "多余"})
	want := []string{"白板", "手绘", "流程图", "Obsidian", "卡片"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("local tag dedup changed: got %v, want %v", got, want)
	}
}
