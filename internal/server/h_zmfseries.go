package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// SeriesAPI is a standalone HTTP adapter. It deliberately has no dependency on
// Server fields; the integrator only needs to register it on the existing mux.
type SeriesAPI struct {
	repo    zmfseries.Repository
	service *zmfseries.Service
}

func NewSeriesAPI(repo zmfseries.Repository) *SeriesAPI {
	return &SeriesAPI{repo: repo, service: zmfseries.NewService(repo)}
}

// Service exposes the domain service to other server-side integrations.
func (a *SeriesAPI) Service() *zmfseries.Service { return a.service }

// Register attaches the v2 series routes. The caller owns authentication and
// route registration; this method does not mutate Server or global state.
func (a *SeriesAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/zmf/series", a.wrap(a.listSeries))
	mux.HandleFunc("POST /api/zmf/series", a.wrap(a.createSeries))
	mux.HandleFunc("GET /api/zmf/series/{id}", a.wrap(a.getSeries))
	mux.HandleFunc("PATCH /api/zmf/series/{id}", a.wrap(a.updateSeries))
	mux.HandleFunc("GET /api/zmf/series/{id}/summary", a.wrap(a.seriesSummary))
	mux.HandleFunc("GET /api/zmf/series/{id}/quota", a.wrap(a.seriesQuota))
	mux.HandleFunc("PATCH /api/zmf/series/{id}/slots/{slotId}", a.wrap(a.updateSlot))
	mux.HandleFunc("GET /api/zmf/series/{id}/slots/{slotId}/candidates", a.wrap(a.listSlotCandidates))
	mux.HandleFunc("POST /api/zmf/series/{id}/slots/{slotId}/candidates", a.wrap(a.registerCandidate))
	mux.HandleFunc("GET /api/zmf/series/{id}/slots/{slotId}/spec", a.wrap(a.slotSpec))
	mux.HandleFunc("POST /api/zmf/series/{id}/review", a.wrap(a.review))
	mux.HandleFunc("POST /api/zmf/series/{id}/assemble", a.wrap(a.assemble))
	mux.HandleFunc("POST /api/zmf/series/{id}/variants/portrait", a.wrap(a.portraitVariants))
	mux.HandleFunc("GET /api/zmf/series/{id}/today", a.wrap(a.today))
	mux.HandleFunc("GET /api/zmf/today", a.wrap(a.today))
	mux.HandleFunc("GET /api/zmf/review/queue", a.wrap(a.reviewQueue))
	mux.HandleFunc("GET /api/zmf/review/reveal/{candidate_id}", a.wrap(a.revealCandidate))
	mux.HandleFunc("GET /api/zmf/review/summary", a.wrap(a.reviewSummary))
	mux.HandleFunc("GET /api/zmf/review/rerun-draft", a.wrap(a.rerunDraft))
	mux.HandleFunc("GET /api/zmf/review/sample", a.wrap(a.sampleRejected))
	mux.HandleFunc("POST /api/zmf/review/sample", a.wrap(a.saveSampleResults))
	mux.HandleFunc("POST /api/zmf/review/export", a.wrap(a.exportReview))

	mux.HandleFunc("GET /api/zmf/publish", a.wrap(a.listPublish))
	mux.HandleFunc("POST /api/zmf/publish", a.wrap(a.createPublish))
	mux.HandleFunc("GET /api/zmf/publish/{id}", a.wrap(a.getPublish))
	mux.HandleFunc("PATCH /api/zmf/publish/{id}", a.wrap(a.updatePublish))
	mux.HandleFunc("DELETE /api/zmf/publish/{id}", a.wrap(a.deletePublish))
}

// Handler returns an isolated mux useful for tests and embedding.
func (a *SeriesAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

type seriesResponse struct {
	status int
	body   any
}

type seriesHTTPError struct {
	Status  int
	Code    string
	Message string
	Extra   map[string]any
}

func (e *seriesHTTPError) Error() string { return e.Message }

func seriesBad(message string) error {
	return &seriesHTTPError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message}
}

