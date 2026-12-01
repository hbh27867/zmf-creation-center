package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func contains(body, needle string) bool { return strings.Contains(body, needle) }

func createV2TestSeries(t *testing.T, srv *Server, handler http.Handler) (string, string) {
	t.Helper()
	created := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series", map[string]any{
		"name": "新接口测试", "brief": "验证 v2 只读与配额接口", "style_id": "FA-001", "color_id": "C-15",
		"lamp_id": "T-01", "scene_families": []string{"室内书斋"}, "costume_rule": "保持同一服饰",
		"ref_image_path": "references/FA-001.png",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create series failed: %d %s", created.Code, created.Body.String())
	}
	var body struct {
		Series zmfseries.Series `json:"series"`
		Slots  []struct {
			ID     string `json:"id"`
			SlotNo int    `json:"slot_no"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Series.ID, body.Slots[0].ID
}

// 4.1 catalog/{track}: active version 下返回 subject 轨卡片列表，字段齐全。
func TestZMFCatalogCardsListSubjectTrackActiveVersion(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	cards := []store.V3Card{
		{CardID: "SUBJ-001", Track: "subject", PayloadJSON: "{}", Status: "production", Origin: "derived", TransformVersion: "v3-test", SelectedN: 1, TotalN: 3},
		{CardID: "SUBJ-002", Track: "subject", PayloadJSON: "{}", Status: "production", Origin: "derived", TransformVersion: "v3-test", SelectedN: 2, TotalN: 4},
		{CardID: "LAMP-001", Track: "lamp", PayloadJSON: "{}", Status: "probe", Origin: "derived", TransformVersion: "v3-test"},
	}
	if err := srv.DB.ReplaceV3Catalog(cards, nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.SetCatalogActiveVersion("v3-test", "测试启用版本"); err != nil {
		t.Fatal(err)
	}

	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/catalog/subject", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
	}
	var body struct {
		Items []struct {
			CardID           string `json:"card_id"`
			Track            string `json:"track"`
			Status           string `json:"status"`
			TransformVersion string `json:"transform_version"`
			SelectedN        int    `json:"selected_n"`
			TotalN           int    `json:"total_n"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 2 || len(body.Items) != 2 {
		t.Fatalf("expected 2 subject cards, got total=%d items=%d body=%s", body.Total, len(body.Items), resp.Body.String())
	}
	for _, card := range body.Items {
		if card.Track != "subject" || card.TransformVersion != "v3-test" || card.CardID == "" || card.Status == "" {
			t.Fatalf("bad card: %#v", card)
		}
	}
}

// 4.1 catalog/{track}: 未知轨返回 404 unknown_v3_track。
func TestZMFCatalogCardsUnknownTrack404(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/catalog/not-a-track", nil)
	if resp.Code != http.StatusNotFound || !contains(resp.Body.String(), "unknown_v3_track") {
		t.Fatalf("expected 404 unknown_v3_track, got %d %s", resp.Code, resp.Body.String())
	}
}

// 5d active-version: 未启用时 GET 返回 version=null，available 聚合已存版本。
func TestZMFCatalogActiveVersionGetNullWhenUnset(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	cards := []store.V3Card{
		{CardID: "SUBJ-001", Track: "subject", PayloadJSON: "{}", Status: "production", Origin: "derived", TransformVersion: "v3-a"},
	}
	if err := srv.DB.ReplaceV3Catalog(cards, nil); err != nil {
		t.Fatal(err)
	}

	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/catalog/active-version", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
	}
	if !contains(resp.Body.String(), `"version":null`) {
		t.Fatalf("version should be null when unset: %s", resp.Body.String())
	}
	if !contains(resp.Body.String(), `"version":"v3-a"`) || !contains(resp.Body.String(), `"cards":1`) {
		t.Fatalf("available versions missing: %s", resp.Body.String())
	}
}

// 5d active-version: POST 不存在的版本返回 422。
func TestZMFCatalogActiveVersionPostRejectsUnknownVersion(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	resp := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/catalog/active-version", map[string]any{
		"version": "v3-missing", "reason": "启用不存在的版本",
	})
	if resp.Code != http.StatusUnprocessableEntity || !contains(resp.Body.String(), "active_version_not_found") {
		t.Fatalf("expected 422 active_version_not_found, got %d %s", resp.Code, resp.Body.String())
	}
}

