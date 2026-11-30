package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/skills"
)

func TestBuiltinHandrawSkillLocalAndRemoteUpdateDisabled(t *testing.T) {
	var websiteCalls atomic.Int32
	mockSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		websiteCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer mockSite.Close()

	srv, _ := setupTestServer(t, mockSite.URL)
	if err := srv.Skills.EnsureBuiltin(); err != nil {
		t.Fatalf("EnsureBuiltin: %v", err)
	}
	h := srv.Handler()

	rrList := doReq(t, h, srv.Token, http.MethodGet, "/api/skills", nil)
	if rrList.Code != http.StatusOK {
		t.Fatalf("GET /api/skills failed: %d %s", rrList.Code, rrList.Body.String())
	}
	var listResp struct {
		Items []skills.Skill `json:"items"`
	}
	if err := json.Unmarshal(rrList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode /api/skills: %v", err)
	}
	if len(listResp.Items) == 0 || listResp.Items[0].ID != skills.BuiltinHandrawSkillID || !listResp.Items[0].Builtin {
		t.Fatalf("expected builtin handraw-skill first, got %+v", listResp.Items)
	}

	if rr := doReq(t, h, srv.Token, http.MethodDelete, "/api/skills/"+skills.BuiltinHandrawSkillID, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting builtin skill, got %d %s", rr.Code, rr.Body.String())
	}

	for _, target := range []string{
		"/api/skills/check-updates",
		"/api/skills/" + skills.BuiltinHandrawSkillID + "/update",
	} {
		t.Run(target, func(t *testing.T) {
			requireWebsiteFeatureDisabled(t, doReq(t, h, srv.Token, http.MethodPost, target, nil))
		})
	}
	if got := websiteCalls.Load(); got != 0 {
		t.Fatalf("disabled skill updates made %d website requests", got)
	}
}