func seriesDecode(r *http.Request, target any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil {
		return seriesBad("读取请求失败")
	}
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return seriesBad("请求格式错误：" + err.Error())
	}
	return nil
}

func seriesWriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if raw, ok := body.(json.RawMessage); ok {
		_, _ = w.Write(raw)
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

type seriesHandler func(http.ResponseWriter, *http.Request) (any, error)

func (a *SeriesAPI) wrap(next seriesHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := next(w, r)
		status := http.StatusOK
		if response, ok := body.(seriesResponse); ok {
			status, body = response.status, response.body
		}
		if err != nil {
			status, body = seriesErrorResponse(err)
		}
		seriesWriteJSON(w, status, body)
	}
}

func seriesErrorResponse(err error) (int, any) {
	var domainErr *zmfseries.Error
	if errors.As(err, &domainErr) {
		return domainErr.Status, map[string]any{"error": domainErr.Message, "code": domainErr.Code, "field": domainErr.Field}
	}
	var httpErr *seriesHTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Status, map[string]any{"error": httpErr.Message, "code": httpErr.Code, "extra": httpErr.Extra}
	}
	log.Printf("ZMF series request failed: %v", err)
	return http.StatusInternalServerError, map[string]any{"error": "系列服务内部错误"}
}

func (a *SeriesAPI) listSeries(w http.ResponseWriter, r *http.Request) (any, error) {
	items, err := a.service.ListSeries(r.Context())
	return map[string]any{"series": items}, err
}

func (a *SeriesAPI) createSeries(w http.ResponseWriter, r *http.Request) (any, error) {
	var input zmfseries.Series
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	series, slots, err := a.service.CreateSeries(r.Context(), input)
	if err != nil {
		return nil, err
	}
	return seriesResponse{status: http.StatusCreated, body: map[string]any{"series": series, "slots": slots}}, nil
}

func (a *SeriesAPI) getSeries(w http.ResponseWriter, r *http.Request) (any, error) {
	series, slots, err := a.service.GetSeries(r.Context(), r.PathValue("id"))
	return map[string]any{"series": series, "slots": slots}, err
}

func (a *SeriesAPI) updateSeries(w http.ResponseWriter, r *http.Request) (any, error) {
	var input zmfseries.Series
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	series, err := a.service.UpdateSeries(r.Context(), r.PathValue("id"), input)
	return map[string]any{"series": series}, err
}

func (a *SeriesAPI) updateSlot(w http.ResponseWriter, r *http.Request) (any, error) {
	var input zmfseries.SlotUpdate
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	slot, err := a.service.UpdateSlot(r.Context(), r.PathValue("id"), r.PathValue("slotId"), input)
	return map[string]any{"slot": slot}, err
}

func (a *SeriesAPI) listSlotCandidates(w http.ResponseWriter, r *http.Request) (any, error) {
	items, err := a.service.ListSlotCandidates(r.Context(), r.PathValue("id"), r.PathValue("slotId"))
	return map[string]any{"candidates": items}, err
}

func (a *SeriesAPI) registerCandidate(w http.ResponseWriter, r *http.Request) (any, error) {
	var input struct {
		ImageID string `json:"image_id"`
	}
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	candidate, err := a.service.RegisterCandidate(r.Context(), r.PathValue("id"), r.PathValue("slotId"), input.ImageID)
	if err != nil {
		return nil, err
	}
	return seriesResponse{status: http.StatusCreated, body: map[string]any{"candidate": candidate}}, nil
}

func (a *SeriesAPI) slotSpec(w http.ResponseWriter, r *http.Request) (any, error) {
	spec, err := a.service.GenerateSlotSpec(r.Context(), r.PathValue("id"), r.PathValue("slotId"))
	return map[string]any{"spec": spec, "orientation": "landscape"}, err
}

