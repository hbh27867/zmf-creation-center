package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func openCompareFixture(t *testing.T) (*store.DB, *store.SeriesRepository, *ZMFCompareAPI) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "compare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	repo := store.NewSeriesRepository(db)
	api := NewZMFCompareAPI(db, repo, nil, "")
	return db, repo, api
}

func createCompareSeries(t *testing.T, repo *store.SeriesRepository) string {
	t.Helper()
	id := fmt.Sprintf("S-%d", time.Now().UnixNano())
	slots := make([]*zmfseries.ShotSlot, 15)
	for i := range slots {
		slots[i] = &zmfseries.ShotSlot{ID: fmt.Sprintf("%s-slot-%d", id, i+1), SeriesID: id, SlotNo: i + 1}
	}
	if err := repo.CreateSeries(context.Background(), &zmfseries.Series{ID: id, Name: id}, slots); err != nil {
		t.Fatal(err)
	}
	return id
}

func compareRequest(t *testing.T, api *ZMFCompareAPI, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	api.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

// seedAnnotatedCandidate creates the run → image → Spec → evidence → candidate
// chain (foreign keys are enforced) and returns the candidate ID and path.
func seedAnnotatedCandidate(t *testing.T, db *store.DB, repo *store.SeriesRepository, seriesID, taskID, imageID string, created time.Time) (candidateID, imagePath, sha string) {
	t.Helper()
	imagePath = filepath.Join(t.TempDir(), taskID+"-evidence.png")
	image := []byte("local test evidence " + taskID + ", not a generated image")
	if err := os.WriteFile(imagePath, image, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(image)
	sha = hex.EncodeToString(sum[:])
	if err := db.InsertRun(&store.Run{ID: "run-" + taskID, Status: "done"}, []store.Image{{ID: imageID, Idx: 0, Status: "done", Path: imagePath}}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFSpecV2(store.ZMFSpecV2{
		ZMFSpec:  store.ZMFSpec{TaskID: taskID, RunID: "run-" + taskID, Verdict: "rejected", RejectReason: "主体错误", SemanticSignature: "sig-" + taskID, CreatedAt: created.UTC().Format(time.RFC3339Nano)},
		SeriesID: &seriesID, SlotID: strPtr(seriesID + "-slot-1"), Scope: "probe",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutZMFEvidence(store.ZMFEvidence{TaskID: taskID, ImageID: imageID, Pass: "p1", Path: imagePath, SHA256: sha}); err != nil {
		t.Fatal(err)
	}
	candidateID = "candidate-" + taskID
	if err := repo.PutCandidate(context.Background(), &zmfseries.SlotCandidate{ID: candidateID, SlotID: seriesID + "-slot-1", ImageID: imageID, TriagePass: true}); err != nil {
		t.Fatal(err)
	}
	return candidateID, imagePath, sha
}

func TestCompareHandlerNeverFallsBackToGeneration(t *testing.T) {
	_, _, api := openCompareFixture(t)
	rec := compareRequest(t, api, http.MethodPost, "/api/zmf/compare", map[string]any{"spec": map[string]any{}, "style_ids": []string{"ZM-A", "ZM-B"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unexpected status: %d %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("provider_called")) {
		t.Fatal("rejected comparison attempted generation")
	}
}

func TestNodePlanCreatesOnlyOneUnfrozenDraft(t *testing.T) {
	_, repo, api := openCompareFixture(t)
	seriesID := createCompareSeries(t, repo)
	graph := map[string]any{
		"nodes": []any{
			map[string]any{"id": "c", "type": "compile", "params": map[string]any{"spec_ids": []any{"s1"}}},
			map[string]any{"id": "q", "type": "quota", "params": map[string]any{"quota": 2}},
			map[string]any{"id": "n", "type": "nightrun", "params": map[string]any{"series_id": seriesID}},
		},
		"edges": []any{map[string]any{"from": "q", "to": "c", "type": "flow"}, map[string]any{"from": "c", "to": "n", "type": "flow"}},
	}
	specs := []map[string]any{{"hero_subject": "subject", "hero_action": "walk", "hero_relation": "none", "visual_hook": "hook", "layout_id": "layout", "seed": 1}}
	body := map[string]any{"graph_json": graph, "specs": specs, "series_id": seriesID}
	rec := compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/plan", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("plan failed: %d %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Draft struct {
			ID     string `json:"id"`
			Frozen bool   `json:"frozen"`
		} `json:"draft"`
		Frozen  bool `json:"frozen"`
		Started bool `json:"started"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Frozen || response.Started || response.Draft.Frozen || response.Draft.ID != "unfrozen:"+seriesID {
		t.Fatalf("plan was frozen or started: %+v", response)
	}
	rec = compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/plan", body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate plan status = %d", rec.Code)
	}
	rec = compareRequest(t, api, http.MethodGet, "/api/zmf/nodes/plan?series_id="+seriesID, nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("unfrozen:"+seriesID)) {
		t.Fatalf("plan read failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = compareRequest(t, api, http.MethodGet, "/api/zmf/nodes/plan?series_id=S-unknown", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"draft":null`)) {
		t.Fatalf("missing draft must read as null, not 404: %d %s", rec.Code, rec.Body.String())
	}
}

func TestNodePlanRejectsNestedPrompt(t *testing.T) {
	_, _, api := openCompareFixture(t)
	rec := compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/preview", map[string]any{
		"graph_json": map[string]any{"nodes": []any{map[string]any{"id": "q", "type": "quota", "params": map[string]any{"quota": 1, "nested": []any{map[string]any{"meta_prompt": "free"}}}}}, "edges": []any{}},
	})
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte("free_text_forbidden")) {
		t.Fatalf("prompt graph accepted: %d %s", rec.Code, rec.Body.String())
	}
	// camelCase is free text too, and a malformed body stays a structured 422.
	rec = compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/preview", map[string]any{
		"graph_json": map[string]any{"nodes": []any{}, "edges": []any{}, "freeText": "x"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("camelCase free text accepted: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/api/zmf/nodes/preview", bytes.NewReader([]byte("{not json")))
	mux := http.NewServeMux()
	api.Register(mux)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed body status = %d %s", rec.Code, rec.Body.String())
	}
}

func TestNodePreviewReportsPerEdgeCounts(t *testing.T) {
	_, _, api := openCompareFixture(t)
	graph := map[string]any{
		"nodes": []any{
			map[string]any{"id": "r", "type": "recipe", "params": map[string]any{"series_id": "S"}},
			map[string]any{"id": "rot", "type": "rotation", "params": map[string]any{"subject_ids": []any{"hero", "peer", "hero"}}},
			map[string]any{"id": "q", "type": "quota", "params": map[string]any{"quota": 3}},
			map[string]any{"id": "c", "type": "compile", "params": map[string]any{"spec_ids": []any{"s1", "s2", "s3"}}},
			map[string]any{"id": "n", "type": "nightrun", "params": map[string]any{"series_id": "S"}},
		},
		"edges": []any{
			map[string]any{"from": "r", "to": "rot", "type": "flow"}, map[string]any{"from": "rot", "to": "q", "type": "flow"},
			map[string]any{"from": "q", "to": "c", "type": "flow"}, map[string]any{"from": "c", "to": "n", "type": "flow"},
		},
	}
	specs := []map[string]any{
		{"hero_subject": "a", "hero_action": "walk", "visual_hook": "hook", "layout_id": "l", "seed": 1},
		{"hero_subject": "a", "hero_action": "walk", "visual_hook": "hook", "layout_id": "l", "seed": 1},
		{"hero_subject": "b", "hero_action": "walk", "visual_hook": "hook", "layout_id": "l", "seed": 1},
	}
	rec := compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/preview", map[string]any{"graph_json": graph, "specs": specs})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview failed: %d %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Preview struct {
			zmfseries.GraphPreview
		} `json:"preview"`
		Started bool `json:"started"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	p := response.Preview.GraphPreview
	if response.Started || p.SpecCount != 3 || p.UniqueCount != 2 || p.DuplicateCount != 1 || p.Quota != 3 || p.OutputCount != 9 || p.UniqueOutputs != 6 {
		t.Fatalf("unexpected totals: %+v", p)
	}
	type edgeRow struct {
		From                       string
		SpecCount, Unique, Outputs int
		Materialized               bool
	}
	want := []edgeRow{{"r", 1, 1, 1, false}, {"rot", 2, 2, 2, false}, {"q", 2, 2, 6, false}, {"c", 3, 2, 9, true}}
	if len(p.Edges) != len(want) {
		t.Fatalf("edges = %+v", p.Edges)
	}
	for i, row := range p.Edges {
		if row.From != want[i].From || row.SpecCount != want[i].SpecCount || row.UniqueCount != want[i].Unique || row.OutputCount != want[i].Outputs || row.Materialized != want[i].Materialized {
			t.Fatalf("edge %d = %+v, want %+v", i, row, want[i])
		}
	}
}

func TestNodeGraphRejectsDuplicateEdgeAndLongIDs(t *testing.T) {
	_, _, api := openCompareFixture(t)
	graph := func() map[string]any {
		return map[string]any{
			"nodes": []any{
				map[string]any{"id": "r", "type": "recipe", "params": map[string]any{"series_id": "S"}},
				map[string]any{"id": "rot", "type": "rotation", "params": map[string]any{"subject_ids": []any{"a"}}},
			},
			"edges": []any{map[string]any{"from": "r", "to": "rot", "type": "flow"}},
		}
	}
	dup := graph()
	dup["edges"] = append(dup["edges"].([]any), map[string]any{"from": "r", "to": "rot", "type": "flow"})
	rec := compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/preview", map[string]any{"graph_json": dup})
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte("duplicate_edge")) {
		t.Fatalf("duplicate edge accepted: %d %s", rec.Code, rec.Body.String())
	}
	longID := graph()
	longID["nodes"].([]any)[1].(map[string]any)["params"] = map[string]any{"subject_ids": []any{"长"}}
	rec = compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/preview", map[string]any{"graph_json": longID})
	if rec.Code != http.StatusOK {
		t.Fatalf("short id rejected: %d %s", rec.Code, rec.Body.String())
	}
	sentence := graph()
	sentence["nodes"].([]any)[1].(map[string]any)["params"] = map[string]any{"subject_ids": []any{string(bytes.Repeat([]byte("雪"), 81))}}
	rec = compareRequest(t, api, http.MethodPost, "/api/zmf/nodes/preview", map[string]any{"graph_json": sentence})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("sentence-length id accepted: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAnnotationSaveCASAndImageSHAValidation(t *testing.T) {
	db, repo, api := openCompareFixture(t)
	seriesID := createCompareSeries(t, repo)
	candidateID, imagePath, _ := seedAnnotatedCandidate(t, db, repo, seriesID, "task", "image", time.Now())
	if err := db.EnsureReviewAnnotations(context.Background()); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"candidate_id": candidateID, "previous": "[]", "annotations": []map[string]any{{"id": "point", "x": 0.5, "y": 0.5, "reason": zmfseries.PlatformSafetyReason, "note": "仅批注"}}}
	rec := compareRequest(t, api, http.MethodPut, "/api/zmf/review/annotations", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("annotation save failed: %d %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		JSON           string `json:"annotations_json"`
		ProviderCalled bool   `json:"provider_called"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.ProviderCalled || saved.JSON == "[]" || saved.JSON == "" {
		t.Fatalf("annotation contract failed: %+v", saved)
	}
	rec = compareRequest(t, api, http.MethodGet, "/api/zmf/review/annotations?candidate_id="+candidateID, nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"annotations_json":"[{\"id\":\"point\"`)) {
		t.Fatalf("annotation read failed: %d %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("verdict")) {
		t.Fatalf("annotation read leaked verdict fields: %s", rec.Body.String())
	}
	spec, err := db.GetZMFSpec("task")
	if err != nil || spec.Verdict != "rejected" || spec.RejectReason != "主体错误" {
		t.Fatalf("annotation changed verdict: %+v %v", spec, err)
	}
	body["previous"] = "[]"
	if rec := compareRequest(t, api, http.MethodPut, "/api/zmf/review/annotations", body); rec.Code != http.StatusConflict {
		t.Fatalf("stale CAS accepted: %d", rec.Code)
	}
	if err := os.WriteFile(imagePath, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	body["previous"] = saved.JSON
	if rec := compareRequest(t, api, http.MethodPut, "/api/zmf/review/annotations", body); rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte("image_changed")) {
		t.Fatalf("changed image accepted: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAnnotationRejectsUntriagedAndUnmappedCandidates(t *testing.T) {
	db, repo, api := openCompareFixture(t)
	seriesID := createCompareSeries(t, repo)
	candidateID, _, _ := seedAnnotatedCandidate(t, db, repo, seriesID, "task", "image", time.Now())
	if err := db.InsertRun(&store.Run{ID: "run-untriaged", Status: "done"}, []store.Image{{ID: "image-untriaged", Status: "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.PutCandidate(context.Background(), &zmfseries.SlotCandidate{ID: "untriaged", SlotID: seriesID + "-slot-1", ImageID: "image-untriaged", TriagePass: false}); err != nil {
		t.Fatal(err)
	}
	annotations := []map[string]any{{"id": "p", "x": 0.1, "y": 0.2, "reason": "重复"}}
	rec := compareRequest(t, api, http.MethodPut, "/api/zmf/review/annotations", map[string]any{"candidate_id": "untriaged", "previous": "[]", "annotations": annotations})
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte("triage_required")) {
		t.Fatalf("untriaged candidate annotated: %d %s", rec.Code, rec.Body.String())
	}
	rec = compareRequest(t, api, http.MethodPut, "/api/zmf/review/annotations", map[string]any{"candidate_id": "missing", "previous": "[]", "annotations": annotations})
	if rec.Code == http.StatusOK {
		t.Fatalf("unknown candidate annotated: %d %s", rec.Code, rec.Body.String())
	}
	// Only the 16 reasons are accepted; a verdict can never ride along.
	body := map[string]any{"candidate_id": candidateID, "previous": "[]", "annotations": []map[string]any{{"id": "p", "x": 0.1, "y": 0.2, "reason": "自定义原因", "verdict": "selected", "reviewer_type": "human"}}}
	rec = compareRequest(t, api, http.MethodPut, "/api/zmf/review/annotations", body)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("free reason accepted: %d %s", rec.Code, rec.Body.String())
	}
	spec, _ := db.GetZMFSpec("task")
	if spec.Verdict != "rejected" {
		t.Fatalf("verdict smuggled through annotations: %+v", spec)
	}
}

func TestTimelineHandlerReturnsChronologicalReruns(t *testing.T) {
	db, repo, api := openCompareFixture(t)
	seriesID := createCompareSeries(t, repo)
	seedAnnotatedCandidate(t, db, repo, seriesID, "old", "image-old", time.Now().Add(-2*time.Hour))
	seedAnnotatedCandidate(t, db, repo, seriesID, "new", "image-new", time.Now())
	rec := compareRequest(t, api, http.MethodGet, fmt.Sprintf("/api/zmf/review/timeline?series_id=%s&slot_id=%s-slot-1", seriesID, seriesID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline failed: %d %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Runs []zmfseries.TimelineRun `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Runs) != 2 || response.Runs[0].TaskID != "old" || response.Runs[1].TaskID != "new" {
		t.Fatalf("timeline order = %+v", response.Runs)
	}
	if response.Runs[0].Verdict != "rejected" || response.Runs[0].Scope != "probe" || response.Runs[0].SHA256 == "" {
		t.Fatalf("timeline row = %+v", response.Runs[0])
	}
	rec = compareRequest(t, api, http.MethodGet, fmt.Sprintf("/api/zmf/review/timeline?series_id=%s&slot_id=%s-slot-1&spec_hash=sig-new", seriesID, seriesID), nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != http.StatusOK || len(response.Runs) != 1 || response.Runs[0].TaskID != "new" {
		t.Fatalf("spec_hash filter ignored: %d %v %+v", rec.Code, err, response.Runs)
	}
	rec = compareRequest(t, api, http.MethodGet, "/api/zmf/review/timeline?series_id="+seriesID, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing slot_id accepted: %d %s", rec.Code, rec.Body.String())
	}
}

func strPtr(value string) *string { return &value }
