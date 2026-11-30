package zmfseries

import "sort"

const (
	AttributionByRecipe = "byrecipe"
	AttributionByStyle  = "bystyle"
	AttributionByColor  = "bycolor"
	AttributionByLayout = "bylayout"
	AttributionByScene  = "byscene"
	AttributionBySeries = "byseries"
	AttributionBySlot   = "byslot"
)

var attributionDimensions = []string{
	AttributionByRecipe, AttributionByStyle, AttributionByColor, AttributionByLayout,
	AttributionByScene, AttributionBySeries, AttributionBySlot,
}

// AttributionRecord is the denormalized read model required for attribution.
// Null/pending verdicts are intentionally retained by storage but excluded by
// BuildAttribution from every rate denominator.
type AttributionRecord struct {
	Verdict       string   `json:"verdict"`
	RejectReasons []string `json:"reject_reasons,omitempty"`
	Recipe        string   `json:"recipe,omitempty"`
	Style         string   `json:"style,omitempty"`
	Color         string   `json:"color,omitempty"`
	Layout        string   `json:"layout,omitempty"`
	Scene         string   `json:"scene,omitempty"`
	Series        string   `json:"series,omitempty"`
	Slot          string   `json:"slot,omitempty"`
	WorkflowHash  string   `json:"workflow_hash,omitempty"`
	PoolRevision  string   `json:"pool_revision,omitempty"`
}

type AttributionBucket struct {
	Selected      int            `json:"selected"`
	Backup        int            `json:"backup"`
	Rejected      int            `json:"rejected"`
	Total         int            `json:"total"`
	SelectionRate float64        `json:"selection_rate"`
	CandidateRate float64        `json:"candidate_rate"`
	Reasons       map[string]int `json:"reasons"`
}

type AttributionSegment struct {
	WorkflowHash string                                  `json:"workflow_hash"`
	PoolRevision string                                  `json:"pool_revision"`
	Dimensions   map[string]map[string]AttributionBucket `json:"dimensions"`
}

type attributionKey struct {
	workflowHash string
	poolRevision string
}

// BuildAttribution never merges different workflow_hash + pool_revision pairs.
// Empty verdicts and null are not decisions and therefore do not enter totals.
func BuildAttribution(records []AttributionRecord) []AttributionSegment {
	segments := map[attributionKey]map[string]map[string]*AttributionBucket{}
	for _, record := range records {
		verdict := record.Verdict
		if verdict == "alternate" {
			verdict = VerdictBackup
		}
		if verdict != VerdictSelected && verdict != VerdictBackup && verdict != VerdictRejected {
			continue
		}
		key := attributionKey{workflowHash: record.WorkflowHash, poolRevision: record.PoolRevision}
		dimensions := segments[key]
		if dimensions == nil {
			dimensions = map[string]map[string]*AttributionBucket{}
			for _, dimension := range attributionDimensions {
				dimensions[dimension] = map[string]*AttributionBucket{}
			}
			segments[key] = dimensions
		}
		values := map[string]string{
			AttributionByRecipe: record.Recipe,
			AttributionByStyle:  record.Style,
			AttributionByColor:  record.Color,
			AttributionByLayout: record.Layout,
			AttributionByScene:  record.Scene,
			AttributionBySeries: record.Series,
			AttributionBySlot:   record.Slot,
		}
		for _, dimension := range attributionDimensions {
			value := values[dimension]
			if value == "" {
				value = "unknown"
			}
			bucket := dimensions[dimension][value]
			if bucket == nil {
				bucket = &AttributionBucket{Reasons: map[string]int{}}
				dimensions[dimension][value] = bucket
			}
			bucket.Total++
			switch verdict {
			case VerdictSelected:
				bucket.Selected++
			case VerdictBackup:
				bucket.Backup++
			case VerdictRejected:
				bucket.Rejected++
				for _, reason := range record.RejectReasons {
					if reason != "" {
						bucket.Reasons[reason]++
					}
				}
			}
		}
	}
	keys := make([]attributionKey, 0, len(segments))
	for key := range segments {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		switch {
		case keys[i].workflowHash != keys[j].workflowHash:
			// Records without a workflow hash are an unattributed tail, not a segment.
			if keys[i].workflowHash == "" {
				return false
			}
			if keys[j].workflowHash == "" {
				return true
			}
			return keys[i].workflowHash < keys[j].workflowHash
		default:
			return keys[i].poolRevision < keys[j].poolRevision
		}
	})
	out := make([]AttributionSegment, 0, len(keys))
	for _, key := range keys {
		segment := AttributionSegment{
			WorkflowHash: key.workflowHash, PoolRevision: key.poolRevision,
			Dimensions: map[string]map[string]AttributionBucket{},
		}
		for _, dimension := range attributionDimensions {
			buckets := map[string]AttributionBucket{}
			for value, bucket := range segments[key][dimension] {
				copy := *bucket
				if copy.Total > 0 {
					copy.SelectionRate = float64(copy.Selected) / float64(copy.Total)
					copy.CandidateRate = float64(copy.Selected+copy.Backup) / float64(copy.Total)
				}
				buckets[value] = copy
			}
			segment.Dimensions[dimension] = buckets
		}
		out = append(out, segment)
	}
	return out
}
