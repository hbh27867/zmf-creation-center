package zmfseries

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type reviewTestRepository struct {
	*memoryRepository
	batches map[string][]SlotCandidate
	history []ReviewHistory
	reports map[string]SampleReport
}

func newReviewTestRepository() *reviewTestRepository {
	return &reviewTestRepository{memoryRepository: newMemoryRepository(), batches: map[string][]SlotCandidate{}, reports: map[string]SampleReport{}}
}

func (r *reviewTestRepository) AppendReview(_ context.Context, item ReviewHistory) error {
	r.history = append(r.history, item)
	return nil
}
func (r *reviewTestRepository) LatestReview(_ context.Context, id string) (ReviewHistory, error) {
	for i := len(r.history) - 1; i >= 0; i-- {
		if r.history[i].CandidateID == id {
			return r.history[i], nil
		}
	}
	return ReviewHistory{}, ErrNotFound
}
func (r *reviewTestRepository) ReviewBatch(_ context.Context, batchID string) ([]SlotCandidate, error) {
	return r.batches[batchID], nil
}
func (r *reviewTestRepository) SaveSampleReport(_ context.Context, report SampleReport) error {
	r.reports[report.BatchID] = report
	return nil
}

func TestReviewAProbeExcludedFromMainRatiosAndSlotDecision(t *testing.T) {
	candidates := []SlotCandidate{
		{ID: "main", Verdict: VerdictSelected, Scope: "production", Orientation: OrientationLandscape, SeriesCheck: CheckResult{Status: CheckPass}, MotionCheck: CheckResult{Status: CheckPass}},
		{ID: "probe", Verdict: VerdictRejected, Scope: "probe", Orientation: OrientationLandscape, RejectReasons: []string{"重复"}},
	}
	stats, err := calculateStats(candidates)
	if err != nil {
		t.Fatal(err)
	}
	if stats.CandidateCount != 1 || stats.SelectedCount != 1 || stats.RejectedCount != 0 {
		t.Fatalf("probe leaked into main stats: %#v", stats)
	}
	decision, err := CalculateSlotDecision(candidates, DefaultQuotaConfig())
	if err != nil || decision.Decision != DecisionTopping {
		t.Fatalf("probe changed slot decision: %#v %v", decision, err)
	}
}

func TestReviewBNullExcludedFromEveryDenominator(t *testing.T) {
	candidates := []SlotCandidate{
		{Verdict: VerdictSelected, SeriesCheck: CheckResult{Status: CheckPass}, MotionCheck: CheckResult{Status: CheckPass}},
		{Verdict: VerdictRejected, RejectReasons: []string{"重复"}},
		{Verdict: VerdictNull},
		{Verdict: VerdictNull},
	}
	stats, err := calculateStats(candidates)
	if err != nil {
		t.Fatal(err)
	}
	if stats.CandidateCount != 2 || stats.NullCount != 2 || stats.SelectedCount != 1 || stats.RejectedCount != 1 {
		t.Fatalf("null denominator leak: %#v", stats)
	}
	if got := rate(stats.ConsistencyFailures, stats.ConsistencyChecked); got != 0 {
		t.Fatalf("null changed consistency rate: %v", got)
	}
}

func TestReviewCSelectedMotionFailurePersistsBackupRisk(t *testing.T) {
	service, repo, series, slots := fixedService()
	candidate, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{SlotID: slots[0].ID, ImageID: "img-risk", TriagePass: boolPtr(true), Verdict: VerdictSelected, Consistency: dimensions(consistencyKeys, ""), Motion: dimensions(motionKeys, "pose_motion")})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetCandidate(context.Background(), candidate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Verdict != VerdictBackup || stored.Risk != RiskMotion || stored.MotionCheck.Status != CheckFail {
		t.Fatalf("downgrade not durable: %#v", stored)
	}
}

