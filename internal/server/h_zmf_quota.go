package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

type quotaSlotPatchRequest struct {
	Need   int    `json:"need"`
	Reason string `json:"reason"`
}

// zmfQuotaSlotPatch adjusts one slot's requested output count. The change is
// rejected while the series' night plan is frozen, and every successful change
// writes one audit row to the existing catalog status log.
func (s *Server) zmfQuotaSlotPatch(w http.ResponseWriter, r *http.Request) (any, error) {
	seriesID := strings.TrimSpace(r.PathValue("series_id"))
	slotNoText := strings.TrimSpace(r.PathValue("slot_no"))
	slotNo, err := strconv.Atoi(slotNoText)
	if err != nil || slotNo < 1 || slotNo > 15 {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "invalid_slot_no", Msg: "槽位序号必须是 1-15 的整数"}
	}
	var body quotaSlotPatchRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(body.Reason)
	if utf8.RuneCountInString(reason) < 4 {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "status_reason_required", Msg: "配额变更必须填写至少 4 个字的 reason"}
	}
	if body.Need < 1 {
		return nil, &apiError{Status: http.StatusUnprocessableEntity, Code: "invalid_quota_need", Msg: "need 必须是正整数"}
	}

	seriesRepo := store.NewSeriesRepository(s.DB)
	if _, err := seriesRepo.GetSeries(r.Context(), seriesID); err != nil {
		if errors.Is(err, zmfseries.ErrNotFound) {
			return nil, notFound("系列不存在")
		}
		return nil, err
	}
	slots, err := seriesRepo.ListSlots(r.Context(), seriesID)
	if err != nil {
		return nil, err
	}
	slotFound := false
	for _, slot := range slots {
		if slot.SlotNo == slotNo {
			slotFound = true
			break
		}
	}
	if !slotFound {
		return nil, notFound("槽位不存在")
	}

	if s.nightRunAPI != nil && s.nightRunAPI.Repo != nil {
		status, found, err := s.nightRunAPI.Repo.NightPlanStatusForSeries(r.Context(), seriesID)
		if err != nil {
			return nil, err
		}
		if found && status != string(nightrun.PlanPlanned) {
			return nil, &apiError{Status: http.StatusConflict, Code: "plan_frozen", Msg: "该系列计划已冻结，不能调整槽位配额"}
		}
	}

	key := "zmf_slot_quota:" + seriesID + ":" + strconv.Itoa(slotNo)
	oldNeed := 0
	var previous struct {
		Need int `json:"need"`
	}
	if err := s.DB.GetKV(key, &previous); err == nil {
		oldNeed = previous.Need
	}
	payload := map[string]any{
		"series_id":  seriesID,
		"slot_no":    slotNo,
		"need":       body.Need,
		"reason":     reason,
		"updated_at": store.Now(),
	}
	if err := s.DB.SetKV(key, payload); err != nil {
		return nil, err
	}
	if err := s.DB.AppendCatalogStatusLog(seriesID+":"+slotNoText, "quota",
		strconv.Itoa(oldNeed), strconv.Itoa(body.Need), reason, "human"); err != nil {
		return nil, err
	}
	return map[string]any{"series_id": seriesID, "slot_no": slotNo, "need": body.Need, "reason": reason}, nil
}
