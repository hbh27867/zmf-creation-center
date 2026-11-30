package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// ZMFCompareAPI owns local-only comparison, annotations and node planning. It
// has no job queue, provider client or night-run service dependency: probe
// results are explicitly mock output and writing a plan never starts a run.
type ZMFCompareAPI struct {
	DB        *store.DB
	Repo      zmfseries.Repository
	Hub       *catalog.Hub
	ModelHash string
	// Resolve supplies the active catalog and model hash per request, so a
	// catalog imported after startup is picked up without a restart.
	Resolve    func() (*catalog.Hub, string, error)
	Now        func() time.Time
	DraftStore interface {
		CreateReviewDoc(context.Context, *store.Doc) error
		GetDoc(kind, id string) (store.Doc, error)
	}
}

func NewZMFCompareAPI(db *store.DB, repo zmfseries.Repository, hub *catalog.Hub, modelHash string) *ZMFCompareAPI {
	return &ZMFCompareAPI{DB: db, Repo: repo, Hub: hub, ModelHash: modelHash, Now: time.Now, DraftStore: db}
}

func (a *ZMFCompareAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/zmf/compare", a.handleCompare)
	mux.HandleFunc("GET /api/zmf/review/timeline", a.handleTimeline)
	mux.HandleFunc("GET /api/zmf/review/annotations", a.handleAnnotations)
	mux.HandleFunc("PUT /api/zmf/review/annotations", a.handleAnnotations)
	mux.HandleFunc("POST /api/zmf/nodes/preview", a.handleNodePreview)
	mux.HandleFunc("POST /api/zmf/nodes/plan", a.handleNodePlan)
	mux.HandleFunc("GET /api/zmf/nodes/plan", a.handleNodePlanGet)
}

func (a *ZMFCompareAPI) handleCompare(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Spec     map[string]any `json:"spec"`
		StyleIDs []string       `json:"style_ids"`
	}
	if err := decodeCompare(r, &input); err != nil {
		a.writeError(w, err)
		return
	}
	hub, modelHash := a.Hub, a.ModelHash
	if a.Resolve != nil {
		var err error
		if hub, modelHash, err = a.Resolve(); err != nil {
			a.writeError(w, err)
			return
		}
	}
	if hub == nil {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "catalog_required", "spec", "尚未配置编译目录"))
		return
	}
	results, err := zmfseries.CompareStyleIDs(input.Spec, input.StyleIDs, func(candidate map[string]any) (spec.Result, error) {
		return spec.Compile(candidate, hub, modelHash, "", true)
	})
	if err != nil {
		a.writeError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(results))
	for _, result := range results {
		items = append(items, map[string]any{
			"style_id": result.Spec["style_id"], "compiled": result,
			"scope": "probe", "status": "mock", "image": "", "provider_called": false,
		})
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"items": items, "scope": "probe", "mock_only": true, "generated": false})
}

func (a *ZMFCompareAPI) handleTimeline(w http.ResponseWriter, r *http.Request) {
	if err := a.ensureAnnotations(r.Context()); err != nil {
		a.writeError(w, err)
		return
	}
	seriesID := strings.TrimSpace(r.URL.Query().Get("series_id"))
	slotID := strings.TrimSpace(r.URL.Query().Get("slot_id"))
	if seriesID == "" || slotID == "" {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "invalid_query", "slot_id", "series_id 与 slot_id 必填"))
		return
	}
	runs, err := a.DB.ReviewTimeline(r.Context(), seriesID, slotID, strings.TrimSpace(r.URL.Query().Get("spec_hash")))
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"runs": zmfseries.Timeline(runs), "series_id": seriesID, "slot_id": slotID})
}

