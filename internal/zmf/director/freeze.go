package director

// P3 freeze / approve layer.
//
// A plan may only be frozen after a human approved it. Freeze writes the
// canonical plan to plans/{date}/B{n}/frozen_plan.json plus a same-named
// .sha256 file, then immediately re-reads both and verifies the hash. A mismatch
// deletes the half-written files and returns an error.
//
// Once frozen, every modification path returns 409 plan_frozen. The night run
// reads the frozen snapshot only and never calls the cloud.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FrozenInfo is what Freeze reports back.
type FrozenInfo struct {
	Path   string
	SHA256 string
}

// Approve writes approved_by='human'. It is called only from DirectorAPI's
// approve handler, i.e. a user page action. No internal path (Plan, Freeze,
// resolveAdded) calls it.
func (s *Service) Approve(planID string) error {
	plan, err := loadPlanRow(s.db, planID)
	if err != nil {
		return err
	}
	frozen, _, err := s.FrozenState(plan.PlanID)
	if err != nil {
		return err
	}
	if frozen {
		return ErrPlanFrozen
	}
	now := s.now().UTC().Format(TimeLayout)
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE zmf_director_plans
		SET approved_at = ?, approved_by = 'human' WHERE plan_id = ?`, now, plan.PlanID)
	if err != nil {
		return fmt.Errorf("director: 写入审核状态失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("director: 读取审核结果失败: %w", err)
	}
	if affected == 0 {
		return ErrPlanNotFound
	}
	return nil
}

// Freeze writes and verifies the immutable snapshot. It refuses unapproved
// plans and already frozen plans.
func (s *Service) Freeze(planID string) (FrozenInfo, error) {
	plan, err := loadPlanRow(s.db, planID)
	if err != nil {
		return FrozenInfo{}, err
	}
	if plan.ApprovedBy != ApprovedByHuman {
		return FrozenInfo{}, ErrPlanNotApproved
	}
	path, err := s.frozenPath(plan)
	if err != nil {
		return FrozenInfo{}, err
	}
	if _, statErr := os.Stat(path); statErr == nil {
		return FrozenInfo{}, ErrPlanFrozen
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return FrozenInfo{}, fmt.Errorf("director: 检查冻结状态失败: %w", statErr)
	}

	jobs, err := loadJobs(s.db, plan.PlanID)
	if err != nil {
		return FrozenInfo{}, err
	}
	planJSON, planSHA, err := encodePlan(plan.PlanID, plan.BatchDate, plan.WorldID, jobs)
	if err != nil {
		return FrozenInfo{}, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return FrozenInfo{}, fmt.Errorf("director: 创建快照目录失败: %w", err)
	}
	shaPath := path + ".sha256"

	if err := os.WriteFile(path, planJSON, 0o644); err != nil {
		return FrozenInfo{}, fmt.Errorf("director: 写入冻结快照失败: %w", err)
	}
	if err := os.WriteFile(shaPath, []byte(planSHA+"\n"), 0o644); err != nil {
		removeFrozen(path)
		return FrozenInfo{}, fmt.Errorf("director: 写入哈希文件失败: %w", err)
	}

	// Re-read immediately; a mismatch means the write did not land intact.
	written, err := os.ReadFile(path)
	if err != nil {
		removeFrozen(path, shaPath)
		return FrozenInfo{}, fmt.Errorf("director: 重读冻结快照失败: %w", err)
	}
	sum := sha256.Sum256(written)
	got := hex.EncodeToString(sum[:])
	if got != planSHA {
		removeFrozen(path, shaPath)
		return FrozenInfo{}, fmt.Errorf("director: 冻结快照哈希不一致: 期望 %s 实际 %s", planSHA, got)
	}
	shaBytes, err := os.ReadFile(shaPath)
	if err != nil {
		removeFrozen(path, shaPath)
		return FrozenInfo{}, fmt.Errorf("director: 重读哈希文件失败: %w", err)
	}
	if strings.TrimSpace(string(shaBytes)) != got {
		removeFrozen(path, shaPath)
		return FrozenInfo{}, fmt.Errorf("director: 哈希文件内容与快照不一致")
	}

	s.mu.Lock()
	_, err = s.db.Exec(`UPDATE zmf_director_plans
		SET plan_json = ?, plan_sha256 = ?, total_jobs = ? WHERE plan_id = ?`,
		string(planJSON), planSHA, len(jobs), plan.PlanID)
	s.mu.Unlock()
	if err != nil {
		removeFrozen(path, shaPath)
		return FrozenInfo{}, fmt.Errorf("director: 更新计划哈希失败: %w", err)
	}
	return FrozenInfo{Path: path, SHA256: got}, nil
}

// FrozenState reports whether the snapshot exists and where it lives.
func (s *Service) FrozenState(planID string) (bool, string, error) {
	plan, err := loadPlanRow(s.db, planID)
	if err != nil {
		return false, "", err
	}
	path, err := s.frozenPath(plan)
	if err != nil {
		return false, "", err
	}
	if _, statErr := os.Stat(path); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return false, "", nil
		}
		return false, "", fmt.Errorf("director: 检查冻结状态失败: %w", statErr)
	}
	return true, path, nil
}

// CancelJob cancels one job. A frozen plan rejects the change with plan_frozen.
func (s *Service) CancelJob(jobID string) (Job, error) {
	job, err := s.GetJob(jobID)
	if err != nil {
		return Job{}, err
	}
	frozen, _, err := s.FrozenState(job.PlanID)
	if err != nil {
		return Job{}, err
	}
	if frozen {
		return Job{}, ErrPlanFrozen
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`UPDATE zmf_director_jobs SET status = ? WHERE job_id = ?`,
		JobCancelled, job.JobID); err != nil {
		return Job{}, fmt.Errorf("director: 取消题目失败: %w", err)
	}
	job.Status = JobCancelled
	return job, nil
}

func (s *Service) frozenPath(plan Plan) (string, error) {
	index, err := batchIndexFor(s.db, plan)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "plans", plan.BatchDate, fmt.Sprintf("B%d", index), "frozen_plan.json"), nil
}

func removeFrozen(paths ...string) {
	for _, path := range paths {
		_ = os.Remove(path)
	}
}

// Runner executes a frozen batch. It holds a cloud handle only as a tripwire:
// the frozen-run path must never call it.
type Runner struct {
	db      *sql.DB
	dataDir string
	cloud   *Client
}

// NewRunner builds a frozen-batch runner.
func NewRunner(db *sql.DB, dataDir string, cloud *Client) *Runner {
	return &Runner{db: db, dataDir: dataDir, cloud: cloud}
}

// CloudCalls returns how many cloud calls the runner has caused. A correct run
// keeps this at zero forever.
func (r *Runner) CloudCalls() int64 {
	if r.cloud == nil {
		return 0
	}
	return r.cloud.CallCount()
}

// RunResult is what a frozen run read from disk.
type RunResult struct {
	PlanID     string
	Jobs       []Job
	FrozenPath string
	SHA256     string
}

// Run reads only the frozen snapshot; it never touches the cloud client.
func (r *Runner) Run(ctx context.Context, planID string) (RunResult, error) {
	_ = ctx
	plan, err := loadPlanRow(r.db, planID)
	if err != nil {
		return RunResult{}, err
	}
	index, err := batchIndexFor(r.db, plan)
	if err != nil {
		return RunResult{}, err
	}
	path := filepath.Join(r.dataDir, "plans", plan.BatchDate, fmt.Sprintf("B%d", index), "frozen_plan.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return RunResult{}, fmt.Errorf("director: 夜跑读取冻结快照失败: %w", err)
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != plan.PlanSHA256 {
		return RunResult{}, fmt.Errorf("director: 夜跑冻结快照哈希不一致")
	}
	var payload planPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return RunResult{}, fmt.Errorf("director: 解析冻结快照失败: %w", err)
	}
	return RunResult{
		PlanID:     plan.PlanID,
		Jobs:       jobsFromRecords(payload.Jobs),
		FrozenPath: path,
		SHA256:     got,
	}, nil
}
