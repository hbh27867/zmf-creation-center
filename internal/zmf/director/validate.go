package director

// P3 anti-embellish validation.
//
// The cloud is allowed to propose a director plan, but it may not invent
// elements. added must be empty; if it is not, the batch is rewritten at most
// MaxRewriteAttempts times and then the offending jobs are cancelled. Every
// source card must exist in the active pool. seed_count is clamped and the
// whole batch is capped at MaxBatchImages generated images.

import (
	"context"
	"encoding/json"
	"fmt"
)

// ClampSeedCount maps seed_count into [1,4]; 0 and negatives become 2.
func ClampSeedCount(n int) int {
	if n <= 0 {
		return DefaultSeedCount
	}
	if n > MaxSeedPerJob {
		return MaxSeedPerJob
	}
	if n < MinSeedPerJob {
		return MinSeedPerJob
	}
	return n
}

// CapBatch keeps a prefix whose seed_count sum does not exceed MaxBatchImages.
func CapBatch(jobs []Job) []Job {
	total := 0
	for i := range jobs {
		if total+jobs[i].SeedCount > MaxBatchImages {
			return jobs[:i]
		}
		total += jobs[i].SeedCount
	}
	return jobs
}

// normalizeJobs validates sources, clamps seeds and caps the batch. It runs on
// the first answer and on every rewrite answer.
func (s *Service) normalizeJobs(jobs []Job) ([]Job, error) {
	for i := range jobs {
		if err := s.validateSources(jobs[i]); err != nil {
			return nil, err
		}
		jobs[i].SeedCount = ClampSeedCount(jobs[i].SeedCount)
		if jobs[i].Status == "" {
			jobs[i].Status = JobPending
		}
	}
	return CapBatch(jobs), nil
}

// validateSources rejects any non-empty source reference that is not an active
// card. Empty references mean "not sourced" and are allowed.
func (s *Service) validateSources(job Job) error {
	for _, ref := range job.sourceRefs() {
		if ref == "" {
			continue
		}
		if _, err := s.cards.ActiveCard(ref); err != nil {
			return fmt.Errorf("%w: %s", ErrInvalidSource, ref)
		}
	}
	return nil
}

func (j Job) sourceRefs() []string {
	return []string{j.AnchorCardID, j.SubjectSource, j.CostumeSource, j.BackgroundSource, j.CompositionSource}
}

// resolveAdded rewrites a batch while any job still carries added elements.
// After MaxRewriteAttempts rewrites, remaining offenders become cancelled.
func (s *Service) resolveAdded(ctx context.Context, request PlanRequest, jobs []Job) ([]Job, error) {
	for attempt := 0; attempt < MaxRewriteAttempts; attempt++ {
		if !hasAdded(jobs) {
			return jobs, nil
		}
		payload, err := json.Marshal(rewritePayload{
			Request:  request,
			Jobs:     toCloudJobs(jobs),
			Rejected: addedIndexes(jobs),
		})
		if err != nil {
			return nil, fmt.Errorf("director: 编码重写请求失败: %w", err)
		}
		content, err := s.cloudClientChat(ctx, directorRewritePrompt, string(payload))
		if err != nil {
			return nil, err
		}
		rewritten, err := ParseResponse(content)
		if err != nil {
			return nil, err
		}
		rewritten, err = s.normalizeJobs(rewritten)
		if err != nil {
			return nil, err
		}
		jobs = rewritten
	}
	for i := range jobs {
		if len(jobs[i].Added) > 0 {
			jobs[i].Status = JobCancelled
		}
	}
	return jobs, nil
}

type rewritePayload struct {
	Request  PlanRequest `json:"request"`
	Jobs     []cloudJob  `json:"jobs"`
	Rejected []int       `json:"rejected_indexes"`
}

func hasAdded(jobs []Job) bool {
	for _, job := range jobs {
		if len(job.Added) > 0 {
			return true
		}
	}
	return false
}

func addedIndexes(jobs []Job) []int {
	indexes := make([]int, 0)
	for i, job := range jobs {
		if len(job.Added) > 0 {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

func toCloudJobs(jobs []Job) []cloudJob {
	out := make([]cloudJob, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, cloudJob{
			Title:             job.Title,
			AnchorCardID:      job.AnchorCardID,
			SubjectSource:     job.SubjectSource,
			CostumeSource:     job.CostumeSource,
			BackgroundSource:  job.BackgroundSource,
			CompositionSource: job.CompositionSource,
			LockedLayers:      nonNilStrings(job.LockedLayers),
			Action:            job.Action,
			AllowedEnv:        nonNilStrings(job.AllowedEnv),
			Added:             nonNilStrings(job.Added),
			StoryShort:        job.StoryShort,
			SeedCount:         job.SeedCount,
		})
	}
	return out
}
