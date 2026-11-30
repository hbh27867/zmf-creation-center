package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
)

func TestCommunityUnlockAndRefreshDisabledWithoutNetwork(t *testing.T) {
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
		{http.MethodGet, "/api/resources/community"},
		{http.MethodPost, "/api/resources/community/USR-S001/unlock"},
	} {
		rr := doReq(t, h, srv.Token, tc.method, tc.path, nil)
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"website_feature_disabled"`) {
			t.Fatalf("%s %s was not disabled: %d %s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}

	rrGen := doReq(t, h, srv.Token, http.MethodPost, "/api/generate", map[string]any{
		"modelRef": "site:seedream-4.5",
		"input":    map[string]any{"style": "USR-S001"},
	})
	if rrGen.Code != http.StatusBadRequest || !strings.Contains(rrGen.Body.String(), "停用网站生图模型") {
		t.Fatalf("site generation was not disabled: %d %s", rrGen.Code, rrGen.Body.String())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled community unlock made %d website calls", got)
	}
}

func TestFinalizeChatPlanPreservesProtectedStyleCodes(t *testing.T) {
	p := &resources.Pack{
		Styles: []resources.Style{
			{Number: "FA-013", NameZh: "官方默认画风"},
		},
	}
	resp := &chatPlanResponse{
		Common: chatPlanCommon{
			Style1:     "FX-S001",
			Style1Name: "本地限定画风",
			Mode:       "poster",
			Ratio:      "9:16",
		},
		Items: []chatPlanItem{
			{Index: 1, Title: "PPT接单海报", Subject: "PPT接单海报", Layout: "FX-L001"},
		},
	}
	sel := chatPlanSelected{
		Style1: "FX-S001",
		Layout: "FX-L001",
		Mode:   "poster",
		Ratio:  "9:16",
	}
	finalizeChatPlan(resp, p, sel, "ppt接单海报")
	if resp.Common.Style1 != "FX-S001" || resp.Common.Style1Name != "本地限定画风" {
		t.Fatalf("protected style selection was not preserved: %+v", resp.Common)
	}
	if len(resp.Items) != 1 || resp.Items[0].Layout != "FX-L001" {
		t.Fatalf("protected layout selection was not preserved: %+v", resp.Items)
	}
}
