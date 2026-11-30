package nightrun

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type SlotSettlement struct {
	SeriesID       string   `json:"series_id"`
	SlotID         string   `json:"slot_id"`
	DecisionIDs    []string `json:"decision_ids"`
	PlannedQuota   int      `json:"planned_quota"`
	SucceededCount int      `json:"succeeded_count"`
	FailedCount    int      `json:"failed_count"`
	UnknownCount   int      `json:"unknown_count"`
	CandidateCount int      `json:"candidate_count"`
	FillRate       *float64 `json:"fill_rate"`
	NextQuota      int      `json:"next_suggested_quota"`
}

type Settlement struct {
	PlanID          string           `json:"plan_id"`
	Status          PlanStatus       `json:"status"`
	GeneratedAt     time.Time        `json:"generated_at"`
	Total           int              `json:"total"`
	Succeeded       int              `json:"succeeded"`
	Failed          int              `json:"failed"`
	Unknown         int              `json:"unknown"`
	AutoSelected    int              `json:"auto_selected"`
	HistoryModified bool             `json:"history_20261129_modified"`
	Slots           []SlotSettlement `json:"slots"`
	Warnings        []string         `json:"warnings"`
}

func (s *Service) Settlement(ctx context.Context, planID string) (Settlement, error) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return Settlement{}, err
	}
	report := Settlement{
		PlanID: plan.ID, Status: plan.Status, GeneratedAt: s.cfg.Now().UTC(), Total: len(plan.Items),
		Warnings: []string{"unknown 必须人工对账", "夜跑不会自动 selected", "20261129 历史 ledger 只读"},
	}
	bySlot := map[string]*SlotSettlement{}
	for _, item := range plan.Items {
		key := item.SeriesID + "\x00" + item.SlotID
		slot := bySlot[key]
		if slot == nil {
			slot = &SlotSettlement{SeriesID: item.SeriesID, SlotID: item.SlotID}
			bySlot[key] = slot
		}
		slot.PlannedQuota += item.Quota
		slot.DecisionIDs = append(slot.DecisionIDs, item.DecisionID)
		switch item.State {
		case Succeeded:
			report.Succeeded++
			slot.SucceededCount++
		case Failed:
			report.Failed++
			slot.FailedCount++
		case Unknown:
			report.Unknown++
			slot.UnknownCount++
		}
		count, err := s.repo.CandidateCount(ctx, item.ID)
		if err != nil {
			return Settlement{}, err
		}
		slot.CandidateCount += count
	}
	for _, slot := range bySlot {
		sort.Strings(slot.DecisionIDs)
		if slot.PlannedQuota > 0 {
			rate := float64(slot.CandidateCount) / float64(slot.PlannedQuota)
			slot.FillRate = &rate
		}
		slot.NextQuota = slot.PlannedQuota - slot.CandidateCount
		if slot.NextQuota < 0 {
			slot.NextQuota = 0
		}
		report.Slots = append(report.Slots, *slot)
	}
	sort.Slice(report.Slots, func(i, j int) bool {
		if report.Slots[i].SeriesID == report.Slots[j].SeriesID {
			return report.Slots[i].SlotID < report.Slots[j].SlotID
		}
		return report.Slots[i].SeriesID < report.Slots[j].SeriesID
	})
	return report, nil
}

// WriteSettlement emits both required JSON and Markdown reports. It never
// writes generation results directly; those already went through Repository.
func (s *Service) WriteSettlement(ctx context.Context, planID, directory string) ([]string, error) {
	report, err := s.Settlement(ctx, planID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(directory) == "" {
		return nil, Invalid("REPORT_DIR_REQUIRED", "结算目录不能为空")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}
	name := safeFilename(planID)
	jsonPath := filepath.Join(directory, "nightrun-"+name+"-report.json")
	mdPath := filepath.Join(directory, "nightrun-"+name+"-report.md")
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(jsonPath, append(raw, '\n'), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(mdPath, []byte(renderMarkdown(report)), 0o644); err != nil {
		return nil, err
	}
	return []string{jsonPath, mdPath}, nil
}

func renderMarkdown(report Settlement) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# 夜跑结算 %s\n\n", report.PlanID)
	fmt.Fprintf(&out, "- 状态：%s\n- 总数：%d\n- 成功：%d\n- 失败：%d\n- 未知：%d\n- 自动 selected：%d\n- 修改 20261129：%t\n\n", report.Status, report.Total, report.Succeeded, report.Failed, report.Unknown, report.AutoSelected, report.HistoryModified)
	out.WriteString("| series | slot | 决策 | 配额 | 成功 | 失败 | 未知 | 候选 | 填充率 | 下轮建议 |\n|---|---|---|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, slot := range report.Slots {
		fill := "null"
		if slot.FillRate != nil {
			fill = fmt.Sprintf("%.2f", *slot.FillRate)
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %d | %d | %d | %d | %d | %s | %d |\n", slot.SeriesID, slot.SlotID, strings.Join(slot.DecisionIDs, ","), slot.PlannedQuota, slot.SucceededCount, slot.FailedCount, slot.UnknownCount, slot.CandidateCount, fill, slot.NextQuota)
	}
	out.WriteString("\n## 人工复核\n\n")
	for _, warning := range report.Warnings {
		fmt.Fprintf(&out, "- %s\n", warning)
	}
	return out.String()
}

func safeFilename(value string) string {
	var out strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			out.WriteRune(r)
		} else {
			out.WriteByte('_')
		}
	}
	if out.Len() == 0 {
		return "plan"
	}
	return out.String()
}
