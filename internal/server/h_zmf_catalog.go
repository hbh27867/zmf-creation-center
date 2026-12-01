package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

// zmfCatalogActiveVersionGet reports the currently activated transform version
// and every version stored in the derived catalog with its card count. An
// empty activation is returned as JSON null; the endpoint never activates a
// version on its own.
func (s *Server) zmfCatalogActiveVersionGet(w http.ResponseWriter, r *http.Request) (any, error) {
	version, err := s.DB.CatalogActiveVersion()
	if err != nil {
		return nil, err
	}
	available, err := s.DB.ListV3Versions()
	if err != nil {
		return nil, err
	}
	var versionOut any
	if version != "" {
		versionOut = version
	}
	return map[string]any{"version": versionOut, "available": available}, nil
}

// zmfCatalogActiveVersion pins the transform version every catalog read path
// resolves. The reason is mandatory and the version must already exist, so a
// typo cannot silently empty the catalog.
func (s *Server) zmfCatalogActiveVersion(w http.ResponseWriter, r *http.Request) (any, error) {
	var body struct {
		Version string `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	version := strings.TrimSpace(body.Version)
	if version == "" {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "active_version_required",
			Msg: "必须指定要激活的 transform version"}
	}
	if utf8.RuneCountInString(strings.TrimSpace(body.Reason)) < 4 {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "status_reason_required",
			Msg: "状态变更必须填写至少 4 个字的 reason"}
	}
	cards, err := s.DB.ListV3CardsVersion("", version)
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "active_version_not_found",
			Msg: "数据库中没有该 transform version 的卡片：" + version}
	}
	if err := s.DB.SetCatalogActiveVersion(version, body.Reason); err != nil {
		return nil, bad(err.Error())
	}
	return map[string]any{"ok": true, "active_version": version}, nil
}

// zmfCatalogCards lists one v3 track read-only (latest transform version).
func (s *Server) zmfCatalogCards(w http.ResponseWriter, r *http.Request) (any, error) {
	track := r.PathValue("track")
	if !store.ValidV3CatalogTrack(track) {
		return nil, &apiError{Status: http.StatusNotFound, Code: "unknown_v3_track", Msg: "未知 v3 目录轨：" + track}
	}
	cards, err := s.DB.ListV3CardsLatest(track)
	if err != nil {
		return nil, err
	}
	maps, err := s.DB.ListCatalogMap()
	if err != nil {
		return nil, err
	}
	byCard := map[string][]map[string]any{}
	for _, edge := range maps {
		if edge.V3Track != track {
			continue
		}
		byCard[edge.V3CardID] = append(byCard[edge.V3CardID], map[string]any{
			"legacy_card_id": edge.LegacyCardID, "action": edge.Action, "reason": edge.Reason,
		})
	}
	items := make([]map[string]any, 0, len(cards))
	for _, card := range cards {
		payload := map[string]any{}
		_ = json.Unmarshal([]byte(card.PayloadJSON), &payload)
		item := map[string]any{
			"card_id": card.CardID, "track": card.Track, "status": card.Status, "origin": card.Origin,
			"selected_n": card.SelectedN, "total_n": card.TotalN, "payload": payload,
			"catalog_map": byCard[card.CardID], "transform_version": card.TransformVersion,
		}
		if card.MotionPassRate != nil {
			item["motion_pass_rate"] = *card.MotionPassRate
		} else {
			item["motion_pass_rate"] = nil
		}
		items = append(items, item)
	}
	return map[string]any{"items": items, "track": track, "total": len(items)}, nil
}

// zmfReferenceList lists the embedded reference-only pack read-only. Every row
// is marked not_for_production so nothing here can feed a production read.
func (s *Server) zmfReferenceList(w http.ResponseWriter, r *http.Request) (any, error) {
	kind := r.PathValue("kind")
	raw, err := resources.BuiltinReferenceJSON(kind)
	if err != nil {
		return nil, &apiError{Status: http.StatusNotFound, Code: "unknown_reference_kind", Msg: "未知参考库类型：" + kind}
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		row["not_for_production"] = true
		row["reference_library"] = true
	}
	return map[string]any{"items": rows, "kind": kind, "not_for_production": true, "total": len(rows)}, nil
}
