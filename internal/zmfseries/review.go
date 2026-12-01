package zmfseries

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const PlatformSafetyReason = "平台安全风险"

type ReviewHistory struct {
	ID           string    `json:"id"`
	CandidateID  string    `json:"candidate_id"`
	Action       string    `json:"action"`
	BeforeJSON   string    `json:"before_json"`
	AfterJSON    string    `json:"after_json"`
	ReviewerType string    `json:"reviewer_type"`
	CreatedAt    time.Time `json:"created_at"`
}

type ReviewSample struct {
	CandidateID string `json:"candidate_id"`
	ImageID     string `json:"image_id"`
	Image       string `json:"image"`
}

type SampleResult struct {
	CandidateID string `json:"candidate_id"`
	Verdict     string `json:"verdict"`
}

type SampleReport struct {
	BatchID        string  `json:"batch_id"`
	SampleCount    int     `json:"sample_count"`
	Overturned     int     `json:"overturned"`
	OverturnRate   float64 `json:"overturn_rate"`
	Warning        string  `json:"warning"`
	OriginalHidden bool    `json:"original_hidden"`
}

type ReviewMetadataStore interface {
	ReviewImageMetadata(context.Context, string) (scope, orientation, batch, path, sha string, err error)
}

type ReviewStore interface {
	AppendReview(context.Context, ReviewHistory) error
	LatestReview(context.Context, string) (ReviewHistory, error)
	ReviewBatch(context.Context, string) ([]SlotCandidate, error)
	SaveSampleReport(context.Context, SampleReport) error
}

type ReviewQueueItem struct {
	Candidate  SlotCandidate `json:"candidate"`
	SeriesID   string        `json:"series_id"`
	SeriesName string        `json:"series_name"`
	Slot       ShotSlot      `json:"slot"`
	Reference  string        `json:"reference_image_id,omitempty"`
}

type ReviewQueue struct {
	Cohort  string            `json:"cohort"`
	Items   []ReviewQueueItem `json:"items"`
	Triage  []ReviewQueueItem `json:"triage"`
	Pending int               `json:"pending"`
}

func candidateCohort(c SlotCandidate) string {
	if c.Orientation == OrientationPortrait {
		return "portrait"
	}
	if c.Scope == "probe" {
		return "probe"
	}
	return "main"
}

func productionLandscape(c SlotCandidate) bool {
	return (c.Scope == "" || c.Scope == "production") && (c.Orientation == "" || c.Orientation == OrientationLandscape)
}

func (s *Service) hydrateCandidate(ctx context.Context, c *SlotCandidate) {
	if c.Scope == "" {
		c.Scope = "production"
	}
	if c.Orientation == "" {
		c.Orientation = OrientationLandscape
	}
	if store, ok := s.repo.(ReviewMetadataStore); ok && (c.BatchID == "" || c.File == "") {
		scope, orientation, batch, path, sha, err := store.ReviewImageMetadata(ctx, c.ImageID)
		if err == nil {
			c.Scope, c.Orientation, c.BatchID, c.File, c.ImageSHA256 = scope, orientation, batch, path, sha
		}
	}
}

func (s *Service) ReviewQueue(ctx context.Context, seriesID, cohort string) (*ReviewQueue, error) {
	if cohort == "" {
		cohort = "main"
	}
	if cohort != "main" && cohort != "probe" && cohort != "portrait" {
		return nil, invalid("invalid_cohort", "cohort", "队列必须是 main/probe/portrait")
	}
	worlds, err := s.ListSeries(ctx)
	if err != nil {
		return nil, err
	}
	queue := &ReviewQueue{Cohort: cohort, Items: []ReviewQueueItem{}, Triage: []ReviewQueueItem{}}
	for _, world := range worlds {
		if seriesID != "" && world.ID != seriesID {
			continue
		}
		slots, err := s.slots(ctx, world.ID)
		if err != nil {
			return nil, err
		}
		for _, slot := range slots {
			candidates, err := s.repo.ListCandidates(ctx, slot.ID)
			if err != nil {
				return nil, repositoryError(err)
			}
			for i := range candidates {
				s.hydrateCandidate(ctx, &candidates[i])
				c := candidates[i]
				if candidateCohort(c) != cohort {
					continue
				}
				if c.Verdict != "" && c.Verdict != VerdictNull {
					continue
				}
				if cohort != "main" && c.Verdict == VerdictNull {
					continue
				}
				item := ReviewQueueItem{Candidate: c, SeriesID: world.ID, SeriesName: world.Name, Slot: *slot, Reference: slot.PrimaryImageID}
				if c.TriagePass && c.Verdict == "" {
					queue.Items = append(queue.Items, item)
				} else {
					queue.Triage = append(queue.Triage, item)
				}
				if c.Verdict == "" {
					queue.Pending++
				}
			}
		}
	}
	sort.Slice(queue.Items, func(i, j int) bool { return queue.Items[i].Candidate.ID < queue.Items[j].Candidate.ID })
	return queue, nil
}

