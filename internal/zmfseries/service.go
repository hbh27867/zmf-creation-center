package zmfseries

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service applies series invariants through a Repository.
type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

func newID(prefix string) string { return prefix + "_" + uuid.NewString() }

var consistencyKeys = []string{"style", "dominant_color", "light_direction", "costume_color", "era_artifacts"}
var motionKeys = []string{"depth_separation", "motion_elements", "background_texture", "pose_motion", "edge_safety"}

// DefaultSlotTemplates returns the canonical data-agent template with the
// additional 01/15 delivery constraints. Every call returns fresh values.
func DefaultSlotTemplates() []SlotTemplate {
	out := DefaultSlots()
	for i := range out {
		if out[i].Constraints == nil {
			out[i].Constraints = map[string]any{}
		}
		switch out[i].SlotNo {
		case 1:
			out[i].Constraints["action_tension"] = true
		case 15:
			out[i].Constraints["allow_back_view"] = true
			out[i].Constraints["color_echo_slot_01"] = true
		}
	}
	return out
}

// CreateSeries validates the world locks and atomically creates exactly slots 1–15.
func (s *Service) CreateSeries(ctx context.Context, input Series) (*Series, []*ShotSlot, error) {
	series, err := normalizeSeries(input)
	if err != nil {
		return nil, nil, err
	}
	if series.Status == "" {
		series.Status = SeriesStatusActive
	}
	if !validSeriesStatus(series.Status) {
		return nil, nil, invalid("", "status", "系列状态无效")
	}
	if series.Status == SeriesStatusActive {
		existing, err := s.repo.ListSeries(ctx)
		if err != nil {
			return nil, nil, repositoryError(err)
		}
		active := 0
		for _, item := range existing {
			if item.Status == SeriesStatusActive {
				active++
			}
		}
		if active >= MaxActiveSeries {
			return nil, nil, conflict("active_series_limit", "活跃系列最多 2 个，请先归档一个系列")
		}
	}
	now := s.now().UTC()
	series.ID = newID("series")
	series.CreatedAt, series.UpdatedAt = now, now
	templates := DefaultSlotTemplates()
	if len(templates) != 15 {
		return nil, nil, conflict("invalid_slot_template", "槽位模板必须恰好包含 01–15 十五个槽位")
	}
	slots := make([]*ShotSlot, 0, len(templates))
	seenSlots := map[int]bool{}
	for _, template := range templates {
		if template.SlotNo < 1 || template.SlotNo > 15 || seenSlots[template.SlotNo] {
			return nil, nil, conflict("invalid_slot_template", "槽位模板编号必须是 01–15 且各一")
		}
		seenSlots[template.SlotNo] = true
		slots = append(slots, &ShotSlot{
			ID: newID("slot"), SeriesID: series.ID, SlotNo: template.SlotNo,
			Role: template.Role, CameraMove: template.CameraMove,
			MotionElements: append([]string(nil), template.MotionElements...),
			Constraints:    cloneConstraints(template.Constraints), UpdatedAt: now,
		})
	}
	if err := s.repo.CreateSeries(ctx, &series, slots); err != nil {
		return nil, nil, repositoryError(err)
	}
	return &series, slots, nil
}

