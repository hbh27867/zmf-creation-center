package nightrun

import (
	"sort"
	"strings"
)

// PlanAggregate is intentionally keyed by series x slot, never by plan/item.
type PlanAggregate struct {
	SeriesID        string `json:"series_id"`
	SlotID          string `json:"slot_id"`
	PlannedOutputs  int    `json:"planned_outputs"`
	LedgerRows      int    `json:"ledger_rows"`
	DoneOutputs     int    `json:"done_outputs"`
	AcceptedOutputs int    `json:"accepted_outputs"`
	SubmittingRows  int    `json:"submitting_rows"`
	Selected        int    `json:"selected"`
}

func AggregatePlans(plans []Plan, ledger []PlanAggregate) []PlanAggregate {
	byKey := map[string]*PlanAggregate{}
	for _, plan := range plans {
		for _, item := range plan.Items {
			key := item.SeriesID + "\x00" + item.SlotID
			row := byKey[key]
			if row == nil {
				row = &PlanAggregate{SeriesID: item.SeriesID, SlotID: item.SlotID}
				byKey[key] = row
			}
			row.PlannedOutputs += item.Quota
			if plan.QuotaUnit == QuotaUnitGroup {
				row.PlannedOutputs += item.Quota
			} // one base + one refine output per group
			if item.State == Submitting {
				row.SubmittingRows++
			}
		}
	}
	for _, row := range ledger {
		key := row.SeriesID + "\x00" + row.SlotID
		target := byKey[key]
		if target == nil {
			copy := row
			byKey[key] = &copy
			continue
		}
		target.LedgerRows += row.LedgerRows
		target.DoneOutputs += row.DoneOutputs
		target.AcceptedOutputs += row.AcceptedOutputs
		target.Selected += row.Selected
	}
	out := make([]PlanAggregate, 0, len(byKey))
	for _, row := range byKey {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SeriesID != out[j].SeriesID {
			return strings.Compare(out[i].SeriesID, out[j].SeriesID) < 0
		}
		return strings.Compare(out[i].SlotID, out[j].SlotID) < 0
	})
	return out
}