func TestReviewDRejectedWithoutAttributionWritesNothing(t *testing.T) {
	service, repo, series, slots := fixedService()
	before := len(repo.candidates)
	_, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{SlotID: slots[0].ID, ImageID: "img-reject", TriagePass: boolPtr(true), Verdict: VerdictRejected})
	var domain *Error
	if !errors.As(err, &domain) || domain.Status != 422 {
		t.Fatalf("status = %v, want 422", err)
	}
	if len(repo.candidates) != before {
		t.Fatalf("invalid rejection wrote %d records", len(repo.candidates)-before)
	}
	if _, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{SlotID: slots[0].ID, ImageID: "img-reject", TriagePass: boolPtr(true), Verdict: VerdictRejected, Unattributed: true}); err != nil {
		t.Fatal(err)
	}
}

func TestReviewFSampleHidesOriginalAndPersists25PercentRed(t *testing.T) {
	repo := newReviewTestRepository()
	all := make([]SlotCandidate, 20)
	for i := range all {
		all[i] = SlotCandidate{ID: string(rune('a' + i)), ImageID: "image-" + string(rune('a'+i)), Verdict: VerdictRejected, Scope: "production", File: "/tmp/" + string(rune('a'+i)) + ".png"}
	}
	repo.batches["batch-20"] = all
	service := NewService(repo)
	samples, report, err := service.SampleRejected(context.Background(), "batch-20")
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 20 || report.SampleCount != 20 {
		t.Fatalf("sample count = %d/%d", len(samples), report.SampleCount)
	}
	raw, _ := json.Marshal(samples)
	for _, forbidden := range []string{"verdict", "reject_reasons", "slot_id", "original"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("sample leaked %s: %s", forbidden, raw)
		}
	}
	results := make([]SampleResult, 20)
	for i := range results {
		results[i] = SampleResult{CandidateID: samples[i].CandidateID, Verdict: VerdictRejected}
		if i < 5 {
			results[i].Verdict = VerdictSelected
		}
	}
	report, err = service.SaveSampleResults(context.Background(), "batch-20", results)
	if err != nil {
		t.Fatal(err)
	}
	if report.Overturned != 5 || report.OverturnRate != 0.25 || report.Warning != "red" || repo.reports["batch-20"].Warning != "red" {
		t.Fatalf("overturn report = %#v", report)
	}
}

func TestReviewGCSVMatchesBatchAndNonHumanPathsNeverWriteHuman(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	repo := newReviewTestRepository()
	service := NewService(repo)
	series, slots, err := service.CreateSeries(context.Background(), validSeriesInput())
	if err != nil {
		t.Fatal(err)
	}
	repo.batches["batch-csv"] = []SlotCandidate{{ID: "csv-1", SlotID: slots[0].ID, ImageID: "img-csv", Verdict: VerdictRejected, Scope: "production", Orientation: OrientationLandscape, BatchID: "batch-csv", File: "image.png", ImageSHA256: "abc", RejectReasons: []string{"重复"}, UpdatedAt: time.Now().UTC()}}
	path, err := service.ExportReviewBatch(context.Background(), "batch-csv")
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(file).ReadAll()
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !reflect.DeepEqual(rows[0], reviewCSVHeader) {
		t.Fatalf("CSV rows = %#v", rows)
	}
	if rows[1][3] != "01" || rows[1][7] != "rejected" || rows[1][8] != "重复" {
		t.Fatalf("CSV verdict mismatch: %#v", rows[1])
	}
	service = NewService(repo)
	if _, err := service.ReviewCandidate(context.Background(), series.ID, CandidateReview{SlotID: slots[1].ID, ImageID: "img-human-request", TriagePass: boolPtr(true), Verdict: VerdictNull, NullNote: "human supplied"}); err != nil {
		t.Fatal(err)
	}
	for _, history := range repo.history {
		if history.ReviewerType == "human" {
			t.Fatalf("non-human path wrote human record: %#v", history)
		}
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("export path not absolute: %s", path)
	}
}