func normalizeSeries(input Series) (Series, error) {
	var err error
	if input.Name, err = cleanRequired(input.Name, "name", "系列名称", 120); err != nil {
		return Series{}, err
	}
	if input.Brief, err = cleanRequired(input.Brief, "brief", "世界观设定", 1000); err != nil {
		return Series{}, err
	}
	if input.StyleID, err = cleanRequired(input.StyleID, "style_id", "风格锁", 80); err != nil {
		return Series{}, err
	}
	if input.ColorID, err = cleanRequired(input.ColorID, "color_id", "色光锁", 80); err != nil {
		return Series{}, err
	}
	if input.LampID, err = cleanRequired(input.LampID, "lamp_id", "灯锁", 120); err != nil {
		return Series{}, err
	}
	if input.LampLock, err = cleanList(input.LampLock, "lamp_lock", "灯锁描述", 3, false); err != nil {
		return Series{}, err
	}
	if len(input.LampLock) != 0 && len(input.LampLock) != 3 {
		return Series{}, invalid("", "lamp_lock", "灯锁描述必须是主光、环境、暗部三项")
	}
	if input.SceneFamilies, err = cleanList(input.SceneFamilies, "scene_families", "场景族", 6, true); err != nil {
		return Series{}, err
	}
	if input.CostumeRule, err = cleanRequired(input.CostumeRule, "costume_rule", "服饰规则", 500); err != nil {
		return Series{}, err
	}
	if input.RefImagePath, err = cleanRequired(input.RefImagePath, "ref_image_path", "参考图", 1000); err != nil {
		return Series{}, err
	}
	if input.BudgetRole != "" && input.BudgetRole != BudgetRolePrimary && input.BudgetRole != BudgetRoleSecondary {
		return Series{}, invalid("", "budget_role", "预算角色必须是 primary 或 secondary")
	}
	return input, nil
}

func validSeriesStatus(status string) bool {
	return status == SeriesStatusActive || status == SeriesStatusArchived || status == SeriesStatusDraft
}

func (s *Service) ListSeries(ctx context.Context) ([]Series, error) {
	items, err := s.repo.ListSeries(ctx)
	if err != nil {
		return nil, repositoryError(err)
	}
	if items == nil {
		items = []Series{}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
	return items, nil
}

func (s *Service) GetSeries(ctx context.Context, id string) (*Series, []*ShotSlot, error) {
	series, err := s.repo.GetSeries(ctx, id)
	if err != nil {
		return nil, nil, repositoryError(err)
	}
	slots, err := s.slots(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return series, slots, nil
}

func (s *Service) slots(ctx context.Context, seriesID string) ([]*ShotSlot, error) {
	items, err := s.repo.ListSlots(ctx, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].SlotNo < items[j].SlotNo })
	out := make([]*ShotSlot, 0, len(items))
	for i := range items {
		out = append(out, &items[i])
	}
	return out, nil
}

// UpdateSeries changes world locks. At most two active series remain invariant.
func (s *Service) UpdateSeries(ctx context.Context, id string, input Series) (*Series, error) {
	current, err := s.repo.GetSeries(ctx, id)
	if err != nil {
		return nil, repositoryError(err)
	}
	merged := *current
	if strings.TrimSpace(input.Name) != "" {
		merged.Name = input.Name
	}
	if strings.TrimSpace(input.Brief) != "" {
		merged.Brief = input.Brief
	}
	if strings.TrimSpace(input.StyleID) != "" {
		merged.StyleID = input.StyleID
	}
	if strings.TrimSpace(input.ColorID) != "" {
		merged.ColorID = input.ColorID
	}
	if strings.TrimSpace(input.LampID) != "" {
		merged.LampID = input.LampID
	}
	if input.LampLock != nil {
		merged.LampLock = input.LampLock
	}
	if input.SceneFamilies != nil {
		merged.SceneFamilies = input.SceneFamilies
	}
	if strings.TrimSpace(input.CostumeRule) != "" {
		merged.CostumeRule = input.CostumeRule
	}
	if strings.TrimSpace(input.RefImagePath) != "" {
		merged.RefImagePath = input.RefImagePath
	}
	if input.Status != "" {
		merged.Status = input.Status
	}
	if input.BudgetRole != "" {
		merged.BudgetRole = input.BudgetRole
	}
	normalized, err := normalizeSeries(merged)
	if err != nil {
		return nil, err
	}
	if !validSeriesStatus(normalized.Status) {
		return nil, invalid("", "status", "系列状态无效")
	}
	if normalized.Status == SeriesStatusActive {
		items, err := s.repo.ListSeries(ctx)
		if err != nil {
			return nil, repositoryError(err)
		}
		otherActive := 0
		for _, item := range items {
			if item.ID != id && item.Status == SeriesStatusActive {
				otherActive++
			}
		}
		if otherActive >= MaxActiveSeries {
			return nil, conflict("active_series_limit", "活跃系列最多 2 个")
		}
	}
	normalized.UpdatedAt = s.now().UTC()
	if err := s.repo.UpdateSeries(ctx, &normalized); err != nil {
		return nil, repositoryError(err)
	}
	return &normalized, nil
}

