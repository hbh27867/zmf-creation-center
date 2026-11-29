package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAnnotateEditGenerationDisabledWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	for _, tc := range []struct {
		name     string
		modelRef string
		want     string
	}{
		{"site", "site:gpt-image-2.5", "停用网站生图模型"},
		{"structured", "local-provider:image-model", "结构化提示词生成已停用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := doReq(t, h, srv.Token, http.MethodPost, "/api/generate", map[string]any{
				"mode":      "edit",
				"modelRef":  tc.modelRef,
				"confirmed": true,
				"input":     map[string]any{"mode": "edit", "theme": "把极光改成金色的"},
				"annotations": []map[string]any{
					{"x": 0.48, "y": 0.25, "text": "把极光改成金色的"},
				},
			})
			if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), tc.want) {
				t.Fatalf("annotated edit was not disabled: %d %s", rr.Code, rr.Body.String())
			}
		})
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled annotated edit made %d network calls", got)
	}
}
