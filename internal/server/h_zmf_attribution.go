package server

import (
	"encoding/json"
	"net/http"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

// ZMFAttributionAPI exposes the Z7 attribution report. It is read-only and
// derives everything from the local ledger; it never writes a verdict.
type ZMFAttributionAPI struct{ DB *store.DB }

func NewZMFAttributionAPI(db *store.DB) *ZMFAttributionAPI { return &ZMFAttributionAPI{DB: db} }

func (a *ZMFAttributionAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/zmf/attribution", a.handle)
}

func (a *ZMFAttributionAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

func (a *ZMFAttributionAPI) handle(w http.ResponseWriter, r *http.Request) {
	segments, err := a.DB.ZMFAttribution(r.Context())
	if err != nil {
		writeZMFAttributionJSON(w, http.StatusInternalServerError, map[string]any{"code": "INTERNAL", "error": "归因统计读取失败"})
		return
	}
	writeZMFAttributionJSON(w, http.StatusOK, map[string]any{"segments": attributionSegments(segments)})
}

// attributionSegments keeps an empty list empty rather than null so the UI can
// tell "no data" from "route missing".
func attributionSegments(segments []zmfseries.AttributionSegment) []zmfseries.AttributionSegment {
	if segments == nil {
		return []zmfseries.AttributionSegment{}
	}
	return segments
}

func writeZMFAttributionJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
