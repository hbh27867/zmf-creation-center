package nightrun

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Artifact source states. An unknown source must never be read as "nothing is
// missing": that is exactly the misreport P7 recorded when the ComfyUI output
// directory was not configured.
const (
	ArtifactsKnown   = "known"
	ArtifactsUnknown = "unknown"
)

// ReconcileReport is the read-only comparison between the frozen plan and what
// actually landed on disk. It never changes a task status: reconciliation is an
// observation, and the decision to retry belongs to a human.
type ReconcileReport struct {
	PlanID           string   `json:"plan_id"`
	Planned          int      `json:"planned"`
	Completed        int      `json:"completed"`
	Failed           int      `json:"failed"`
	Unknown          int      `json:"unknown"`
	Skipped          int      `json:"skipped"`
	Queued           int      `json:"queued"`
	MissingArtifacts []string `json:"missing_artifacts"`
	OrphanArtifacts  []string `json:"orphan_artifacts"`
	// Missing and Orphan are state markers: "known" when the artifact source
	// directory was resolved, "unknown" when it was not.
	Missing string `json:"missing"`
	Orphan  string `json:"orphan"`
}

// ReconcileArtifacts is Reconcile with an explicit "is the artifact source
// known" flag. When the source is unknown the status counts are still reported,
// but missing / orphan are marked "unknown" and the artifact lists stay empty,
// so an empty list can never be misread as "nothing is missing".
func (s *RunStore) ReconcileArtifacts(ctx context.Context, planID string, outputDir string, sourceKnown bool) (ReconcileReport, error) {
	if sourceKnown {
		report, err := s.Reconcile(ctx, planID, outputDir)
		if err != nil {
			return ReconcileReport{}, err
		}
		report.Missing, report.Orphan = ArtifactsKnown, ArtifactsKnown
		return report, nil
	}
	if err := validateID(planID, "plan_id"); err != nil {
		return ReconcileReport{}, err
	}
	tasks, err := s.Tasks(ctx, planID)
	if err != nil {
		return ReconcileReport{}, err
	}
	report := ReconcileReport{
		PlanID:  planID,
		Planned: len(tasks),
		Missing: ArtifactsUnknown,
		Orphan:  ArtifactsUnknown,
	}
	for _, task := range tasks {
		switch task.Status {
		case TaskDone:
			report.Completed++
		case TaskFailed:
			report.Failed++
		case TaskUnknown:
			report.Unknown++
		case TaskSkipped:
			report.Skipped++
		case TaskQueued:
			report.Queued++
		}
	}
	return report, nil
}

// Reconcile compares zmf_run_tasks with the files under outputDir.
//
//   - a done task whose output_path is empty or missing on disk is reported as a
//     missing artifact;
//   - an image file in outputDir that no task claims is reported as an orphan;
//   - nothing is written, no status is transitioned.
func (s *RunStore) Reconcile(ctx context.Context, planID string, outputDir string) (ReconcileReport, error) {
	if err := validateID(planID, "plan_id"); err != nil {
		return ReconcileReport{}, err
	}
	if strings.TrimSpace(outputDir) == "" {
		return ReconcileReport{}, Invalid("INVALID_INPUT", "产物目录不能为空")
	}
	tasks, err := s.Tasks(ctx, planID)
	if err != nil {
		return ReconcileReport{}, err
	}

	report := ReconcileReport{
		PlanID:  planID,
		Planned: len(tasks),
		Missing: ArtifactsKnown,
		Orphan:  ArtifactsKnown,
	}
	claimed := make(map[string]struct{}, len(tasks))
	for _, task := range tasks {
		switch task.Status {
		case TaskDone:
			report.Completed++
		case TaskFailed:
			report.Failed++
		case TaskUnknown:
			report.Unknown++
		case TaskSkipped:
			report.Skipped++
		case TaskQueued:
			report.Queued++
		}
		if strings.TrimSpace(task.OutputPath) == "" {
			if task.Status == TaskDone {
				report.MissingArtifacts = append(report.MissingArtifacts, task.IdemKey)
			}
			continue
		}
		absolute, err := filepath.Abs(task.OutputPath)
		if err != nil {
			report.MissingArtifacts = append(report.MissingArtifacts, task.IdemKey)
			continue
		}
		claimed[absolute] = struct{}{}
		if _, err := os.Stat(absolute); err != nil {
			if os.IsNotExist(err) {
				report.MissingArtifacts = append(report.MissingArtifacts, task.IdemKey)
				continue
			}
			return ReconcileReport{}, fmt.Errorf("检查产物失败: %w", err)
		}
	}

	entries, err := os.ReadDir(outputDir)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return ReconcileReport{}, fmt.Errorf("读取产物目录失败: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !isImageFile(entry.Name()) {
			continue
		}
		absolute, err := filepath.Abs(filepath.Join(outputDir, entry.Name()))
		if err != nil {
			continue
		}
		if _, ok := claimed[absolute]; !ok {
			report.OrphanArtifacts = append(report.OrphanArtifacts, entry.Name())
		}
	}

	sort.Strings(report.MissingArtifacts)
	sort.Strings(report.OrphanArtifacts)
	return report, nil
}

func isImageFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return true
	}
	return false
}
