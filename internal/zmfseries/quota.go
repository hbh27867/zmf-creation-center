package zmfseries

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	DefaultBudget   = 75
	HardBudgetLimit = 360
	MaxActiveSeries = 2
	PrimaryShare    = 0.70
)

// QuotaConfig contains the configurable S1–S6 thresholds and budget guards.
type QuotaConfig struct {
	Budget              int     `json:"budget"`
	HardLimit           int     `json:"hard_limit"`
	MaxActiveSeries     int     `json:"max_active_series"`
	PrimaryShare        float64 `json:"primary_share"`
	BackupTarget        int     `json:"backup_target"`
	ToppingQuota        int     `json:"topping_quota"`
	FillingQuota        int     `json:"filling_quota"`
	FixSpecCandidates   int     `json:"fix_spec_candidates"`
	RedesignCandidates  int     `json:"redesign_candidates"`
	CompilerFailureRate float64 `json:"compiler_failure_rate"`
	ConsistencyFailRate float64 `json:"consistency_fail_rate"`
}

func DefaultQuotaConfig() QuotaConfig {
	return QuotaConfig{
		Budget: DefaultBudget, HardLimit: HardBudgetLimit, MaxActiveSeries: MaxActiveSeries,
		PrimaryShare: PrimaryShare, BackupTarget: 2, ToppingQuota: 2, FillingQuota: 5,
		FixSpecCandidates: 8, RedesignCandidates: 12,
		CompilerFailureRate: 0.50, ConsistencyFailRate: 0.50,
	}
}

func (c QuotaConfig) normalized() (QuotaConfig, error) {
	d := DefaultQuotaConfig()
	if c.Budget == 0 {
		c.Budget = d.Budget
	}
	if c.HardLimit == 0 {
		c.HardLimit = d.HardLimit
	}
	if c.MaxActiveSeries == 0 {
		c.MaxActiveSeries = d.MaxActiveSeries
	}
	if c.PrimaryShare == 0 {
		c.PrimaryShare = d.PrimaryShare
	}
	if c.BackupTarget == 0 {
		c.BackupTarget = d.BackupTarget
	}
	if c.ToppingQuota == 0 {
		c.ToppingQuota = d.ToppingQuota
	}
	if c.FillingQuota == 0 {
		c.FillingQuota = d.FillingQuota
	}
	if c.FixSpecCandidates == 0 {
		c.FixSpecCandidates = d.FixSpecCandidates
	}
	if c.RedesignCandidates == 0 {
		c.RedesignCandidates = d.RedesignCandidates
	}
	if c.CompilerFailureRate == 0 {
		c.CompilerFailureRate = d.CompilerFailureRate
	}
	if c.ConsistencyFailRate == 0 {
		c.ConsistencyFailRate = d.ConsistencyFailRate
	}
	if c.Budget < 1 || c.Budget > c.HardLimit || c.HardLimit > HardBudgetLimit {
		return c, invalid("", "budget", "预算必须在 1 到硬上限 360 组之间")
	}
	if c.MaxActiveSeries < 1 || c.MaxActiveSeries > MaxActiveSeries {
		return c, invalid("", "max_active_series", "活跃系列最多允许配置为 2")
	}
	if c.PrimaryShare < 0 || c.PrimaryShare > 1 {
		return c, invalid("", "primary_share", "主攻预算占比必须在 0–1 之间")
	}
	if c.BackupTarget < 1 || c.ToppingQuota < 0 || c.FillingQuota < 1 || c.FixSpecCandidates < 1 || c.RedesignCandidates <= c.FixSpecCandidates {
		return c, invalid("", "thresholds", "S1–S6 阈值无效")
	}
	if c.CompilerFailureRate < 0 || c.CompilerFailureRate > 1 || c.ConsistencyFailRate < 0 || c.ConsistencyFailRate > 1 {
		return c, invalid("", "rates", "失败率阈值必须在 0–1 之间")
	}
	return c, nil
}