func (a *SeriesAPI) review(w http.ResponseWriter, r *http.Request) (any, error) {
	var envelope map[string]json.RawMessage
	if err := seriesDecode(r, &envelope); err != nil {
		return nil, err
	}
	var reviews []zmfseries.CandidateReview
	if raw, ok := envelope["candidates"]; ok {
		if err := json.Unmarshal(raw, &reviews); err != nil {
			return nil, seriesBad("candidates 必须是数组")
		}
	} else {
		var review zmfseries.CandidateReview
		raw, err := json.Marshal(envelope)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &review); err != nil {
			return nil, seriesBad("候选评审格式错误")
		}
		reviews = []zmfseries.CandidateReview{review}
	}
	candidates, err := a.service.ReviewCandidates(r.Context(), r.PathValue("id"), reviews)
	return map[string]any{"candidates": candidates}, err
}

type assembleRequest struct {
	Action      string `json:"action"`
	SlotID      string `json:"slot_id"`
	CandidateID string `json:"candidate_id"`
	OtherSlotID string `json:"other_slot_id"`
}

func (a *SeriesAPI) assemble(w http.ResponseWriter, r *http.Request) (any, error) {
	var input assembleRequest
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	seriesID := r.PathValue("id")
	switch strings.ToLower(strings.TrimSpace(input.Action)) {
	case "", "select", "primary":
		slot, warnings, err := a.service.SelectPrimary(r.Context(), seriesID, input.SlotID, input.CandidateID)
		return map[string]any{"slot": slot, "warnings": warnings}, err
	case "swap":
		slots, warnings, err := a.service.SwapSlots(r.Context(), seriesID, input.SlotID, input.OtherSlotID)
		return map[string]any{"slots": slots, "warnings": warnings}, err
	default:
		return nil, &zmfseries.Error{Status: http.StatusUnprocessableEntity, Code: "invalid_input", Message: "action 必须是 select 或 swap", Field: "action"}
	}
}

type portraitRequest struct {
	SourceSpecs map[string]map[string]any `json:"source_specs"`
}

func (a *SeriesAPI) portraitVariants(w http.ResponseWriter, r *http.Request) (any, error) {
	var input portraitRequest
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	result, err := a.service.CreatePortraitVariants(r.Context(), r.PathValue("id"), input.SourceSpecs)
	return result, err
}

func (a *SeriesAPI) seriesSummary(w http.ResponseWriter, r *http.Request) (any, error) {
	summary, err := a.service.SeriesSummary(r.Context(), r.PathValue("id"))
	return map[string]any{"summary": summary}, err
}

func (a *SeriesAPI) seriesQuota(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, _, err := a.service.GetSeries(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	plan, err := a.service.ComputeQuotaPlan(r.Context(), zmfseries.DefaultQuotaConfig())
	return map[string]any{"plan": plan}, err
}

func (a *SeriesAPI) today(w http.ResponseWriter, r *http.Request) (any, error) {
	summary, err := a.service.Today(r.Context())
	return map[string]any{"today": summary}, err
}

// blindReviewHiddenKeys are the derivation/identity fields withheld from a
// blind review response. The list follows the review contract: arm identity
// (recipe_id, catalog_mode, template_id, spec_hash, semantic_signature) and
// production provenance (batch_id, slot_id). Keys are stripped recursively so
// they cannot reappear inside nested candidate or slot objects.
var blindReviewHiddenKeys = map[string]struct{}{
	"recipe_id":          {},
	"catalog_mode":       {},
	"template_id":        {},
	"spec_hash":          {},
	"semantic_signature": {},
	"batch_id":           {},
	"slot_id":            {},
}

func stripBlindReviewKeys(node any) any {
	switch value := node.(type) {
	case map[string]any:
		for key := range value {
			if _, hidden := blindReviewHiddenKeys[key]; hidden {
				delete(value, key)
				continue
			}
			value[key] = stripBlindReviewKeys(value[key])
		}
	case []any:
		for i := range value {
			value[i] = stripBlindReviewKeys(value[i])
		}
	}
	return node
}

func (a *SeriesAPI) reviewQueue(w http.ResponseWriter, r *http.Request) (any, error) {
	queue, err := a.service.ReviewQueue(r.Context(), r.URL.Query().Get("series_id"), r.URL.Query().Get("cohort"))
	if err != nil {
		return nil, err
	}
	if blind := r.URL.Query().Get("blind"); blind == "true" || blind == "1" {
		raw, err := json.Marshal(queue)
		if err != nil {
			return nil, err
		}
		var body any
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, err
		}
		stripBlindReviewKeys(body)
		return body, nil
	}
	return queue, nil
}

