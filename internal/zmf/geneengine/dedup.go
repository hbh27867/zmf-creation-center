package geneengine

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
)

// Seed bounds mirror the director layer: one to four images per job.
const (
	MaxSeedPerJob    = 4
	DefaultSeedCount = 2
)

// SeedTask is one locally expanded draw task. The idempotency key is
// {job_id}#s{seed}, which is unique inside a job and stable across runs.
type SeedTask struct {
	JobID          string
	Seed           uint32
	IdempotencyKey string
}

// ExpandSeeds expands one job into count tasks with distinct seeds.
//
// The base seed is derived from the job id by SHA-256, so the same job always
// produces the same seeds: the expansion is idempotent without storing any
// state. count is clamped to [1, MaxSeedPerJob]; 0 or negative becomes
// DefaultSeedCount.
func ExpandSeeds(job Job, count int) []SeedTask {
	switch {
	case count < 1:
		count = DefaultSeedCount
	case count > MaxSeedPerJob:
		count = MaxSeedPerJob
	}
	base := seedBase(job.JobID)
	tasks := make([]SeedTask, 0, count)
	for index := 0; index < count; index++ {
		seed := base + uint32(index)
		tasks = append(tasks, SeedTask{
			JobID:          job.JobID,
			Seed:           seed,
			IdempotencyKey: fmt.Sprintf("%s#s%d", job.JobID, seed),
		})
	}
	return tasks
}

func seedBase(jobID string) uint32 {
	sum := sha256.Sum256([]byte("zmf-gacha-seed:" + jobID))
	return binary.BigEndian.Uint32(sum[:4])
}

// Dedup statuses.
const (
	StatusKept      = "kept"
	StatusDuplicate = CodeDuplicateRender
)

// DedupItem is one render line's de-duplication verdict. DuplicateOf is the
// index of the kept line it repeats, or -1 when the line is kept.
type DedupItem struct {
	Index       int
	Line        string
	Status      string
	DuplicateOf int
}

// Kept reports whether the item stays in the task list.
func (item DedupItem) Kept() bool { return item.Status == StatusKept }

// DedupThreshold is the character-similarity cut-off: >= 0.90 means duplicate.
const DedupThreshold = 0.90

// DedupBatch marks render lines that repeat an earlier line in the same batch.
// The first occurrence is always kept; every later line whose character
// similarity to a kept line is at or above DedupThreshold is marked
// duplicate_render and must not enter the task list.
func DedupBatch(lines []string) []DedupItem {
	items := make([]DedupItem, 0, len(lines))
	kept := make([]int, 0, len(lines))
	for index, line := range lines {
		item := DedupItem{Index: index, Line: line, Status: StatusKept, DuplicateOf: -1}
		for _, previous := range kept {
			if Similarity(strings.TrimSpace(line), strings.TrimSpace(lines[previous])) >= DedupThreshold {
				item.Status = StatusDuplicate
				item.DuplicateOf = previous
				break
			}
		}
		if item.Status == StatusKept {
			kept = append(kept, index)
		}
		items = append(items, item)
	}
	return items
}

// Similarity is one minus the rune-level Levenshtein distance divided by the
// longer length, in [0, 1]. Two empty strings are identical.
func Similarity(left, right string) float64 {
	if left == right {
		return 1
	}
	a := []rune(left)
	b := []rune(right)
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	longest := len(a)
	if len(b) > longest {
		longest = len(b)
	}
	return 1 - float64(levenshtein(a, b))/float64(longest)
}

// levenshtein is the standard two-row edit distance over runes.
func levenshtein(a, b []rune) int {
	if len(a) < len(b) {
		a, b = b, a
	}
	previous := make([]int, len(b)+1)
	current := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		previous[j] = j
	}
	for i := 1; i <= len(a); i++ {
		current[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			current[j] = minInt(
				previous[j]+1,
				current[j-1]+1,
				previous[j-1]+cost,
			)
		}
		previous, current = current, previous
	}
	return previous[len(b)]
}

func minInt(values ...int) int {
	result := values[0]
	for _, value := range values[1:] {
		if value < result {
			result = value
		}
	}
	return result
}
