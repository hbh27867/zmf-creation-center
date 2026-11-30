package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSplitParamListAndChineseTypographyDirective(t *testing.T) {
	got := splitParamList("C-08, C-15 + C-29")
	if len(got) != 3 || got[0] != "C-08" || got[1] != "C-15" || got[2] != "C-29" {
		t.Fatalf("unexpected splitParamList: %#v", got)
	}
	if splitParamList("   ") != nil {
		t.Fatalf("expected nil for empty input")
	}

	pZhCopy := appendChineseTypographyDirective("风格名称：Bold Retro Advertising Cartoon。", "poster", "EC-024", "海洋公园海豚剧场", "海洋公园\n与海洋一起呼吸")
	if !strings.Contains(pZhCopy, "简体中文") {
		t.Fatalf("expected Simplified Chinese directive for Chinese poster copy, got: %s", pZhCopy)
	}

	pEnCopy := appendChineseTypographyDirective("Style name: Bold Retro Advertising Cartoon.", "poster", "EC-024", "Ocean Park", "OCEAN PARK")
	if strings.Contains(pEnCopy, "简体中文") {
		t.Fatalf("did not expect Chinese directive for explicit English copy, got: %s", pEnCopy)
	}

	pPure := appendChineseTypographyDirective("风格名称：French Café Sketch。", "pure-image", "", "秋天咖啡馆", "")
	if strings.Contains(pPure, "简体中文") {
		t.Fatalf("did not expect typography directive for pure-image mode, got: %s", pPure)
	}
}

func TestSiteGenerateDisabledBeforeQuoteAndModelLookup(t *testing.T) {
	var calls atomic.Int32
	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer webSrv.Close()

	srv, _ := setupTestServer(t, webSrv.URL)
	rec := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/generate", map[string]any{
		"mode":       "single",
		"title":      "海洋公园海报",
		"modelRef":   "site:gpt-image-2.5",
		"resolution": "1k",
		"confirmed":  true,
		"items": []map[string]any{{
			"theme": "海洋公园海豚剧场，三只海豚跃出水面",
			"style": "FA-001",
			"text":  "海洋公园\n与海洋一起呼吸",
			"mode":  "poster",
		}},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "停用网站生图模型") {
		t.Fatalf("expected site generate rejection, got %d %s", rec.Code, rec.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled site generate made %d network calls", got)
	}
}
