package director

// P8 任务一：冻结题目的只读出口。
//
// 编译步骤要拿到「人工确认过的那一版题目」，所以这里只读冻结快照并校验哈希，
// 绝不回退到数据库里的可变行，也不写任何东西。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

// FrozenJobs returns the jobs of a frozen plan, read from the frozen snapshot
// only. A plan that is not frozen, or whose snapshot hash no longer matches the
// stored one, is refused instead of silently compiling a different batch.
func (s *Service) FrozenJobs(planID string) ([]Job, error) {
	plan, err := loadPlanRow(s.db, planID)
	if err != nil {
		return nil, err
	}
	frozen, path, err := s.FrozenState(planID)
	if err != nil {
		return nil, err
	}
	if !frozen {
		return nil, ErrPlanNotApproved
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("director: 读取冻结快照失败: %w", err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != plan.PlanSHA256 {
		return nil, fmt.Errorf("director: 冻结快照哈希不一致")
	}
	var payload planPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("director: 解析冻结快照失败: %w", err)
	}
	return jobsFromRecords(payload.Jobs), nil
}
