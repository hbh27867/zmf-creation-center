package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

func (s *Server) zmfLegacyCollection(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := requireLegacyReadMethod(w, r); err != nil {
		return nil, err
	}
	track := strings.ToLower(strings.TrimSpace(r.PathValue("track")))
	if !store.ValidLegacyCatalogTrack(track) {
		return nil, bad("无效的 legacy catalog track")
	}
	rows, err := s.DB.ListLegacyCatalog(track)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": legacyCatalogAPIItems(rows), "total": len(rows)}, nil
}

func (s *Server) zmfLegacyItem(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := requireLegacyReadMethod(w, r); err != nil {
		return nil, err
	}
	track := strings.ToLower(strings.TrimSpace(r.PathValue("track")))
	if !store.ValidLegacyCatalogTrack(track) {
		return nil, bad("无效的 legacy catalog track")
	}
	row, err := s.DB.LatestLegacyCatalogRow(track, r.PathValue("card_id"))
	if err != nil {
		return nil, err
	}
	return legacyCatalogAPIItems([]store.LegacyCatalogRow{row})[0], nil
}

func requireLegacyReadMethod(w http.ResponseWriter, r *http.Request) error {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil
	}
	w.Header().Set("Allow", "GET, HEAD")
	return &apiError{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Msg: "legacy catalog is read-only"}
}

func legacyCatalogAPIItems(rows []store.LegacyCatalogRow) []map[string]any {
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{
			"cardId":        row.CardID,
			"track":         row.Track,
			"payload":       json.RawMessage(row.PayloadJSON),
			"sourceSha256":  row.SourceSHA256,
			"sourceVersion": row.SourceVersion,
			"importedAt":    row.ImportedAt,
		})
	}
	return items
}