func (a *ZMFCompareAPI) handleAnnotations(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if err := a.ensureAnnotations(r.Context()); err != nil {
			a.writeError(w, err)
			return
		}
		candidateID := strings.TrimSpace(r.URL.Query().Get("candidate_id"))
		candidate, err := a.Repo.GetCandidate(r.Context(), candidateID)
		if err != nil {
			a.writeError(w, err)
			return
		}
		taskID, pass, _, _, err := a.DB.CandidateAnnotationTarget(r.Context(), candidate.SlotID, candidate.ImageID)
		if err != nil {
			a.writeError(w, annotationTargetError(err))
			return
		}
		previous, err := a.DB.ReviewAnnotations(r.Context(), taskID, pass)
		if err != nil {
			a.writeError(w, err)
			return
		}
		rows, err := zmfseries.DecodeAnnotations(previous)
		if err != nil {
			a.writeError(w, err)
			return
		}
		a.writeJSON(w, http.StatusOK, map[string]any{"annotations_json": previous, "annotations": rows, "provider_called": false})
		return
	}
	var input struct {
		CandidateID string                 `json:"candidate_id"`
		Previous    string                 `json:"previous"`
		Annotations []zmfseries.Annotation `json:"annotations"`
	}
	if err := decodeCompare(r, &input); err != nil {
		a.writeError(w, err)
		return
	}
	if err := a.ensureAnnotations(r.Context()); err != nil {
		a.writeError(w, err)
		return
	}
	candidate, err := a.Repo.GetCandidate(r.Context(), strings.TrimSpace(input.CandidateID))
	if err != nil {
		a.writeError(w, err)
		return
	}
	if !candidate.TriagePass {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "triage_required", "candidate_id", "仅已快筛通过的候选可批注"))
		return
	}
	taskID, pass, _, _, err := a.DB.CandidateAnnotationTarget(r.Context(), candidate.SlotID, candidate.ImageID)
	if err != nil {
		a.writeError(w, annotationTargetError(err))
		return
	}
	if _, _, _, err := a.DB.AnnotationTarget(r.Context(), taskID, candidate.ImageID); err != nil {
		a.writeError(w, annotationTargetError(err))
		return
	}
	previous, err := a.DB.ReviewAnnotations(r.Context(), taskID, pass)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if _, err := zmfseries.DecodeAnnotations(previous); err != nil {
		a.writeError(w, err)
		return
	}
	if input.Previous != previous {
		a.writeError(w, zmfseries.CompareReject(http.StatusConflict, "annotation_conflict", "previous", "批注已被其他窗口修改，请刷新后重试"))
		return
	}
	rows, err := zmfseries.ValidateAnnotations(input.Annotations)
	if err != nil {
		a.writeError(w, err)
		return
	}
	raw, err := a.DB.SaveReviewAnnotations(r.Context(), taskID, pass, previous, rows)
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"annotations_json": raw, "annotations": rows, "provider_called": false})
}

func annotationTargetError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return zmfseries.CompareReject(http.StatusUnprocessableEntity, "mapping_missing", "candidate_id", "该图尚无可验证映射")
	}
	if errors.Is(err, store.ErrConflict) {
		return zmfseries.CompareReject(http.StatusConflict, "image_changed", "candidate_id", "文件已改动或不可读，禁止批注")
	}
	return err
}

func (a *ZMFCompareAPI) ensureAnnotations(ctx context.Context) error {
	return a.DB.EnsureReviewAnnotations(ctx)
}

func (a *ZMFCompareAPI) handleNodePreview(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Graph zmfseries.NodeGraph `json:"graph_json"`
		Specs []map[string]any    `json:"specs"`
	}
	if err := decodeCompare(r, &input); err != nil {
		a.writeError(w, err)
		return
	}
	preview, err := zmfseries.PreviewGraph(input.Graph, input.Specs)
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"preview": preview, "started": false})
}

