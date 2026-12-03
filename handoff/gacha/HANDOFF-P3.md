STAGE: P3
TAG_EXPECTED: zmf-gacha-p3
HEAD_BEFORE: bf40974697714915af08cd0fc832a30455b1a621
FILES_ADDED: internal/zmf/director/client.go (236) internal/zmf/director/plan.go (1005) internal/zmf/director/validate.go (157) internal/zmf/director/freeze.go (258) internal/zmf/director/director_test.go (623) ZMF_GACHA_P3_REPORT.md (358)
FILES_MODIFIED: 无
TESTS_ADDED: 12 (T-P3-01..T-P3-12)
GATE_OUTPUT: vet=exit 0 零输出 | director=12 pass/0 fail/0 skip | full=37 包 ok, 0 FAIL
CROSS_STAGE_RERUN: 无
REDLINE_DIFF: `git diff --name-only -- go.mod go.sum internal/server internal/zmf/gene internal/nightrun internal/zmf/compile web zmf-data.js` → 空
DEVIATIONS: 见 ZMF_GACHA_P3_REPORT.md 第 7 节共 17 条；核心：B{n} 名次算法未定义、非 human 审核 422 与错误码表 409 冲突按任务取 422、406 按 sum(seed) 截断、新增 7 个通用码、真实 CardLookup 留 P6
ORCHESTRATOR_NOTES: 验收发现 TestDirectorSeedCountClamped 为恒真断言（拿 MaxSeedPerJob 自身当期望值，常量改 5 仍 PASS），已改为字面量 4/2，改后同一变异立即 FAIL，已还原常量并复跑全绿；记入报告 §7 第 17 条
NEXT_PRECONDITION: HEAD=zmf-gacha-p3, 树干净, vet 与全仓 37 包全绿
BLOCKERS: 无
