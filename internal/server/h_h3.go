package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// H3API is the standalone ZMF H3 HTTP layer. The integrator can register it on
// the existing authenticated ServeMux without changing routes.go or server.go.
type H3ReviewGate interface {
	H3Eligible(context.Context, string, string, string) error
}

type H3API struct {
	Service *h3.Service
	Gate    H3ReviewGate
	// RequireConfirm is enabled by the production wiring; standalone harnesses keep the legacy contract.
	RequireConfirm bool
}

func (a *H3API) WithReviewGate(gate H3ReviewGate) *H3API { a.Gate = gate; return a }

func (a *H3API) WithConfirmGate() *H3API { a.RequireConfirm = true; return a }

// NewH3API defaults to MockClient. It cannot make a paid request.
func NewH3API(repo h3.Repository, client h3.Client) *H3API {
	return &H3API{Service: h3.NewService(client, repo)}
}

// NewLiveH3API is an explicit paid-client opt-in. The key is read only from the
// existing provider:minimax keyring entry and is never returned to HTTP callers.
func NewLiveH3API(repo h3.Repository) (*H3API, error) {
	client, err := h3.NewHTTPClientFromKeyring()
	if err != nil {
		return nil, err
	}
	return NewH3API(repo, client), nil
}

func (a *H3API) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

func (a *H3API) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/zmf/h3/clips", a.createClip)
	mux.HandleFunc("GET /api/zmf/h3/clips/{id}", a.getClip)
	mux.HandleFunc("POST /api/zmf/h3/clips/{id}/refresh", a.refreshClip)
	mux.HandleFunc("POST /api/zmf/h3/clips/{id}/verdict", a.verdictClip)
	mux.HandleFunc("POST /api/zmf/series/{id}/cut-sheet", a.cutSheet)
}

type h3CreateRequest struct {
	ID          string          `json:"id,omitempty"`
	SeriesID    string          `json:"series_id"`
	SlotID      string          `json:"slot_id"`
	ImageID     string          `json:"image_id"`
	ImageURL    string          `json:"image_url"`
	Orientation h3.Orientation  `json:"orientation"`
	Resolution  string          `json:"resolution"`
	Duration    int             `json:"duration"`
	Prompt      h3.PromptFields `json:"prompt_fields"`
	RetryOf     string          `json:"retry_of,omitempty"`
	Confirm     bool            `json:"confirm,omitempty"`
}

type h3VerdictRequest struct {
	Verdict h3.Verdict       `json:"verdict"`
	Reason  h3.VerdictReason `json:"verdict_reason"`
}

func (a *H3API) service() (*h3.Service, error) {
	if a == nil || a.Service == nil {
		return nil, &h3.Error{Code: "not_configured", Message: "H3 service is not configured", HTTPStatus: http.StatusServiceUnavailable}
	}
	return a.Service, nil
}

func (a *H3API) createClip(w http.ResponseWriter, r *http.Request) {
	var body h3CreateRequest
	if err := decodeH3JSON(w, r, &body); err != nil && !errors.Is(err, errH3EmptyBody) {
		writeH3Error(w, err)
		return
	}
	service, err := a.service()
	if err != nil {
		writeH3Error(w, err)
		return
	}
	if a.Gate != nil {
		if err := a.Gate.H3Eligible(r.Context(), body.SeriesID, body.SlotID, body.ImageID); err != nil {
			status := 422
			code := "h3_review_required"
			var domain *zmfseries.Error
			if errors.As(err, &domain) {
				status, code = domain.Status, domain.Code
			}
			writeH3Error(w, &h3.Error{Code: code, Message: err.Error(), HTTPStatus: status})
			return
		}
	}
	if a.RequireConfirm && !body.Confirm {
		writeH3Error(w, &h3.Error{Code: "CONFIRM_REQUIRED", Message: "提交 H3 必须显式 confirm=true", HTTPStatus: http.StatusUnprocessableEntity})
		return
	}
	clip, err := service.Submit(r.Context(), h3.CreateClipInput{
		ID:          body.ID,
		SeriesID:    body.SeriesID,
		SlotID:      body.SlotID,
		ImageID:     body.ImageID,
		ImageURL:    body.ImageURL,
		Orientation: body.Orientation,
		Resolution:  body.Resolution,
		Duration:    body.Duration,
		Prompt:      body.Prompt,
		RetryOf:     body.RetryOf,
	})
	if err != nil {
		writeH3Error(w, err)
		return
	}
	writeH3JSON(w, http.StatusCreated, clip)
}