func (a *ZMFCompareAPI) handleNodePlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Graph    zmfseries.NodeGraph `json:"graph_json"`
		Specs    []map[string]any    `json:"specs"`
		SeriesID string              `json:"series_id"`
	}
	if err := decodeCompare(r, &input); err != nil {
		a.writeError(w, err)
		return
	}
	preview, err := zmfseries.PreviewGraph(input.Graph, input.Specs)
	if err != nil {
		a.writeError(w, err)
		return
	}
	hasCompile, hasNightrun := false, false
	for _, node := range input.Graph.Nodes {
		hasCompile = hasCompile || node.Type == zmfseries.NodeCompile
		hasNightrun = hasNightrun || node.Type == zmfseries.NodeNightrun
	}
	if !hasCompile || !hasNightrun {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "plan_incomplete", "graph_json", "计划必须包含编译预览与夜跑计划节点"))
		return
	}
	if strings.TrimSpace(input.SeriesID) == "" {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "series_required", "series_id", "series_id 必填"))
		return
	}
	if preview.SpecCount == 0 || preview.UniqueCount == 0 || preview.Quota <= 0 || preview.OutputCount > zmfseries.HardBudgetLimit {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "invalid_plan_quota", "preview", "必须有非空 Spec、正配额且输出不超过 360"))
		return
	}
	if _, err := a.Repo.GetSeries(r.Context(), input.SeriesID); err != nil {
		a.writeError(w, err)
		return
	}
	kind := "zmf_node_quota_draft"
	id := "unfrozen:" + input.SeriesID
	if _, err := a.DraftStore.GetDoc(kind, id); err == nil {
		a.writeError(w, zmfseries.CompareReject(http.StatusConflict, "draft_exists", "series_id", "该系列已有未冻结配额单草稿，请先人工处理"))
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		a.writeError(w, err)
		return
	}
	if a.Now == nil {
		a.Now = time.Now
	}
	now := a.Now().UTC()
	raw, _ := json.Marshal(map[string]any{
		"id": id, "series_id": input.SeriesID, "status": "planned", "frozen": false,
		"created_at": now, "preview": preview, "graph_json": input.Graph, "specs": input.Specs,
	})
	if err := a.DraftStore.CreateReviewDoc(r.Context(), &store.Doc{Kind: kind, ID: id, Name: "未冻结配额单草稿", Data: raw}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "constraint") {
			a.writeError(w, zmfseries.CompareReject(http.StatusConflict, "draft_exists", "series_id", "该系列已有未冻结配额单草稿，请先人工处理"))
			return
		}
		a.writeError(w, err)
		return
	}
	a.writeJSON(w, http.StatusCreated, map[string]any{"draft": json.RawMessage(raw), "frozen": false, "started": false})
}

func (a *ZMFCompareAPI) handleNodePlanGet(w http.ResponseWriter, r *http.Request) {
	seriesID := strings.TrimSpace(r.URL.Query().Get("series_id"))
	if seriesID == "" {
		a.writeError(w, zmfseries.CompareReject(http.StatusUnprocessableEntity, "series_required", "series_id", "series_id 必填"))
		return
	}
	doc, err := a.DraftStore.GetDoc("zmf_node_quota_draft", "unfrozen:"+seriesID)
	if errors.Is(err, store.ErrNotFound) {
		a.writeJSON(w, http.StatusOK, map[string]any{"draft": nil, "frozen": false, "started": false})
		return
	}
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"draft": json.RawMessage(doc.Data), "frozen": false, "started": false})
}

// decodeCompare keeps the domain's structured 422 (for example a rejected
// free-text graph key) instead of flattening it into a generic 400.
func decodeCompare(r *http.Request, target any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return zmfseries.CompareReject(http.StatusBadRequest, "invalid_json", "body", "读取请求失败")
	}
	if err := json.Unmarshal(body, target); err != nil {
		var compareErr *zmfseries.CompareHTTPError
		if errors.As(err, &compareErr) {
			return compareErr
		}
		return zmfseries.CompareReject(http.StatusUnprocessableEntity, "invalid_json", "body", "请求格式错误："+err.Error())
	}
	return nil
}

func (a *ZMFCompareAPI) writeError(w http.ResponseWriter, err error) {
	var compareErr *zmfseries.CompareHTTPError
	if errors.As(err, &compareErr) {
		a.writeJSON(w, compareErr.Status, map[string]any{"error": compareErr.Msg, "code": compareErr.Code, "field": compareErr.Field})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		a.writeJSON(w, http.StatusNotFound, map[string]any{"error": "资源不存在", "code": "not_found"})
		return
	}
	if errors.Is(err, store.ErrConflict) {
		a.writeJSON(w, http.StatusConflict, map[string]any{"error": "状态冲突，请刷新后重试", "code": "conflict"})
		return
	}
	var domainErr *zmfseries.Error
	if errors.As(err, &domainErr) {
		status := domainErr.Status
		if status == 0 {
			status = http.StatusUnprocessableEntity
		}
		a.writeJSON(w, status, map[string]any{"error": domainErr.Message, "code": domainErr.Code, "field": domainErr.Field})
		return
	}
	a.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "本地创作辅助操作失败", "code": "INTERNAL"})
}

func (a *ZMFCompareAPI) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
