package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

func insertControlSpec(t *testing.T, srv *Server, taskID, mode, verdict, reason string) {
	t.Helper()
	if err := srv.DB.InsertZMFTask(&store.Run{ID: "run-" + taskID, Mode: "zmf", Status: "done"}, []store.Image{},
		store.ZMFSpec{TaskID: taskID, RunID: "run-" + taskID, CatalogMode: mode, Verdict: verdict, RejectReason: reason}); err != nil {
		t.Fatal(err)
	}
}

func TestControlPlanRequiresHumanRecipeSelection(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	defer cancel()
	body := map[string]any{"series_id": "ST-SG-01", "reference_sha256": "ref-sha"}
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/zmf/control-plan", body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty control_recipe_ids status=%d want=422 body=%s", rr.Code, rr.Body.String())
	}
	var out struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Code != "control_recipe_ids_required" {
		t.Fatalf("code=%q want=control_recipe_ids_required", out.Code)
	}
}

func TestPreLabelResponseOmitsCatalogMode(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	defer cancel()
	insertControlSpec(t, srv, "task-blind", "v3", "", "")
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, "/api/zmf/tasks", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, forbidden := range []string{"catalog_mode", "catalogMode", "recipe_id", "recipeId", "template_id", "templateId"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("pre-label response leaks %q: %s", forbidden, body)
		}
	}
	var out struct {
		Items []struct {
			Spec map[string]any `json:"spec"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].Spec["taskId"] != "task-blind" {
		t.Fatalf("unexpected items: %s", body)
	}
}

func TestAttributionStatsKeepSeparateCatalogModeDenominators(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	defer cancel()
	insertControlSpec(t, srv, "task-l1", "legacy_recipe", "selected", "")
	insertControlSpec(t, srv, "task-l2", "legacy_recipe", "rejected", "重复")
	insertControlSpec(t, srv, "task-v1", "v3", "selected", "")
	insertControlSpec(t, srv, "task-v2", "v3", "selected", "")
	insertControlSpec(t, srv, "task-v3", "v3", "backup", "")
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, "/api/zmf/attribution/segments", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var out struct {
		Merged   bool `json:"merged"`
		Segments map[string]struct {
			Verdicts      map[string]int `json:"verdicts"`
			RejectReasons map[string]int `json:"reject_reasons"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Merged {
		t.Fatal("attribution must not merge denominators")
	}
	legacy := out.Segments["legacy_recipe|pre_template_hash"]
	v3 := out.Segments["v3|pre_template_hash"]
	if legacy.Verdicts["total"] != 2 || legacy.Verdicts["selected"] != 1 || legacy.Verdicts["rejected"] != 1 {
		t.Fatalf("legacy segment=%v", legacy.Verdicts)
	}
	if v3.Verdicts["total"] != 3 || v3.Verdicts["selected"] != 2 || v3.Verdicts["backup"] != 1 {
		t.Fatalf("v3 segment=%v", v3.Verdicts)
	}
	if legacy.RejectReasons["重复"] != 1 || len(v3.RejectReasons) != 0 {
		t.Fatalf("reject reasons legacy=%v v3=%v", legacy.RejectReasons, v3.RejectReasons)
	}
}

func TestStyleStatusRequiresReasonAndWritesSingleLog(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	defer cancel()
	if err := srv.DB.ReplaceV3Catalog([]store.V3Card{
		{CardID: "ZM-LOG", Track: "style", Status: "review_pending", Origin: "derived", TransformVersion: "v3-2", UpdatedAt: "now",
			PayloadJSON: `{"id":"ZM-LOG","generation_name":"L","traits":"笔触清楚","traits_before_clean":"笔触清楚","style_avoid":[],"curation_notes":[],"sources":["s1"]}`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.SetCatalogActiveVersion("v3-2", "测试激活"); err != nil {
		t.Fatal(err)
	}
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/zmf/styles/ZM-LOG/status",
		map[string]any{"status": "production", "confirmed": true})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing reason status=%d want=422 body=%s", rr.Code, rr.Body.String())
	}
	logs, err := srv.DB.V3StatusLogs("style", "ZM-LOG", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 0 {
		t.Fatalf("missing reason must not write a log, got %d", len(logs))
	}
	rr = doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/zmf/styles/ZM-LOG/status",
		map[string]any{"status": "production", "confirmed": true, "reason": "人工复核确认可用"})
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	logs, err = srv.DB.V3StatusLogs("style", "ZM-LOG", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].FromStatus != "review_pending" || logs[0].ToStatus != "production" || logs[0].Actor != "human" {
		t.Fatalf("unexpected logs: %+v", logs)
	}
}

func TestStyleReviewListsAttributedFirstAndRequiresConfirmation(t *testing.T) {
	srv, cancel := setupTestServer(t, "")
	defer cancel()
	if err := srv.DB.ReplaceV3Catalog([]store.V3Card{
		{CardID: "ZM-A", Track: "style", Status: "probe", Origin: "derived", TransformVersion: "t", UpdatedAt: "now",
			PayloadJSON: `{"id":"ZM-A","generation_name":"A","traits":"干净的笔触","traits_before_clean":"干净的笔触；不要人物","style_avoid":["不要人物"],"curation_notes":[],"sources":["s1","s2"]}`,
			SelectedN:   3, TotalN: 9},
		{CardID: "ZM-B", Track: "style", Status: "probe", Origin: "derived", TransformVersion: "t", UpdatedAt: "now",
			PayloadJSON: `{"id":"ZM-B","generation_name":"B","traits":"","traits_before_clean":"建筑骨架","style_avoid":[],"curation_notes":["建筑骨架"],"sources":["s1"]}`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.SetCatalogActiveVersion("t", "测试激活"); err != nil {
		t.Fatal(err)
	}
	rr := doReq(t, srv.Handler(), srv.Token, http.MethodGet, "/api/zmf/styles/review", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var out struct {
		Production int `json:"production"`
		Probe      int `json:"probe"`
		Items      []struct {
			ID       string   `json:"id"`
			Traits   string   `json:"traits_after"`
			Before   string   `json:"traits_before"`
			Avoid    []string `json:"style_avoid"`
			TotalN   int      `json:"total_n"`
			Blockers []string `json:"blockers"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Production != 0 || out.Probe != 2 || len(out.Items) != 2 {
		t.Fatalf("summary production=%d probe=%d items=%d", out.Production, out.Probe, len(out.Items))
	}
	if out.Items[0].ID != "ZM-A" || out.Items[0].TotalN != 9 || out.Items[0].Traits != "干净的笔触" || len(out.Items[0].Avoid) != 1 {
		t.Fatalf("attributed card must be first with before/after: %+v", out.Items[0])
	}
	if len(out.Items[1].Blockers) != 2 {
		t.Fatalf("ZM-B blockers=%v want 2 (empty traits + sources<2)", out.Items[1].Blockers)
	}
	rr = doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/zmf/styles/ZM-A/status", map[string]any{"status": "production"})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unconfirmed status change status=%d want=422", rr.Code)
	}
	rr = doReq(t, srv.Handler(), srv.Token, http.MethodPost, "/api/zmf/styles/ZM-A/status", map[string]any{"status": "production", "confirmed": true, "reason": "人工复核确认可用"})
	if rr.Code != http.StatusOK {
		t.Fatalf("confirmed status change status=%d body=%s", rr.Code, rr.Body.String())
	}
	card, err := srv.DB.V3Card("style", "ZM-A", "t")
	if err != nil || card.Status != "production" {
		t.Fatalf("card status=%+v err=%v", card, err)
	}
}