// SlotStats contains only non-null statistical values. NullCount is reported
// separately and never contributes to CandidateCount or a rate denominator.
type SlotStats struct {
	SlotID              string `json:"slot_id"`
	SlotNo              int    `json:"slot_no"`
	CandidateCount      int    `json:"candidate_count"`
	NullCount           int    `json:"null_count"`
	SelectedCount       int    `json:"selected_count"`
	BackupCount         int    `json:"backup_count"`
	RejectedCount       int    `json:"rejected_count"`
	PendingReview       int    `json:"pending_review"`
	ConsistencyChecked  int    `json:"consistency_checked"`
	ConsistencyFailures int    `json:"consistency_failures"`
	MotionChecked       int    `json:"motion_checked"`
	MotionFailures      int    `json:"motion_failures"`
	CompilerFailures    int    `json:"compiler_failures"`
}

// SlotDecision is the persisted S1–S6 result before budget capping.
type SlotDecision struct {
	Decision       string    `json:"decision"`
	RequestedQuota int       `json:"requested_quota"`
	Stats          SlotStats `json:"stats"`
	Reason         string    `json:"reason,omitempty"`
}

// SlotQuotaOverrideKey builds the kv key for one series × slot manual quota
// override. The PATCH write side and the quota plan read side must share the
// exact same spelling.
func SlotQuotaOverrideKey(seriesID string, slotNo int) string {
	return "zmf_slot_quota:" + seriesID + ":" + strconv.Itoa(slotNo)
}

// QuotaOverrideSource is the optional persistence boundary for manual quota
// overrides. Repositories that cannot persist overrides simply omit the method;
// the quota plan then falls back to the computed S1–S6 decision.
type QuotaOverrideSource interface {
	SlotQuotaOverride(ctx context.Context, seriesID string, slotNo int) (need int, reason string, found bool, err error)
}

// QuotaItem is one series × slot allocation for the next night.
type QuotaItem struct {
	SeriesID       string    `json:"series_id"`
	SeriesName     string    `json:"series_name"`
	BudgetRole     string    `json:"budget_role"`
	SlotID         string    `json:"slot_id"`
	SlotNo         int       `json:"slot_no"`
	Decision       string    `json:"decision"`
	RequestedQuota int       `json:"requested_quota"`
	Quota          int       `json:"quota"`
	Stats          SlotStats `json:"stats"`
	Reason         string    `json:"reason,omitempty"`
	Override       bool      `json:"override"`
	OverrideReason string    `json:"override_reason,omitempty"`
	Need           int       `json:"need,omitempty"`
}

// QuotaPlan respects the 70/30 series split, active-series limit and hard cap.
type QuotaPlan struct {
	Budget       int         `json:"budget"`
	QuotaUnit    string      `json:"quota_unit"`
	HardLimit    int         `json:"hard_limit"`
	PrimaryShare float64     `json:"primary_share"`
	ActiveSeries int         `json:"active_series"`
	TotalQuota   int         `json:"total_quota"`
	Items        []QuotaItem `json:"items"`
	Warnings     []string    `json:"warnings"`
}

// IsCompilerReason identifies compiler-owned failures for S4. The reason names
// are the existing fifteen rejection reasons, not a second taxonomy.
func IsCompilerReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "背景抢主体", "主体太小", "主体错误", "动作错误", "构图普通", "色彩失败", "国风不足", "风格漂移", "缺视觉钩子", "留白不合格", PlatformSafetyReason:
		return true
	default:
		return false
	}
}

