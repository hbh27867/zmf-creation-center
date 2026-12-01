package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func TestV2RoutesRequireAuthentication(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()

	for _, target := range []string{
		"/api/zmf/series",
		"/api/zmf/h3/clips/missing",
		"/api/zmf/nightrun/plans/missing",
		"/api/zmf/publish",
	} {
		rr := doReq(t, handler, "", http.MethodGet, target, nil)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("%s: expected 403 without token, got %d: %s", target, rr.Code, rr.Body.String())
		}
	}
}

func TestV2CandidateRegistrationRequiresProductionEvidence(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	created := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series", map[string]any{
		"id": "series-candidate", "name": "候选来源测试", "brief": "验证图片证据与槽位绑定",
		"style_id": "FA-001", "color_id": "C-15", "lamp_id": "T-01", "scene_families": []string{"室内书斋"},
		"costume_rule": "保持同一服饰", "ref_image_path": "references/FA-001.png",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create series failed: %d %s", created.Code, created.Body.String())
	}
	var createdSeries struct {
		Series zmfseries.Series `json:"series"`
		Slots  []struct {
			ID     string `json:"id"`
			SlotNo int    `json:"slot_no"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdSeries); err != nil {
		t.Fatal(err)
	}
	seriesID := createdSeries.Series.ID
	slotID := createdSeries.Slots[0].ID
	for _, item := range []struct{ runID, imageID string }{{"run-candidate", "image-candidate"}, {"run-experiment", "image-experiment"}} {
		if err := srv.DB.InsertRun(&store.Run{ID: item.runID, Status: "done"}, []store.Image{{ID: item.imageID, Status: "done"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, spec := range []store.ZMFSpecV2{
		{ZMFSpec: store.ZMFSpec{TaskID: "task-candidate", RunID: "run-candidate", SemanticSignature: "candidate-source-production", Verdict: "backup"}, SeriesID: stringPointer(seriesID), SlotID: stringPointer(slotID), Scope: "production"},
		{ZMFSpec: store.ZMFSpec{TaskID: "task-experiment", RunID: "run-experiment", SemanticSignature: "candidate-source-experiment", Verdict: "backup"}, SeriesID: stringPointer(seriesID), SlotID: stringPointer(slotID), Scope: "experiment", Imported: true, BatchID: "20261129"},
	} {
		if err := srv.DB.PutZMFSpecV2(spec); err != nil {
			t.Fatal(err)
		}
		if err := srv.DB.PutZMFEvidenceV2(store.ZMFEvidenceV2{ZMFEvidence: store.ZMFEvidence{TaskID: spec.TaskID, ImageID: "image-" + strings.TrimPrefix(spec.TaskID, "task-"), Pass: "acceptance_test"}}); err != nil {
			t.Fatal(err)
		}
	}
	registered := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/slots/"+slotID+"/candidates", map[string]any{"image_id": "image-candidate"})
	if registered.Code != http.StatusCreated {
		t.Fatalf("register candidate failed: %d %s", registered.Code, registered.Body.String())
	}
	var registeredBody struct {
		Candidate zmfseries.SlotCandidate `json:"candidate"`
	}
	if err := json.Unmarshal(registered.Body.Bytes(), &registeredBody); err != nil {
		t.Fatal(err)
	}
	if registeredBody.Candidate.Verdict != "" || registeredBody.Candidate.TriagePass {
		t.Fatalf("registration must not invent a human verdict: %#v", registeredBody.Candidate)
	}
	triaged := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/review", map[string]any{
		"slot_id": slotID, "candidate_id": registeredBody.Candidate.ID, "triage_pass": true,
	})
	if triaged.Code != http.StatusOK {
		t.Fatalf("triage failed: %d %s", triaged.Code, triaged.Body.String())
	}
	for _, imageID := range []string{"image-experiment", "image-missing"} {
		rejected := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/slots/"+slotID+"/candidates", map[string]any{"image_id": imageID})
		if rejected.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: expected 422, got %d %s", imageID, rejected.Code, rejected.Body.String())
		}
	}
}

func TestV2H3SubmittingRecoveryAfterRestart(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()
	created := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series", map[string]any{
		"name": "崩溃恢复", "brief": "验证持久化提交状态", "style_id": "FA-001",
		"color_id": "C-15", "lamp_id": "T-01", "scene_families": []string{"室内书斋"},
		"costume_rule": "保持同一服饰", "ref_image_path": "references/FA-001.png",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create series failed: %d %s", created.Code, created.Body.String())
	}
	var body struct {
		Series zmfseries.Series `json:"series"`
		Slots  []struct {
			ID string `json:"id"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.InsertRun(&store.Run{ID: "recovery-run", Status: "done"}, []store.Image{{ID: "recovery-image", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	repo := store.NewH3Repository(srv.DB)
	if err := repo.Create(h3.Clip{
		ID: "recovery-clip", SeriesID: body.Series.ID, SlotID: body.Slots[0].ID,
		ImageID: "recovery-image", Orientation: h3.Landscape, Resolution: "768P",
		Duration: 4, Status: h3.StatusSubmitting, Verdict: h3.VerdictPending,
		VerdictReason: h3.ReasonNone, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := srv.startV2(context.Background()); err != nil {
		t.Fatal(err)
	}
	clip, err := repo.Get("recovery-clip")
	if err != nil || clip.Status != h3.StatusUnknown || clip.ErrorCode != "WORKER_CRASH" || clip.H3TaskID != "" {
		t.Fatalf("restart did not quarantine submitting clip: %+v, %v", clip, err)
	}
}

func stringPointer(value string) *string { return &value }

func passDimensions(keys []string) []map[string]string {
	out := make([]map[string]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, map[string]string{"key": key, "status": "pass"})
	}
	return out
}

func TestV2SeriesH3AndNightRunIntegration(t *testing.T) {
	srv, _ := setupTestServer(t, "")
	t.Cleanup(srv.CloseV2)
	handler := srv.Handler()

	boot := doReq(t, handler, srv.Token, http.MethodGet, "/api/boot", nil)
	if boot.Code != http.StatusOK {
		t.Fatalf("boot failed: %d %s", boot.Code, boot.Body.String())
	}
	var bootBody struct {
		V2 struct {
			Enabled bool   `json:"enabled"`
			Mock    bool   `json:"mock"`
			H3Mode  string `json:"h3Mode"`
		} `json:"v2"`
	}
	if err := json.Unmarshal(boot.Body.Bytes(), &bootBody); err != nil {
		t.Fatal(err)
	}
	if !bootBody.V2.Enabled || bootBody.V2.Mock || bootBody.V2.H3Mode != "mock" {
		t.Fatalf("unexpected v2 capability declaration: %+v", bootBody.V2)
	}

	created := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series", map[string]any{
		"id": "series-integration", "name": "集成测试系列", "brief": "用于验证共享后端路由",
		"style_id": "FA-001", "color_id": "C-15", "lamp_id": "T-01",
		"scene_families": []string{"室内书斋"}, "costume_rule": "保持同一服饰", "ref_image_path": "references/FA-001.png",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create series failed: %d %s", created.Code, created.Body.String())
	}
	var seriesBody struct {
		Series struct {
			ID string `json:"id"`
		} `json:"series"`
		Slots []struct {
			ID     string `json:"id"`
			SlotNo int    `json:"slot_no"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &seriesBody); err != nil {
		t.Fatal(err)
	}
	seriesID := seriesBody.Series.ID
	slotID := seriesBody.Slots[0].ID
	if seriesID == "" || slotID == "" || len(seriesBody.Slots) != 15 {
		t.Fatalf("unexpected series response: %+v", seriesBody)
	}
	published := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/publish", map[string]any{
		"series_id": seriesID, "platform": "xiaohongshu", "published_at": "2026-11-30T10:00:00Z",
		"video_path": "outputs/integration.mp4", "views": 12, "likes": 3,
	})
	if published.Code != http.StatusCreated {
		t.Fatalf("create local publish record failed: %d %s", published.Code, published.Body.String())
	}
	if got := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/publish", nil); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), seriesID) {
		t.Fatalf("list local publish records failed: %d %s", got.Code, got.Body.String())
	}
	if err := srv.DB.InsertRun(&store.Run{ID: "run-integration", Status: "done"}, []store.Image{{ID: "image-integration", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.InsertRun(&store.Run{ID: "run-integration-2", Status: "done"}, []store.Image{{ID: "image-integration-2", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ taskID, runID, imageID, signature string }{
		{"task-integration", "run-integration", "image-integration", "integration-source-production"},
		{"task-integration-2", "run-integration-2", "image-integration-2", "integration-source-production-2"},
	} {
		if err := srv.DB.PutZMFSpecV2(store.ZMFSpecV2{
			ZMFSpec:  store.ZMFSpec{TaskID: item.taskID, RunID: item.runID, SemanticSignature: item.signature, Verdict: "backup"},
			SeriesID: stringPointer(seriesID), SlotID: stringPointer(slotID), Scope: "production",
		}); err != nil {
			t.Fatal(err)
		}
		if err := srv.DB.PutZMFEvidenceV2(store.ZMFEvidenceV2{
			ZMFEvidence: store.ZMFEvidence{TaskID: item.taskID, ImageID: item.imageID, Pass: "acceptance_test"},
		}); err != nil {
			t.Fatal(err)
		}
	}

	register := func(imageID string) string {
		resp := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/slots/"+slotID+"/candidates", map[string]any{"image_id": imageID})
		if resp.Code != http.StatusCreated {
			t.Fatalf("register candidate %s failed: %d %s", imageID, resp.Code, resp.Body.String())
		}
		var body struct {
			Candidate struct {
				ID string `json:"id"`
			} `json:"candidate"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Candidate.ID
	}
	candidate1 := register("image-integration")

	review := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/review", map[string]any{
		"slot_id": slotID, "candidate_id": candidate1, "triage_pass": true, "verdict": "selected",
		"consistency": passDimensions([]string{"style", "dominant_color", "light_direction", "costume_color", "era_artifacts"}),
		"motion":      passDimensions([]string{"depth_separation", "motion_elements", "background_texture", "pose_motion", "edge_safety"}),
	})
	if review.Code != http.StatusOK {
		t.Fatalf("human review failed: %d %s", review.Code, review.Body.String())
	}
	assemble := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/series/"+seriesID+"/assemble", map[string]any{
		"action": "select", "slot_id": slotID, "candidate_id": candidate1,
	})
	if assemble.Code != http.StatusOK {
		t.Fatalf("assemble primary failed: %d %s", assemble.Code, assemble.Body.String())
	}

	// Reverse guard: a candidate that was never human-selected cannot open an H3 clip.
	candidate2 := register("image-integration-2")
	_ = candidate2
	rejected := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/h3/clips", map[string]any{
		"series_id": seriesID, "slot_id": slotID, "image_id": "image-integration-2",
		"image_url": "http://127.0.0.1:1/second-frame.png", "orientation": h3.Landscape, "resolution": "768P", "duration": 4,
		"prompt_fields": map[string]any{
			"first_frame_anchor": "fixed first frame", "subject_lock": "same character", "visual_system": "paper study",
			"motion_arc": "continuous local motion", "camera_motion": "locked camera", "negative_constraints": "no new subjects",
			"overall_soundscape": "quiet room tone", "non_diegetic_music": "soft sustained music",
		},
	})
	if rejected.Code != http.StatusUnprocessableEntity || !strings.Contains(rejected.Body.String(), "h3_primary_required") {
		t.Fatalf("unselected candidate must be rejected by h3 gate: %d %s", rejected.Code, rejected.Body.String())
	}

	clip := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/h3/clips", map[string]any{
		"id": "clip-integration", "series_id": seriesID, "slot_id": slotID, "image_id": "image-integration", "confirm": true,
		"image_url": "http://127.0.0.1:1/first-frame.png", "orientation": h3.Landscape, "resolution": "768P", "duration": 4,
		"prompt_fields": map[string]any{
			"first_frame_anchor": "fixed first frame", "subject_lock": "same character", "visual_system": "paper study",
			"motion_arc": "continuous local motion", "camera_motion": "locked camera", "negative_constraints": "no new subjects",
			"overall_soundscape": "quiet room tone", "non_diegetic_music": "soft sustained music",
		},
	})
	if clip.Code != http.StatusCreated {
		t.Fatalf("create mock clip failed: %d %s", clip.Code, clip.Body.String())
	}
	var clipBody h3.Clip
	if err := json.Unmarshal(clip.Body.Bytes(), &clipBody); err != nil {
		t.Fatal(err)
	}
	if clipBody.Status != h3.StatusSubmitted || clipBody.H3TaskID == "" || clipBody.Verdict != h3.VerdictPending {
		t.Fatalf("unexpected mock clip response: %+v", clipBody)
	}
	if got := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/h3/clips/clip-integration", nil); got.Code != http.StatusOK {
		t.Fatalf("get mock clip failed: %d %s", got.Code, got.Body.String())
	}

	plan := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/nightrun/plans", map[string]any{
		"id": "plan-integration", "budget": 1, "workflow_sha256": strings.Repeat("a", 64),
		"items": []map[string]any{{
			"id": "item-integration", "series_id": seriesID, "slot_id": slotID,
			"decision_id": "decision-integration", "quota": 1, "seed": 42, "spec_hash": strings.Repeat("b", 64),
			"generate_request": map[string]any{"mode": "single", "items": []map[string]any{{"theme": "书斋窗边"}}, "seed": 42},
		}},
	})
	if plan.Code != http.StatusCreated {
		t.Fatalf("create night plan failed: %d %s", plan.Code, plan.Body.String())
	}
	frozen := doReq(t, handler, srv.Token, http.MethodPost, "/api/zmf/nightrun/plans/plan-integration/freeze", nil)
	if frozen.Code != http.StatusOK || !strings.Contains(frozen.Body.String(), `"status":"frozen"`) {
		t.Fatalf("freeze night plan failed: %d %s", frozen.Code, frozen.Body.String())
	}
	events := doReq(t, handler, srv.Token, http.MethodGet, "/api/zmf/nightrun/plans/plan-integration/events", nil)
	if events.Code != http.StatusOK || !strings.Contains(events.Body.String(), `"stage":"freeze"`) {
		t.Fatalf("night plan events failed: %d %s", events.Code, events.Body.String())
	}
}
