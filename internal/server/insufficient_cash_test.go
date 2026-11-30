package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/jobs"
)

func TestSiteGenerateDisabledBeforeBalanceAndQuoteLookup(t *testing.T) {
	var calls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	h := srv.Handler()
	rr := doReq(t, h, srv.Token, http.MethodPost, "/api/generate", map[string]any{
		"mode":       "single",
		"title":      "测试2K余额不足",
		"modelRef":   "site:gpt-image-2.5",
		"resolution": "2k",
		"input": map[string]any{
			"theme": "一只喝咖啡的橘猫",
			"style": "FA-001",
			"ratio": "3:4",
		},
	})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "停用网站生图模型") {
		t.Fatalf("expected site generate rejection, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if _, ok := resp["insufficient_cash"]; ok {
		t.Fatal("site balance response must not be exposed")
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled site generate made %d network calls", got)
	}
}

func TestFormatInsufficientCashErrorVariants(t *testing.T) {
	msg2k := jobs.FormatInsufficientCashError("2k", 10, 0, 58, true, true, false)
	if !strings.Contains(msg2k, "2K") || !strings.Contains(msg2k, "58 张 1K 免费") || !strings.Contains(msg2k, "赠金") {
		t.Fatalf("unexpected 2k message: %q", msg2k)
	}
	msg2kUnknown := jobs.FormatInsufficientCashError("2k", 0, 0, 0, false, false, false)
	if !strings.Contains(msg2kUnknown, "2K") || !strings.Contains(msg2kUnknown, "切回 1K") {
		t.Fatalf("unexpected 2k unknown-quota message: %q", msg2kUnknown)
	}
	msg1kCap := jobs.FormatInsufficientCashError("1k", 5, 0, 0, true, true, true)
	if !strings.Contains(msg1kCap, "24 小时上限") {
		t.Fatalf("unexpected 1k daily-cap message: %q", msg1kCap)
	}
}