func CalculateSlotDecision(candidates []SlotCandidate, config QuotaConfig) (SlotDecision, error) {
	cfg, err := config.normalized()
	if err != nil {
		return SlotDecision{}, err
	}
	stats, err := calculateStats(candidates)
	if err != nil {
		return SlotDecision{}, err
	}
	decision := SlotDecision{Stats: stats}
	switch {
	case stats.SelectedCount > 0 && rate(stats.ConsistencyFailures, stats.ConsistencyChecked) >= cfg.ConsistencyFailRate && stats.ConsistencyChecked > 0:
		decision.Decision = DecisionRelock
		decision.Reason = "系列一致性失败率达到阈值，检查色光锁与参考图"
	case stats.SelectedCount >= 1 && stats.BackupCount >= cfg.BackupTarget:
		decision.Decision = DecisionFilled
	case stats.SelectedCount >= 1:
		decision.Decision = DecisionTopping
		decision.RequestedQuota = cfg.ToppingQuota
		decision.Reason = "已有入选，补齐备选"
	case stats.CandidateCount >= cfg.RedesignCandidates:
		decision.Decision = DecisionRedesign
		decision.Reason = "候选已达到重设计阈值"
	case stats.CandidateCount >= cfg.FixSpecCandidates && rate(stats.CompilerFailures, stats.RejectedCount) >= cfg.CompilerFailureRate:
		decision.Decision = DecisionFixSpec
		decision.Reason = "编译器类淘汰原因集中，先修 Spec"
	default:
		decision.Decision = DecisionFilling
		decision.RequestedQuota = cfg.FillingQuota
	}
	return decision, nil
}

func calculateStats(candidates []SlotCandidate) (SlotStats, error) {
	stats := SlotStats{}
	for _, candidate := range candidates {
		if !productionLandscape(candidate) {
			continue
		}
		if candidate.Verdict == VerdictNull {
			stats.NullCount++
			continue
		}
		stats.CandidateCount++
		switch candidate.Verdict {
		case VerdictSelected:
			stats.SelectedCount++
		case VerdictBackup:
			stats.BackupCount++
		case VerdictRejected:
			stats.RejectedCount++
		case "":
			if candidate.TriagePass {
				stats.PendingReview++
			}
		default:
			return stats, invalid("", "verdict", "候选判定无效")
		}
		if candidate.Verdict == VerdictSelected || candidate.Verdict == VerdictBackup {
			if candidate.SeriesCheck.Status == CheckPass || candidate.SeriesCheck.Status == CheckFail {
				stats.ConsistencyChecked++
				if candidate.SeriesCheck.Status == CheckFail {
					stats.ConsistencyFailures++
				}
			}
			if candidate.MotionCheck.Status == CheckPass || candidate.MotionCheck.Status == CheckFail {
				stats.MotionChecked++
				if candidate.MotionCheck.Status == CheckFail {
					stats.MotionFailures++
				}
			}
		}
		if candidate.Verdict == VerdictRejected {
			for _, reason := range candidate.RejectReasons {
				if IsCompilerReason(reason) {
					stats.CompilerFailures++
					break
				}
			}
		}
	}
	return stats, nil
}

func rate(numerator, denominator int) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func (s *Service) refreshSlotDecision(ctx context.Context, slot *ShotSlot) (*ShotSlot, error) {
	candidates, err := s.repo.ListCandidates(ctx, slot.ID)
	if err != nil {
		return nil, repositoryError(err)
	}
	decision, err := CalculateSlotDecision(candidates, DefaultQuotaConfig())
	if err != nil {
		return nil, err
	}
	slot.Decision = decision.Decision
	slot.UpdatedAt = s.now().UTC()
	if err := s.repo.UpdateSlot(ctx, slot); err != nil {
		return nil, repositoryError(err)
	}
	return slot, nil
}

