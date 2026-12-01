package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

type zmfControlPlanRequest struct {
	SeriesID         string   `json:"series_id"`
	ReferenceSHA     string   `json:"reference_sha256"`
	ControlRecipeIDs []string `json:"control_recipe_ids"`
	SeedBase         int64    `json:"seed_base"`
	ModelProfileHash string   `json:"modelProfileHash"`
	SourceDataHash   string   `json:"sourceDataHash"`
	PoolRevision     string   `json:"pool_revision"`
}

func (s *Server) zmfControlPlan(w http.ResponseWriter, r *http.Request) (any, error) {
	var body zmfControlPlanRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	plan, err := catalog.BuildControlPlan(s.DB, catalog.ControlPlanInput{
		SeriesID: body.SeriesID, ReferenceSHA: body.ReferenceSHA, ControlRecipeIDs: body.ControlRecipeIDs,
		SeedBase: body.SeedBase, ModelProfileHash: body.ModelProfileHash, SourceDataHash: body.SourceDataHash,
		PoolRevision: body.PoolRevision,
	})
	if err != nil {
		if errors.Is(err, catalog.ErrControlRecipeIDsEmpty) {
			return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "control_recipe_ids_required",
				Msg: "A 臂需要人工选择 control_recipe_ids，不允许自动猜测"}
		}
		return nil, bad(err.Error())
	}
	return plan, nil
}

// zmfAttribution reports verdict statistics segmented by catalog_mode plus
// workflow_template_sha256. Each segment keeps its own denominator; no
// cross-segment totals are ever merged.
func (s *Server) zmfAttribution(w http.ResponseWriter, r *http.Request) (any, error) {
	verdicts, err := s.DB.ZMFVerdictsByCatalogModeAndTemplate()
	if err != nil {
		return nil, err
	}
	reasons, err := s.DB.ZMFRejectReasonsByCatalogModeAndTemplate()
	if err != nil {
		return nil, err
	}
	for _, mode := range []string{catalog.ControlArmLegacy, catalog.ControlArmV3} {
		key := mode + "|pre_template_hash"
		if verdicts[key] == nil {
			verdicts[key] = map[string]int{"selected": 0, "backup": 0, "rejected": 0, "null": 0, "total": 0}
		}
	}
	segments := map[string]any{}
	for key, verdict := range verdicts {
		segments[key] = map[string]any{"verdicts": verdict, "reject_reasons": reasons[key]}
	}
	return map[string]any{"segments": segments, "merged": false}, nil
}

// zmfStyleReview lists style cards side by side (before/after cleaning) with
// the exact reason a card failed production. Cards with real attribution
// (total_n > 0) come first so the reviewer sees evidence-backed cards first.
func (s *Server) zmfStyleReview(w http.ResponseWriter, r *http.Request) (any, error) {
	cards, err := s.DB.ListV3CardsLatest("style")
	if err != nil {
		return nil, err
	}
	type row struct {
		ID             string            `json:"id"`
		GenerationName string            `json:"generation_name"`
		Img            string            `json:"img,omitempty"`
		Status         string            `json:"status"`
		TraitsBefore   string            `json:"traits_before"`
		TraitsAfter    string            `json:"traits_after"`
		StyleAvoid     []string          `json:"style_avoid"`
		CurationNotes  []string          `json:"curation_notes"`
		Sources        int               `json:"sources"`
		SelectedN      int               `json:"selected_n"`
		TotalN         int               `json:"total_n"`
		Blockers       []string          `json:"blockers"`
		Logs           []store.StatusLog `json:"logs"`
	}
	out := make([]row, 0, len(cards))
	for _, card := range cards {
		payload, err := decodeV3Payload(card.PayloadJSON)
		if err != nil {
			return nil, err
		}
		after, _ := payload["traits"].(string)
		before, _ := payload["traits_before_clean"].(string)
		sources, _ := payload["sources"].([]any)
		logs, err := s.DB.V3StatusLogs("style", card.CardID, 5)
		if err != nil {
			return nil, err
		}
		img, _ := s.DB.V3StyleImage(card.CardID)
		item := row{
			ID: card.CardID, GenerationName: jsonString(payload["generation_name"]), Img: img, Status: card.Status,
			TraitsBefore: before, TraitsAfter: after,
			StyleAvoid: jsonStringSlice(payload["style_avoid"]), CurationNotes: jsonStringSlice(payload["curation_notes"]),
			Sources: len(sources), SelectedN: card.SelectedN, TotalN: card.TotalN, Blockers: []string{}, Logs: logs,
		}
		if strings.TrimSpace(after) == "" {
			item.Blockers = append(item.Blockers, "清洗后 traits 为空（全部句子被判定为否定句或专有名词句）")
		}
		if len(sources) < 2 {
			item.Blockers = append(item.Blockers, fmt.Sprintf("sources=%d 不足 2", len(sources)))
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].TotalN > 0) != (out[j].TotalN > 0) {
			return out[i].TotalN > 0
		}
		if out[i].TotalN != out[j].TotalN {
			return out[i].TotalN > out[j].TotalN
		}
		return out[i].ID < out[j].ID
	})
	production := 0
	for _, item := range out {
		if item.Status == "production" {
			production++
		}
	}
	return map[string]any{"items": out, "total": len(out), "production": production, "probe": len(out) - production}, nil
}

func (s *Server) zmfStyleStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	var body struct {
		Status    string `json:"status"`
		Confirmed bool   `json:"confirmed"`
		Reason    string `json:"reason"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !body.Confirmed {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "human_confirmation_required",
			Msg: "人工复核必须显式 confirmed=true"}
	}
	if utf8.RuneCountInString(strings.TrimSpace(body.Reason)) < 4 {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "status_reason_required",
			Msg: "状态变更必须填写至少 4 个字的 reason"}
	}
	card, err := s.DB.SetV3CardStatus("style", r.PathValue("id"), body.Status, body.Reason)
	if err != nil {
		return nil, bad(err.Error())
	}
	return card, nil
}

func decodeV3Payload(raw string) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func jsonString(value any) string {
	text, _ := value.(string)
	return text
}

func jsonStringSlice(value any) []string {
	rows, _ := value.([]any)
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if text, ok := row.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// blindZMFSpec strips derivation identifiers from a pre-label response so the
// reviewer cannot tell which catalog mode produced an image.
func blindZMFSpec(stored store.ZMFSpec) map[string]any {
	raw, _ := json.Marshal(stored)
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		out = map[string]any{}
	}
	for _, key := range []string{"catalogMode", "catalog_mode", "recipeId", "recipe_id", "templateId", "template_id"} {
		delete(out, key)
	}
	if data, ok := out["data"].(map[string]any); ok {
		for _, key := range []string{"catalog_mode", "recipe_id", "template_id"} {
			delete(data, key)
		}
	}
	return out
}