func (s *Service) recordReview(ctx context.Context, before, after *SlotCandidate) error {
	store, ok := s.repo.(ReviewStore)
	if !ok {
		return nil
	}
	rawBefore, _ := json.Marshal(before)
	rawAfter, _ := json.Marshal(after)
	history := ReviewHistory{ID: newID("review"), CandidateID: after.ID, Action: "save", BeforeJSON: string(rawBefore), AfterJSON: string(rawAfter), ReviewerType: "human_request", CreatedAt: s.now().UTC()}
	if err := store.AppendReview(ctx, history); err != nil {
		return err
	}
	if after.BatchID != "" {
		_, err := s.ExportReviewBatch(ctx, after.BatchID)
		return err
	}
	return nil
}

// RevealCandidate returns the full candidate plus its slot/series context for
// the post-verdict detail view. The identity fields it exposes are withheld
// by the blind queue; before a human verdict has been recorded the candidate
// conflicts so a blind reviewer can never learn the arm or slot identity.
func (s *Service) RevealCandidate(ctx context.Context, candidateID string) (*ReviewQueueItem, error) {
	candidate, err := s.repo.GetCandidate(ctx, candidateID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if strings.TrimSpace(candidate.Verdict) == "" {
		return nil, conflict("verdict_not_recorded", "候选尚未写入人工判定，不能揭晓身份信息")
	}
	slot, err := s.repo.GetSlot(ctx, candidate.SlotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	series, err := s.repo.GetSeries(ctx, slot.SeriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	s.hydrateCandidate(ctx, candidate)
	return &ReviewQueueItem{
		Candidate:  *candidate,
		SeriesID:   series.ID,
		SeriesName: series.Name,
		Slot:       *slot,
		Reference:  slot.PrimaryImageID,
	}, nil
}

func (s *Service) UndoReview(ctx context.Context, seriesID, candidateID string) (*SlotCandidate, error) {
	store, ok := s.repo.(ReviewStore)
	if !ok {
		return nil, invalid("undo_unavailable", "candidate_id", "当前存储不支持撤销留痕")
	}
	history, err := store.LatestReview(ctx, candidateID)
	if err != nil {
		return nil, repositoryError(err)
	}
	var before SlotCandidate
	if err := json.Unmarshal([]byte(history.BeforeJSON), &before); err != nil {
		return nil, err
	}
	slot, err := s.repo.GetSlot(ctx, before.SlotID)
	if err != nil {
		return nil, repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return nil, missing("候选", candidateID)
	}
	if err := s.repo.PutCandidate(ctx, &before); err != nil {
		return nil, repositoryError(err)
	}
	after, _ := json.Marshal(before)
	return &before, store.AppendReview(ctx, ReviewHistory{ID: newID("review"), CandidateID: candidateID, Action: "undo", BeforeJSON: history.AfterJSON, AfterJSON: string(after), ReviewerType: "human_request", CreatedAt: s.now().UTC()})
}

var reviewCSVHeader = []string{"file", "image_sha256", "series_id", "slot_no", "scope", "orientation", "triage_pass", "verdict", "reject_reasons", "series_check", "series_check_reason", "motion_check", "motion_check_reason", "null_note", "reviewed_at"}

func (s *Service) ExportReviewBatch(ctx context.Context, batchID string) (string, error) {
	if strings.TrimSpace(batchID) == "" {
		return "", invalid("batch_id_required", "batch_id", "导出台账必须指定 batch_id")
	}
	store, ok := s.repo.(ReviewStore)
	if !ok {
		return "", nil
	}
	candidates, err := store.ReviewBatch(ctx, batchID)
	if err != nil {
		return "", err
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "zmf-client", "exports")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "review_ledger_"+safeFilePart(batchID)+".csv")
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	writer := csv.NewWriter(file)
	_ = writer.Write(reviewCSVHeader)
	for _, c := range candidates {
		slot, _ := s.repo.GetSlot(ctx, c.SlotID)
		_ = writer.Write([]string{c.File, c.ImageSHA256, slot.SeriesID, fmt.Sprintf("%02d", slot.SlotNo), c.Scope, c.Orientation, fmt.Sprint(c.TriagePass), c.Verdict, strings.Join(c.RejectReasons, "|"), c.SeriesCheck.Status, c.SeriesCheck.Reason, c.MotionCheck.Status, c.MotionCheck.Reason, c.NullNote, c.UpdatedAt.UTC().Format(time.RFC3339)})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		file.Close()
		return "", err
	}
	return path, file.Close()
}

func safeFilePart(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, value)
}

func (s *Service) SampleRejected(ctx context.Context, batchID string) ([]ReviewSample, *SampleReport, error) {
	if strings.TrimSpace(batchID) == "" {
		return nil, nil, invalid("batch_id_required", "batch_id", "抽样必须指定 batch_id")
	}
	store, ok := s.repo.(ReviewStore)
	if !ok {
		return nil, nil, invalid("sampling_unavailable", "batch_id", "当前存储不支持抽样")
	}
	all, err := store.ReviewBatch(ctx, batchID)
	if err != nil {
		return nil, nil, err
	}
	rejected := []SlotCandidate{}
	for _, c := range all {
		if c.Scope == "production" && c.Verdict == VerdictRejected {
			rejected = append(rejected, c)
		}
	}
	rand.New(rand.NewSource(time.Now().UnixNano())).Shuffle(len(rejected), func(i, j int) { rejected[i], rejected[j] = rejected[j], rejected[i] })
	count := len(rejected) * 5 / 100
	if count < 20 {
		count = 20
	}
	if count > len(rejected) {
		count = len(rejected)
	}
	out := make([]ReviewSample, 0, count)
	for _, c := range rejected[:count] {
		out = append(out, ReviewSample{CandidateID: c.ID, ImageID: c.ImageID, Image: c.File})
	}
	return out, &SampleReport{BatchID: batchID, SampleCount: count, OriginalHidden: true}, nil
}

func (s *Service) SaveSampleResults(ctx context.Context, batchID string, results []SampleResult) (*SampleReport, error) {
	if strings.TrimSpace(batchID) == "" {
		return nil, invalid("batch_id_required", "batch_id", "保存抽样结果必须指定 batch_id")
	}
	if len(results) == 0 {
		return nil, invalid("empty_sample", "results", "抽样结果不能为空")
	}
	store, ok := s.repo.(ReviewStore)
	if !ok {
		return nil, invalid("sampling_unavailable", "batch_id", "当前存储不支持抽样")
	}
	all, err := store.ReviewBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	eligible := map[string]bool{}
	for _, c := range all {
		if c.Scope == "production" && c.Verdict == VerdictRejected {
			eligible[c.ID] = true
		}
	}
	report := &SampleReport{BatchID: batchID, SampleCount: len(results), OriginalHidden: true}
	seen := map[string]bool{}
	for _, result := range results {
		if !eligible[result.CandidateID] {
			return nil, invalid("invalid_sample_candidate", "candidate_id", "抽样候选不属于该批次的生产淘汰记录")
		}
		if seen[result.CandidateID] {
			return nil, invalid("duplicate_sample_candidate", "candidate_id", "同一候选不能重复提交抽样结果")
		}
		if result.Verdict != VerdictRejected && result.Verdict != VerdictSelected && result.Verdict != VerdictBackup {
			return nil, invalid("invalid_sample_verdict", "verdict", "抽样复核必须是 selected/backup/rejected")
		}
		seen[result.CandidateID] = true
		if result.Verdict == VerdictSelected || result.Verdict == VerdictBackup {
			report.Overturned++
		}
	}
	report.OverturnRate = float64(report.Overturned) / float64(report.SampleCount)
	if report.OverturnRate > 0.20 {
		report.Warning = "red"
	} else if report.OverturnRate >= 0.10 {
		report.Warning = "yellow"
	}
	if err := store.SaveSampleReport(ctx, *report); err != nil {
		return nil, err
	}
	return report, nil
}

func (s *Service) H3Eligible(ctx context.Context, seriesID, slotID, imageID string) error {
	slot, err := s.repo.GetSlot(ctx, slotID)
	if err != nil {
		return repositoryError(err)
	}
	if slot.SeriesID != seriesID {
		return missing("槽位", slotID)
	}
	if slot.PrimaryImageID != imageID {
		return invalid("h3_primary_required", "image_id", "H3 只接受人工主选图片")
	}
	candidates, err := s.repo.ListCandidates(ctx, slotID)
	if err != nil {
		return repositoryError(err)
	}
	for _, c := range candidates {
		if c.ImageID == imageID && c.Verdict == VerdictSelected && c.SeriesCheck.Status == CheckPass && c.MotionCheck.Status == CheckPass {
			return nil
		}
	}
	return invalid("h3_review_required", "image_id", "H3 要求人工 selected 且一致性、可动性双检通过")
}

type ReviewSummary struct {
	Slots           []SlotReviewSummary `json:"slots"`
	Verdicts        map[string]int      `json:"verdicts"`
	Ratios          map[string]float64  `json:"ratios"`
	BatchWarnings   map[string]string   `json:"batch_warnings,omitempty"`
	Total           int                 `json:"total"`
	Unattributed    int                 `json:"unattributed"`
	MotionRisk      int                 `json:"motion_risk"`
	SeriesMismatch  int                 `json:"series_mismatch"`
	MissingSelected []int               `json:"missing_selected"`
}

type SlotReviewSummary struct {
	SlotNo   int `json:"slot_no"`
	Selected int `json:"selected"`
	Backup   int `json:"backup"`
}

func (s *Service) ReviewSummary(ctx context.Context, seriesID string) (*ReviewSummary, error) {
	slots, err := s.slots(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	out := &ReviewSummary{Slots: []SlotReviewSummary{}, Verdicts: map[string]int{"selected": 0, "backup": 0, "rejected": 0, "null": 0, "pending": 0}, Ratios: map[string]float64{}, MissingSelected: []int{}}
	for _, slot := range slots {
		all, err := s.repo.ListCandidates(ctx, slot.ID)
		if err != nil {
			return nil, repositoryError(err)
		}
		row := SlotReviewSummary{SlotNo: slot.SlotNo}
		for _, c := range all {
			s.hydrateCandidate(ctx, &c)
			if !productionLandscape(c) {
				continue
			}
			verdict := c.Verdict
			if verdict == "" {
				verdict = "pending"
			}
			out.Verdicts[verdict]++
			if verdict != "null" {
				out.Total++
			}
			if verdict == "selected" {
				row.Selected++
			}
			if verdict == "backup" {
				row.Backup++
			}
			if verdict == "rejected" && len(c.RejectReasons) == 0 {
				out.Unattributed++
			}
			if c.Risk == RiskMotion {
				out.MotionRisk++
			}
			if c.Risk == RiskSeries {
				out.SeriesMismatch++
			}
		}
		if row.Selected == 0 {
			out.MissingSelected = append(out.MissingSelected, slot.SlotNo)
		}
		out.Slots = append(out.Slots, row)
	}
	for key, count := range out.Verdicts {
		if key == VerdictNull {
			out.Ratios[key] = 0
			continue
		}
		out.Ratios[key] = rate(count, out.Total)
	}
	if warnings, ok := s.repo.(interface {
		ReviewBatchWarnings(context.Context) (map[string]string, error)
	}); ok {
		if out.BatchWarnings, err = warnings.ReviewBatchWarnings(ctx); err != nil {
			return nil, repositoryError(err)
		}
	}
	return out, nil
}

func (s *Service) RerunDraft(ctx context.Context, seriesID string) ([]QuotaItem, error) {
	slots, err := s.slots(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	items := []QuotaItem{}
	for _, slot := range slots {
		candidates, err := s.repo.ListCandidates(ctx, slot.ID)
		if err != nil {
			return nil, repositoryError(err)
		}
		for i := range candidates {
			if !productionLandscape(candidates[i]) {
				candidates[i].Verdict = VerdictNull
			}
		}
		decision, err := CalculateSlotDecision(candidates, DefaultQuotaConfig())
		if err != nil {
			return nil, err
		}
		if decision.Decision == DecisionFilled || decision.Decision == DecisionRelock {
			continue
		}
		quota := decision.RequestedQuota
		if quota == 0 {
			quota = DefaultQuotaConfig().FillingQuota
		}
		items = append(items, QuotaItem{SeriesID: seriesID, SlotID: slot.ID, SlotNo: slot.SlotNo, Decision: decision.Decision, RequestedQuota: quota, Quota: quota, Stats: decision.Stats, Reason: decision.Reason})
	}
	return items, nil
}