// SlotUpdate uses pointers so omitted fields are not accidentally cleared.
type SlotUpdate struct {
	Role           *string         `json:"role"`
	Scene          *string         `json:"scene"`
	CompositionID  *string         `json:"composition_id"`
	CameraMove     *string         `json:"camera_move"`
	MotionElements *[]string       `json:"motion_elements"`
	Constraints    *map[string]any `json:"constraints"`
}

func (s *Service) UpdateSlot(ctx context.Context, seriesID, slotID string, update SlotUpdate) (*ShotSlot, error) {
	slot, err := s.repo.GetSlot(ctx, slotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return nil, missing("槽位", slotID)
	}
	if update.Role != nil {
		if slot.Role, err = cleanRequired(*update.Role, "role", "镜头角色", 120); err != nil {
			return nil, err
		}
	}
	if update.CameraMove != nil {
		if slot.CameraMove, err = cleanRequired(*update.CameraMove, "camera_move", "运镜", 120); err != nil {
			return nil, err
		}
	}
	if update.Scene != nil {
		slot.Scene = strings.TrimSpace(*update.Scene)
	}
	if update.CompositionID != nil {
		slot.CompositionID = strings.TrimSpace(*update.CompositionID)
	}
	if update.MotionElements != nil {
		if slot.MotionElements, err = cleanList(*update.MotionElements, "motion_elements", "可动元素", 12, true); err != nil {
			return nil, err
		}
	}
	if update.Constraints != nil {
		slot.Constraints = cloneConstraints(*update.Constraints)
	}
	slot.UpdatedAt = s.now().UTC()
	if err := s.repo.UpdateSlot(ctx, slot); err != nil {
		return nil, repositoryError(err)
	}
	return slot, nil
}