// ComputeQuotaPlan calculates and persists each slot's current S decision.
func (s *Service) ComputeQuotaPlan(ctx context.Context, config QuotaConfig) (*QuotaPlan, error) {
	cfg, err := config.normalized()
	if err != nil {
		return nil, err
	}
	series, err := s.ListSeries(ctx)
	if err != nil {
		return nil, err
	}
	active := make([]Series, 0, 2)
	for _, item := range series {
		if item.Status == SeriesStatusActive {
			active = append(active, item)
		}
	}
	if len(active) > cfg.MaxActiveSeries {
		return nil, conflict("active_series_limit", "活跃系列超过 2 个，无法生成配额单")
	}
	roles := map[string]string{}
	primary, secondary := 0, 0
	for i := range active {
		role := active[i].BudgetRole
		if role == BudgetRolePrimary {
			primary++
		} else if role == BudgetRoleSecondary {
			secondary++
		}
	}
	if primary > 1 || secondary > 1 {
		return nil, conflict("budget_role_conflict", "主攻/备用角色重复或超过系列数量")
	}
	for i := range active {
		role := active[i].BudgetRole
		if role == "" {
			switch {
			case primary == 0:
				role = BudgetRolePrimary
				primary++
			case secondary == 0 && len(active) == 2:
				role = BudgetRoleSecondary
				secondary++
			case len(active) == 1:
				role = BudgetRolePrimary
			default:
				role = BudgetRoleSecondary
			}
		}
		roles[active[i].ID] = role
	}
	plan := &QuotaPlan{Budget: cfg.Budget, QuotaUnit: "group", HardLimit: cfg.HardLimit, PrimaryShare: cfg.PrimaryShare, ActiveSeries: len(active), Items: []QuotaItem{}, Warnings: []string{}}
	if len(active) == 0 {
		return plan, nil
	}
	for _, world := range active {
		slots, err := s.slots(ctx, world.ID)
		if err != nil {
			return nil, err
		}
		if len(slots) != 15 {
			return nil, conflict("invalid_slot_count", fmt.Sprintf("系列 %s 槽位数不是 15", world.ID))
		}
		for _, slot := range slots {
			candidates, err := s.repo.ListCandidates(ctx, slot.ID)
			if err != nil {
				return nil, repositoryError(err)
			}
			decision, err := CalculateSlotDecision(candidates, cfg)
			if err != nil {
				return nil, err
			}
			slot.Decision = decision.Decision
			slot.UpdatedAt = s.now().UTC()
			if err := s.repo.UpdateSlot(ctx, slot); err != nil {
				return nil, repositoryError(err)
			}
			plan.Items = append(plan.Items, QuotaItem{
				SeriesID: world.ID, SeriesName: world.Name, BudgetRole: roles[world.ID], SlotID: slot.ID,
				SlotNo: slot.SlotNo, Decision: decision.Decision, RequestedQuota: decision.RequestedQuota,
				Stats: decision.Stats, Reason: decision.Reason,
			})
			item := &plan.Items[len(plan.Items)-1]
			if src, ok := s.repo.(QuotaOverrideSource); ok {
				if need, reason, found, err := src.SlotQuotaOverride(ctx, world.ID, slot.SlotNo); err == nil && found && need > 0 {
					item.RequestedQuota = need
					item.Override = true
					item.OverrideReason = reason
					item.Need = need
				}
			}
		}
	}
	sort.SliceStable(plan.Items, func(i, j int) bool {
		if plan.Items[i].SeriesID == plan.Items[j].SeriesID {
			return plan.Items[i].SlotNo < plan.Items[j].SlotNo
		}
		if plan.Items[i].BudgetRole != plan.Items[j].BudgetRole {
			return plan.Items[i].BudgetRole == BudgetRolePrimary
		}
		return plan.Items[i].SeriesID < plan.Items[j].SeriesID
	})
	remaining := map[string]int{}
	if len(active) == 1 {
		remaining[active[0].ID] = cfg.Budget
	} else {
		primaryBudget := int(math.Floor(float64(cfg.Budget) * cfg.PrimaryShare))
		secondaryBudget := cfg.Budget - primaryBudget
		for _, world := range active {
			switch roles[world.ID] {
			case BudgetRolePrimary:
				remaining[world.ID] = primaryBudget
			case BudgetRoleSecondary:
				remaining[world.ID] = secondaryBudget
			}
		}
	}
	for i := range plan.Items {
		item := &plan.Items[i]
		item.Quota = min(item.RequestedQuota, remaining[item.SeriesID])
		remaining[item.SeriesID] -= item.Quota
		plan.TotalQuota += item.Quota
		if item.Quota < item.RequestedQuota {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s 槽位 %02d 需求 %d，预算分配 %d", item.SeriesName, item.SlotNo, item.RequestedQuota, item.Quota))
		}
	}
	return plan, nil
}
