STAGE: P1
TAG_EXPECTED: zmf-gacha-p1
HEAD_BEFORE: 423b24c6c98154303eb73506efbfdea8672b4818
FILES_ADDED: internal/zmf/gene/schema.go (378) internal/zmf/gene/store.go (592) internal/zmf/gene/schema_test.go (538) ZMF_GACHA_P1_REPORT.md (390)
FILES_MODIFIED: 无
TESTS_ADDED: 6 (T-P1-01..T-P1-06)
GATE_OUTPUT: vet=exit 0 零输出 | gene=6 pass/0 fail 0 skip | full=35 包 ok + 8 包无测试, 0 FAIL
CROSS_STAGE_RERUN: 无（P1 无前序测试）
REDLINE_DIFF: `git diff --name-only -- internal/zmf/compile internal/nightrun internal/server internal/store web zmf-data.js go.mod go.sum` → 空
DEVIATIONS: 见 ZMF_GACHA_P1_REPORT.md 第 7 节共 13 条；核心：7 个 []string 字段分配为本次判断、ratio 以"不进 ContentHash"实现可证伪语义、新增 4 个规格表未覆盖错误码、4 个 handler 无 HTTP 测试、406 候选用合成 id
ORCHESTRATOR_NOTES: 编排者做独立变异（GeneCardKeyCount 36→35）确认 TestGeneCardHasExactly36Keys 精确报错后 FAIL，已还原并复跑全绿
NEXT_PRECONDITION: HEAD=zmf-gacha-p1, 树干净, vet 与全仓 35 包全绿
BLOCKERS: 无