func (a *H3API) getClip(w http.ResponseWriter, r *http.Request) {
	service, err := a.service()
	if err != nil {
		writeH3Error(w, err)
		return
	}
	clip, err := service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeH3Error(w, err)
		return
	}
	writeH3JSON(w, http.StatusOK, clip)
}

func (a *H3API) refreshClip(w http.ResponseWriter, r *http.Request) {
	service, err := a.service()
	if err != nil {
		writeH3Error(w, err)
		return
	}
	clip, err := service.Refresh(r.Context(), r.PathValue("id"))
	if err != nil {
		writeH3Error(w, err)
		return
	}
	writeH3JSON(w, http.StatusOK, clip)
}

func (a *H3API) verdictClip(w http.ResponseWriter, r *http.Request) {
	var body h3VerdictRequest
	if err := decodeH3JSON(w, r, &body); err != nil {
		writeH3Error(w, err)
		return
	}
	service, err := a.service()
	if err != nil {
		writeH3Error(w, err)
		return
	}
	clip, err := service.SetVerdict(r.Context(), r.PathValue("id"), body.Verdict, body.Reason)
	if err != nil {
		writeH3Error(w, err)
		return
	}
	writeH3JSON(w, http.StatusOK, clip)
}

func (a *H3API) cutSheet(w http.ResponseWriter, r *http.Request) {
	service, err := a.service()
	if err != nil {
		writeH3Error(w, err)
		return
	}
	manifest, err := service.ExportCutSheet(r.Context(), r.PathValue("id"))
	if err != nil {
		writeH3Error(w, err)
		return
	}
	writeH3JSON(w, http.StatusOK, manifest)
}

// errH3EmptyBody lets the confirm gate report CONFIRM_REQUIRED instead of a
// decode error when a caller sends no body at all.
var errH3EmptyBody = errors.New("h3: empty request body")

func decodeH3JSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		invalid := &h3.Error{Code: "invalid_json", Message: "H3 request must be valid JSON with only contract fields", HTTPStatus: http.StatusUnprocessableEntity}
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: %w", errH3EmptyBody, invalid)
		}
		return invalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return &h3.Error{Code: "invalid_json", Message: "H3 request must contain one JSON object", HTTPStatus: http.StatusUnprocessableEntity}
	}
	return nil
}

func writeH3JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeH3Error(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "h3_internal_error"
	message := "H3 internal error"
	var typed *h3.Error
	switch {
	case errors.As(err, &typed):
		status, code, message = typed.HTTPStatus, typed.Code, typed.Message
	case errors.Is(err, h3.ErrNotFound):
		status, code, message = http.StatusNotFound, "clip_not_found", "clip not found"
	case errors.Is(err, h3.ErrRetryDisabled):
		status, code, message = http.StatusConflict, "retry_disabled", h3.ErrRetryDisabled.Error()
	case errors.Is(err, h3.ErrUnknown):
		status, code, message = http.StatusBadGateway, "submit_unknown", h3.ErrUnknown.Error()
	}
	if status < 400 {
		status = http.StatusBadGateway
	}
	if strings.TrimSpace(message) == "" {
		message = "H3 request failed"
	}
	writeH3JSON(w, status, map[string]any{"error": message, "code": code})
}