// 4.2 plan summary: 只统计 human 批注 + krea2_refine；non-human / moss_base 混入后被排除。
func TestNightRunPlanSummaryAggregatesHumanRefineOnly(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	seriesID, slotID := createV2TestSeries(t, srv, handler)

	planResp := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/nightrun/plans", map[string]any{
		"items": []map[string]any{{
			"series_id": seriesID, "slot_id": slotID, "decision_id": "decision-summary",
			"spec_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", "quota": 1,
			"generate_request": map[string]any{"mode": "single", "items": []map[string]any{{"theme": "书斋窗边"}}, "seed": 42},
		}},
	})
	if planResp.Code != http.StatusCreated {
		t.Fatalf("create plan failed: %d %s", planResp.Code, planResp.Body.String())
	}
	var planBody struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(planResp.Body.Bytes(), &planBody); err != nil {
		t.Fatal(err)
	}

	repo := store.NewSeriesRepository(srv.DB)
	ctx := context.Background()
	type fixture struct {
		candidateID string
		imageID     string
		verdict     string
		reasons     []string
		pass        string
		human       bool
	}
	fixtures := []fixture{
		{"cand-a", "img-a", "selected", nil, "krea2_refine", true},
		{"cand-b", "img-b", "rejected", []string{"主体太小", "主体太小", "构图普通"}, "krea2_refine", true},
		// non-human: 无人工批注历史，应被排除。
		{"cand-c", "img-c", "rejected", []string{"背景抢主体"}, "krea2_refine", false},
		// moss_base: 人工批注但档位不是 krea2_refine，应被排除。
		{"cand-d", "img-d", "rejected", []string{"人物异常"}, "moss_base", true},
	}
	for _, fx := range fixtures {
		if err := srv.DB.InsertRun(&store.Run{ID: "run-" + fx.candidateID, Status: "done"}, []store.Image{{ID: fx.imageID, Status: "done"}}); err != nil {
			t.Fatal(err)
		}
		candidate := zmfseries.SlotCandidate{
			ID: fx.candidateID, SlotID: slotID, ImageID: fx.imageID, Verdict: fx.verdict,
			TriagePass: true, RejectReasons: fx.reasons, Scope: "production",
		}
		if err := repo.PutCandidate(ctx, &candidate); err != nil {
			t.Fatal(err)
		}
		if fx.human {
			if err := repo.AppendReview(ctx, zmfseries.ReviewHistory{
				ID: "rev-" + fx.candidateID, CandidateID: fx.candidateID, Action: "review", ReviewerType: "human_request",
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := srv.DB.PutZMFSpecV2(store.ZMFSpecV2{
			ZMFSpec:  store.ZMFSpec{TaskID: "task-" + fx.candidateID, RunID: "run-" + fx.candidateID, SemanticSignature: "summary-source-" + fx.candidateID, Verdict: "backup"},
			SeriesID: stringPointer(seriesID), SlotID: stringPointer(slotID), Scope: "production",
		}); err != nil {
			t.Fatal(err)
		}
		if err := srv.DB.PutZMFEvidenceV2(store.ZMFEvidenceV2{
			ZMFEvidence: store.ZMFEvidence{TaskID: "task-" + fx.candidateID, ImageID: fx.imageID, Pass: fx.pass},
		}); err != nil {
			t.Fatal(err)
		}
	}

	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/nightrun/plans/"+planBody.ID+"/summary", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("summary failed: %d %s", resp.Code, resp.Body.String())
	}
	var summary struct {
		Generated        int `json:"generated"`
		Reviewed         int `json:"reviewed"`
		Selected         int `json:"selected"`
		Backup           int `json:"backup"`
		Rejected         int `json:"rejected"`
		TopRejectReasons []struct {
			Reason string `json:"reason"`
			Count  int    `json:"count"`
		} `json:"top_reject_reasons"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Reviewed != 2 || summary.Selected != 1 || summary.Backup != 0 || summary.Rejected != 1 {
		t.Fatalf("unexpected verdict counts: %s", resp.Body.String())
	}
	if len(summary.TopRejectReasons) != 2 || summary.TopRejectReasons[0].Reason != "主体太小" || summary.TopRejectReasons[0].Count != 2 {
		t.Fatalf("top reject reasons wrong: %s", resp.Body.String())
	}
}

// 4.2 plan summary: 计划不存在返回 404。
func TestNightRunPlanSummaryMissingPlan404(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/nightrun/plans/plan-missing/summary", nil)
	if resp.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d %s", resp.Code, resp.Body.String())
	}
}

// 4.3 quota PATCH: 正常写入配额覆盖并落审计行。
func TestQuotaSlotPatchWritesOverrideAndAudit(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	seriesID, _ := createV2TestSeries(t, srv, handler)

	resp := doReq(t, handler, srv.Token, http.MethodPatch, "/api/zmf/quota/"+seriesID+"/slots/1", map[string]any{
		"need": 3, "reason": "补足首镜候选数量",
	})
	if resp.Code != http.StatusOK {
		t.Fatalf("quota patch failed: %d %s", resp.Code, resp.Body.String())
	}
	var body struct {
		Need int `json:"need"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Need != 3 {
		t.Fatalf("expected need=3, got %d", body.Need)
	}

	var stored struct {
		Need int `json:"need"`
	}
	if err := srv.DB.GetKV("zmf_slot_quota:"+seriesID+":1", &stored); err != nil {
		t.Fatalf("quota override not persisted: %v", err)
	}
	if stored.Need != 3 {
		t.Fatalf("stored need=%d, want 3", stored.Need)
	}
	logs, err := srv.DB.V3StatusLogs("quota", seriesID+":1", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 || logs[0].ToStatus != "3" || logs[0].Actor != "human" {
		t.Fatalf("audit row missing: %#v", logs)
	}
}

// 4.3 quota PATCH: 计划冻结返回 409；reason 过短返回 422。
func TestQuotaSlotPatchRejectsFrozenAndShortReason(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()

	// 冻结计划：建计划后冻结，再改配额必须 409。
	frozenSeries, frozenSlot := createV2TestSeries(t, srv, handler)
	planResp := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/nightrun/plans", map[string]any{
		"items": []map[string]any{{
			"series_id": frozenSeries, "slot_id": frozenSlot, "decision_id": "decision-frozen",
			"spec_hash": "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210", "quota": 1,
			"generate_request": map[string]any{"mode": "single", "items": []map[string]any{{"theme": "书斋窗边"}}, "seed": 42},
		}},
	})
	if planResp.Code != http.StatusCreated {
		t.Fatalf("create plan failed: %d %s", planResp.Code, planResp.Body.String())
	}
	var planBody struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(planResp.Body.Bytes(), &planBody); err != nil {
		t.Fatal(err)
	}
	freezeResp := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/nightrun/plans/"+planBody.ID+"/freeze", nil)
	if freezeResp.Code != http.StatusOK {
		t.Fatalf("freeze failed: %d %s", freezeResp.Code, freezeResp.Body.String())
	}
	frozenResp := doReq(t, handler, srv.Token, http.MethodPatch, "/api/zmf/quota/"+frozenSeries+"/slots/1", map[string]any{
		"need": 2, "reason": "冻结后仍想加量",
	})
	if frozenResp.Code != http.StatusConflict || !contains(frozenResp.Body.String(), "plan_frozen") {
		t.Fatalf("expected 409 plan_frozen, got %d %s", frozenResp.Code, frozenResp.Body.String())
	}

	// reason 过短：422。
	shortSeries, _ := createV2TestSeries(t, srv, handler)
	shortResp := doReq(t, handler, srv.Token, http.MethodPatch, "/api/zmf/quota/"+shortSeries+"/slots/1", map[string]any{
		"need": 2, "reason": "短",
	})
	if shortResp.Code != http.StatusUnprocessableEntity || !contains(shortResp.Body.String(), "status_reason_required") {
		t.Fatalf("expected 422 status_reason_required, got %d %s", shortResp.Code, shortResp.Body.String())
	}
}

// 4.2 plan summary: 经真实审图接口写入一条 selected 判定后，summary 计入 reviewed=1、selected=1。
func TestNightRunPlanSummaryReviewViaRealEndpointSelectedCounts(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	seriesID, slotID := createV2TestSeries(t, srv, handler)

	if err := srv.DB.InsertRun(&store.Run{ID: "run-rev-e2e", Status: "done"}, []store.Image{{ID: "img-rev-e2e", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.PutZMFSpecV2(store.ZMFSpecV2{
		ZMFSpec:  store.ZMFSpec{TaskID: "task-rev-e2e", RunID: "run-rev-e2e", SemanticSignature: "rev-e2e-source", Verdict: "backup"},
		SeriesID: stringPointer(seriesID), SlotID: stringPointer(slotID), Scope: "production",
	}); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.PutZMFEvidenceV2(store.ZMFEvidenceV2{
		ZMFEvidence: store.ZMFEvidence{TaskID: "task-rev-e2e", ImageID: "img-rev-e2e", Pass: "krea2_refine"},
	}); err != nil {
		t.Fatal(err)
	}

	reg := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/slots/"+slotID+"/candidates", map[string]any{"image_id": "img-rev-e2e"})
	if reg.Code != http.StatusCreated {
		t.Fatalf("register candidate failed: %d %s", reg.Code, reg.Body.String())
	}
	var regBody struct {
		Candidate struct {
			ID string `json:"id"`
		} `json:"candidate"`
	}
	if err := json.Unmarshal(reg.Body.Bytes(), &regBody); err != nil {
		t.Fatal(err)
	}

	review := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/review", map[string]any{
		"slot_id": slotID, "candidate_id": regBody.Candidate.ID, "triage_pass": true, "verdict": "selected",
		"consistency": passDimensions([]string{"style", "dominant_color", "light_direction", "costume_color", "era_artifacts"}),
		"motion":      passDimensions([]string{"depth_separation", "motion_elements", "background_texture", "pose_motion", "edge_safety"}),
	})
	if review.Code != http.StatusOK {
		t.Fatalf("human review failed: %d %s", review.Code, review.Body.String())
	}

	planResp := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/nightrun/plans", map[string]any{
		"items": []map[string]any{{
			"series_id": seriesID, "slot_id": slotID, "decision_id": "decision-rev-e2e",
			"spec_hash": strings.Repeat("e", 64), "quota": 1,
			"generate_request": map[string]any{"mode": "single", "items": []map[string]any{{"theme": "书斋窗边"}}, "seed": 42},
		}},
	})
	if planResp.Code != http.StatusCreated {
		t.Fatalf("create plan failed: %d %s", planResp.Code, planResp.Body.String())
	}
	var planBody struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(planResp.Body.Bytes(), &planBody); err != nil {
		t.Fatal(err)
	}

	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/nightrun/plans/"+planBody.ID+"/summary", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("summary failed: %d %s", resp.Code, resp.Body.String())
	}
	var summary struct {
		Reviewed int `json:"reviewed"`
		Selected int `json:"selected"`
		Backup   int `json:"backup"`
		Rejected int `json:"rejected"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Reviewed != 1 || summary.Selected != 1 || summary.Backup != 0 || summary.Rejected != 0 {
		t.Fatalf("unexpected verdict counts: %s", resp.Body.String())
	}
}

// 4.3 quota: PATCH 覆盖写入后，GET 配额计划读取侧必须用上覆盖值并标记 override；其他格不变，总数重算。
func TestQuotaSlotPatchOverrideIsReadByQuotaPlan(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	seriesID, _ := createV2TestSeries(t, srv, handler)

	patch := doReq(t, handler, srv.Token, http.MethodPatch, "/api/zmf/quota/"+seriesID+"/slots/1", map[string]any{
		"need": 4, "reason": "补足首镜候选数量",
	})
	if patch.Code != http.StatusOK {
		t.Fatalf("quota patch failed: %d %s", patch.Code, patch.Body.String())
	}

	resp := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/series/"+seriesID+"/quota", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("quota plan failed: %d %s", resp.Code, resp.Body.String())
	}
	var body struct {
		Plan struct {
			TotalQuota int `json:"total_quota"`
			Items      []struct {
				SlotNo         int    `json:"slot_no"`
				Need           int    `json:"need"`
				Quota          int    `json:"quota"`
				Override       bool   `json:"override"`
				OverrideReason string `json:"override_reason"`
			} `json:"items"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Plan.Items) != 15 {
		t.Fatalf("expected 15 slots, got %d: %s", len(body.Plan.Items), resp.Body.String())
	}
	var slot1, slot2 *struct {
		SlotNo         int    `json:"slot_no"`
		Need           int    `json:"need"`
		Quota          int    `json:"quota"`
		Override       bool   `json:"override"`
		OverrideReason string `json:"override_reason"`
	}
	for i := range body.Plan.Items {
		switch body.Plan.Items[i].SlotNo {
		case 1:
			slot1 = &body.Plan.Items[i]
		case 2:
			slot2 = &body.Plan.Items[i]
		}
	}
	if slot1 == nil || slot2 == nil {
		t.Fatalf("slot 1/2 missing: %s", resp.Body.String())
	}
	if !slot1.Override || slot1.Need != 4 || slot1.Quota != 4 || slot1.OverrideReason == "" {
		t.Fatalf("slot 1 override not applied: %+v", *slot1)
	}
	if slot2.Override || slot2.Need != 0 || slot2.Quota != 5 {
		t.Fatalf("slot 2 unexpectedly overridden: %+v", *slot2)
	}
	// 14 格保持基准 5，覆盖格 4：总数 = 14*5 + 4 = 74。
	if body.Plan.TotalQuota != 74 {
		t.Fatalf("total quota = %d, want 74: %s", body.Plan.TotalQuota, resp.Body.String())
	}
}
