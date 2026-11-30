// Package importbatch imports the immutable 20261129 acceptance ledger into
// the local store. It reads the source CSV only; it never writes back to it.
package importbatch

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

// AcceptanceSample is a lossless row from samples-public.csv. VerdictZH is
// retained as source evidence but is not used for classification because the
// public ledger contains damaged Chinese text in that column.
type AcceptanceSample = store.AcceptanceSample

type PlanCounts struct {
	Total, Selected, Backup, Rejected, Null int
}

type Summary struct {
	Total    int
	Rated    int
	Plans    map[string]PlanCounts
	Verdicts map[string]int
}

var RequiredColumns = []string{
	"plan", "id", "graph", "run_id", "pair_id", "variant", "verdict", "verdict_zh", "title", "seed",
	"width", "height", "contact_sheet", "contact_sheet_url", "source_ref", "image_filename",
	"image_sha256", "completed_at", "source_image", "source_asset_id", "prompt_sha256",
}

func ReadCSV(path string) ([]AcceptanceSample, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	for i := range header {
		header[i] = strings.TrimPrefix(header[i], "\ufeff")
	}
	indices := map[string]int{}
	for i, name := range header {
		if _, duplicate := indices[name]; duplicate {
			return nil, fmt.Errorf("duplicate CSV column %q", name)
		}
		indices[name] = i
	}
	for _, required := range RequiredColumns {
		if _, ok := indices[required]; !ok {
			return nil, fmt.Errorf("missing CSV column %q", required)
		}
	}
	out := []AcceptanceSample{}
	for line := 2; ; line++ {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV line %d: %w", line, err)
		}
		if len(row) != len(header) {
			return nil, fmt.Errorf("CSV line %d has %d fields, expected %d", line, len(row), len(header))
		}
		get := func(name string) string { return strings.TrimSpace(row[indices[name]]) }
		s := AcceptanceSample{
			Plan: get("plan"), ID: get("id"), Graph: get("graph"), RunID: get("run_id"), PairID: get("pair_id"),
			Variant: get("variant"), Verdict: strings.ToLower(get("verdict")), VerdictZH: get("verdict_zh"),
			Title: get("title"), Seed: get("seed"), ContactSheet: get("contact_sheet"),
			ContactSheetURL: get("contact_sheet_url"), SourceRef: get("source_ref"), ImageFilename: get("image_filename"),
			ImageSHA256: strings.ToLower(get("image_sha256")), CompletedAt: get("completed_at"),
			SourceImage: get("source_image"), SourceAssetID: get("source_asset_id"), PromptSHA256: strings.ToLower(get("prompt_sha256")),
		}
		if s.Width, err = csvInt(get("width")); err != nil {
			return nil, fmt.Errorf("CSV line %d width: %w", line, err)
		}
		if s.Height, err = csvInt(get("height")); err != nil {
			return nil, fmt.Errorf("CSV line %d height: %w", line, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func csvInt(value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid positive integer %q", value)
	}
	return n, nil
}

func Summarize(samples []AcceptanceSample) Summary {
	s := Summary{Plans: map[string]PlanCounts{}, Verdicts: map[string]int{}}
	for _, row := range samples {
		p := s.Plans[row.Plan]
		p.Total++
		switch row.Verdict {
		case "selected":
			p.Selected++
		case "backup":
			p.Backup++
		case "rejected":
			p.Rejected++
		case "null":
			p.Null++
		}
		s.Plans[row.Plan] = p
		s.Verdicts[row.Verdict]++
	}
	s.Total = len(samples)
	for _, p := range s.Plans {
		s.Rated += p.Total - p.Null
	}
	return s
}

var ExpectedPlans = map[string]PlanCounts{
	"X1":      {Total: 30, Selected: 16, Backup: 6, Rejected: 6, Null: 2},
	"X2":      {Total: 54, Selected: 14, Backup: 5, Rejected: 35},
	"X3":      {Total: 120, Selected: 5, Backup: 7, Rejected: 108},
	"X4":      {Total: 23, Rejected: 23},
	"X6":      {Total: 160, Selected: 4, Backup: 1, Rejected: 154, Null: 1},
	"X7":      {Total: 10, Selected: 4, Backup: 4, Rejected: 2},
	"Y_PROBE": {Total: 9, Rejected: 9},
}

// ValidateAcceptance rejects a partial, relabeled, or duplicate ledger before
// any database transaction begins.
func ValidateAcceptance(samples []AcceptanceSample) error {
	if len(samples) != 406 {
		return fmt.Errorf("acceptance ledger has %d rows, expected 406", len(samples))
	}
	ids, runs, images := map[string]bool{}, map[string]bool{}, map[string]bool{}
	summary := Summarize(samples)
	if summary.Verdicts["selected"] != 43 || summary.Verdicts["backup"] != 23 || summary.Verdicts["rejected"] != 337 || summary.Verdicts["null"] != 3 || summary.Rated != 403 {
		return fmt.Errorf("acceptance verdict totals do not match 43/23/337/3: %+v", summary.Verdicts)
	}
	if len(summary.Plans) != len(ExpectedPlans) {
		return fmt.Errorf("acceptance plan count is %d, expected 7", len(summary.Plans))
	}
	for plan, want := range ExpectedPlans {
		if got := summary.Plans[plan]; got != want {
			return fmt.Errorf("plan %s counts %+v, expected %+v", plan, got, want)
		}
	}
	for i, row := range samples {
		if row.ID == "" || row.RunID == "" || row.ImageSHA256 == "" || row.PromptSHA256 == "" {
			return fmt.Errorf("row %d lacks id/run_id/image_sha256/prompt_sha256", i+1)
		}
		if ids[row.ID] || runs[row.RunID] || images[row.ImageSHA256] {
			return fmt.Errorf("row %d duplicates id/run_id/image_sha256", i+1)
		}
		ids[row.ID], runs[row.RunID], images[row.ImageSHA256] = true, true, true
		if row.Width <= 0 || row.Height <= 0 {
			return fmt.Errorf("row %d has invalid dimensions", i+1)
		}
		switch row.Verdict {
		case "selected", "backup", "rejected", "null":
		default:
			return fmt.Errorf("row %d has invalid verdict %q", i+1, row.Verdict)
		}
		if _, ok := ExpectedPlans[row.Plan]; !ok {
			return fmt.Errorf("row %d has unexpected plan %q", i+1, row.Plan)
		}
	}
	return nil
}