func (a *SeriesAPI) revealCandidate(w http.ResponseWriter, r *http.Request) (any, error) {
	item, err := a.service.RevealCandidate(r.Context(), r.PathValue("candidate_id"))
	return item, err
}

func (a *SeriesAPI) reviewSummary(w http.ResponseWriter, r *http.Request) (any, error) {
	summary, err := a.service.ReviewSummary(r.Context(), r.URL.Query().Get("series_id"))
	return summary, err
}

func (a *SeriesAPI) rerunDraft(w http.ResponseWriter, r *http.Request) (any, error) {
	items, err := a.service.RerunDraft(r.Context(), r.URL.Query().Get("series_id"))
	return map[string]any{"items": items, "frozen": false, "started": false}, err
}

func (a *SeriesAPI) sampleRejected(w http.ResponseWriter, r *http.Request) (any, error) {
	items, report, err := a.service.SampleRejected(r.Context(), r.URL.Query().Get("batch_id"))
	return map[string]any{"samples": items, "report": report}, err
}

func (a *SeriesAPI) saveSampleResults(w http.ResponseWriter, r *http.Request) (any, error) {
	var input struct {
		BatchID string                   `json:"batch_id"`
		Results []zmfseries.SampleResult `json:"results"`
	}
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	report, err := a.service.SaveSampleResults(r.Context(), input.BatchID, input.Results)
	return report, err
}

func (a *SeriesAPI) exportReview(w http.ResponseWriter, r *http.Request) (any, error) {
	var input struct {
		BatchID string `json:"batch_id"`
	}
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	path, err := a.service.ExportReviewBatch(r.Context(), input.BatchID)
	return map[string]any{"path": path}, err
}

func (a *SeriesAPI) listPublish(w http.ResponseWriter, r *http.Request) (any, error) {
	items, err := a.service.ListPublish(r.Context(), r.URL.Query().Get("series_id"))
	if items == nil {
		items = []zmfseries.Publish{}
	}
	return map[string]any{"publish": items}, err
}

func (a *SeriesAPI) createPublish(w http.ResponseWriter, r *http.Request) (any, error) {
	var input zmfseries.Publish
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	publish, err := a.service.CreatePublish(r.Context(), input)
	if err != nil {
		return nil, err
	}
	return seriesResponse{status: http.StatusCreated, body: map[string]any{"publish": publish}}, nil
}

func (a *SeriesAPI) getPublish(w http.ResponseWriter, r *http.Request) (any, error) {
	publish, err := a.service.GetPublish(r.Context(), r.PathValue("id"))
	return map[string]any{"publish": publish}, err
}

func (a *SeriesAPI) updatePublish(w http.ResponseWriter, r *http.Request) (any, error) {
	var input zmfseries.Publish
	if err := seriesDecode(r, &input); err != nil {
		return nil, err
	}
	publish, err := a.service.UpdatePublish(r.Context(), r.PathValue("id"), input)
	return map[string]any{"publish": publish}, err
}

func (a *SeriesAPI) deletePublish(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.service.DeletePublish(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}