// ListSlotCandidates returns the candidates for one slot after checking that the
// slot belongs to the requested series.
func (s *Service) ListSlotCandidates(ctx context.Context, seriesID, slotID string) ([]SlotCandidate, error) {
	slot, err := s.repo.GetSlot(ctx, slotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return nil, missing("槽位", slotID)
	}
	items, err := s.repo.ListCandidates(ctx, slotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if items == nil {
		items = []SlotCandidate{}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Rank != items[j].Rank {
			return items[i].Rank < items[j].Rank
		}
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
	return items, nil
}

// CandidateReview is the two-pass morning-review input. Verdict empty means
// triage only; null requires null_note and never enters statistical denominators.
type CandidateReview struct {
	CandidateID   string            `json:"candidate_id"`
	SlotID        string            `json:"slot_id"`
	ImageID       string            `json:"image_id"`
	TriagePass    *bool             `json:"triage_pass"`
	Verdict       string            `json:"verdict"`
	NullNote      string            `json:"null_note"`
	RejectReasons []string          `json:"reject_reasons"`
	Rank          *int              `json:"rank"`
	Consistency   []DimensionReview `json:"consistency"`
	Motion        []DimensionReview `json:"motion"`
	Unattributed  bool              `json:"unattributed"`
	Undo          bool              `json:"undo"`
}

func (s *Service) ReviewCandidates(ctx context.Context, seriesID string, reviews []CandidateReview) ([]*SlotCandidate, error) {
	if len(reviews) == 0 {
		return nil, invalid("", "candidates", "至少提交一个候选")
	}
	out := make([]*SlotCandidate, 0, len(reviews))
	for _, review := range reviews {
		candidate, err := s.ReviewCandidate(ctx, seriesID, review)
		if err != nil {
			return nil, err
		}
		out = append(out, candidate)
	}
	return out, nil
}

func (s *Service) RegisterCandidate(ctx context.Context, seriesID, slotID, imageID string) (*SlotCandidate, error) {
	if strings.TrimSpace(slotID) == "" || strings.TrimSpace(imageID) == "" {
		return nil, invalid("", "image_id", "槽位与图片 ID 不能为空")
	}
	return s.ReviewCandidate(ctx, seriesID, CandidateReview{SlotID: slotID, ImageID: imageID})
}

func (s *Service) ReviewCandidate(ctx context.Context, seriesID string, review CandidateReview) (*SlotCandidate, error) {
	var candidate *SlotCandidate
	var previous SlotCandidate
	var err error
	existingCandidate := strings.TrimSpace(review.CandidateID) != ""
	if existingCandidate {
		candidate, err = s.repo.GetCandidate(ctx, review.CandidateID)
		if err != nil {
			return nil, repositoryError(err)
		}
		previous = *candidate
		if review.SlotID != "" && review.SlotID != candidate.SlotID {
			return nil, invalid("", "slot_id", "候选与槽位不匹配")
		}
	} else {
		candidate = &SlotCandidate{ID: newID("candidate"), SlotID: strings.TrimSpace(review.SlotID), CreatedAt: s.now().UTC()}
	}
	if candidate.SlotID == "" {
		return nil, invalid("", "slot_id", "新候选必须指定 slot_id")
	}
	slot, err := s.repo.GetSlot(ctx, candidate.SlotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return nil, missing("候选", candidate.ID)
	}
	if review.ImageID != "" {
		imageID, cleanErr := cleanRequired(review.ImageID, "image_id", "图片 ID", 200)
		if cleanErr != nil {
			return nil, cleanErr
		}
		if existingCandidate && imageID != candidate.ImageID {
			return nil, invalid("candidate_image_immutable", "image_id", "已存在候选的图片不能更改，请新建候选")
		}
		candidate.ImageID = imageID
	}
	if candidate.ImageID == "" {
		return nil, invalid("", "image_id", "图片 ID 不能为空")
	}
	if review.Undo {
		return s.UndoReview(ctx, seriesID, candidate.ID)
	}
	if !existingCandidate {
		sourceSlots, err := s.repo.CandidateSourceSlots(ctx, candidate.ImageID)
		if err != nil {
			return nil, repositoryError(err)
		}
		eligible := false
		for _, sourceSlot := range sourceSlots {
			if sourceSlot == candidate.SlotID {
				eligible = true
				break
			}
		}
		if !eligible {
			return nil, invalid("image_source_mismatch", "image_id", "图片没有该槽位的生产 Spec 与生成证据，不能登记为候选")
		}
	}
	s.hydrateCandidate(ctx, candidate)
	if review.TriagePass != nil {
		candidate.TriagePass = *review.TriagePass
	}
	verdict := strings.TrimSpace(review.Verdict)
	if verdict == "" {
		candidate.UpdatedAt = s.now().UTC()
		if err := s.repo.PutCandidate(ctx, candidate); err != nil {
			return nil, repositoryError(err)
		}
		return candidate, nil
	}
	if candidate.Scope == "" {
		candidate.Scope = "production"
	}
	if candidate.Orientation == "" {
		candidate.Orientation = OrientationLandscape
	}
	if !candidate.TriagePass {
		return nil, invalid("triage_required", "triage_pass", "请先通过晨审快筛")
	}
	if review.Rank != nil {
		if *review.Rank < 0 {
			return nil, invalid("", "rank", "排序不能为负数")
		}
		candidate.Rank = *review.Rank
	}
	candidate.NullNote = strings.TrimSpace(review.NullNote)
	candidate.RejectReasons = append([]string(nil), review.RejectReasons...)
	switch verdict {
	case VerdictNull:
		if candidate.NullNote == "" {
			return nil, invalid("null_note_required", "null_note", "不归类必须填写 null_note")
		}
		candidate.Verdict = VerdictNull
		candidate.SeriesCheck, candidate.MotionCheck, candidate.Risk = CheckResult{}, CheckResult{}, ""
	case VerdictRejected:
		if len(candidate.RejectReasons) == 0 && !review.Unattributed {
			return nil, invalid("reject_reason_required", "reject_reasons", "淘汰必须选择原因或显式暂不归因")
		}
		if !review.Unattributed {
			if candidate.RejectReasons, err = cleanList(candidate.RejectReasons, "reject_reasons", "淘汰原因", 16, true); err != nil {
				return nil, err
			}
		}
		candidate.Verdict = VerdictRejected
		candidate.SeriesCheck, candidate.MotionCheck, candidate.Risk = CheckResult{}, CheckResult{}, ""
	case VerdictSelected, VerdictBackup:
		seriesResult, err := validateDimensions(review.Consistency, consistencyKeys, "consistency")
		if err != nil {
			return nil, err
		}
		motionResult, err := validateDimensions(review.Motion, motionKeys, "motion")
		if err != nil {
			return nil, err
		}
		candidate.SeriesCheck, candidate.MotionCheck = seriesResult, motionResult
		candidate.Verdict, candidate.Risk = verdict, ""
		if seriesResult.Status == CheckFail {
			candidate.Risk = RiskSeries
			if verdict == VerdictSelected {
				candidate.Verdict = VerdictBackup
			}
		} else if motionResult.Status == CheckFail {
			candidate.Risk = RiskMotion
			if verdict == VerdictSelected {
				candidate.Verdict = VerdictBackup
			}
		}
	default:
		return nil, invalid("", "verdict", "判定必须是 selected/backup/rejected/null")
	}
	candidate.UpdatedAt = s.now().UTC()
	var prior *SlotCandidate
	if existingCandidate {
		prior = &previous
	}
	if err := s.repo.PutCandidate(ctx, candidate); err != nil {
		return nil, repositoryError(err)
	}
	if err := s.recordReview(ctx, prior, candidate); err != nil {
		return nil, repositoryError(err)
	}
	if slot.PrimaryImageID == candidate.ImageID && candidate.Verdict != VerdictSelected {
		slot.PrimaryImageID = ""
	}
	if _, err := s.refreshSlotDecision(ctx, slot); err != nil {
		return nil, err
	}
	return candidate, nil
}

func validateDimensions(input []DimensionReview, keys []string, field string) (CheckResult, error) {
	if len(input) != 5 {
		return CheckResult{}, invalid("", field, field+"必须包含五项检查")
	}
	items := make([]DimensionResult, 0, 5)
	seen := map[string]bool{}
	failed := make([]string, 0)
	for _, check := range input {
		if !containsString(keys, check.Key) || seen[check.Key] {
			return CheckResult{}, invalid("", field+"."+check.Key, "检查项无效或重复")
		}
		seen[check.Key] = true
		if check.Status != CheckPass && check.Status != CheckFail {
			return CheckResult{}, invalid("", field+"."+check.Key, "检查状态必须是 pass 或 fail")
		}
		reason := strings.TrimSpace(check.Reason)
		if check.Status == CheckFail && reason == "" {
			return CheckResult{}, invalid("", field+"."+check.Key, "失败项必须填写原因")
		}
		items = append(items, DimensionResult{Key: check.Key, Status: check.Status, Reason: reason})
		if check.Status == CheckFail {
			failed = append(failed, check.Key+": "+reason)
		}
	}
	result := CheckResult{Status: CheckPass, Items: items}
	if len(failed) > 0 {
		result.Status = CheckFail
		result.Reason = strings.Join(failed, "；")
	}
	return result, nil
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
