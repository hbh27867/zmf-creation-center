STAGE: P2
TAG_EXPECTED: zmf-gacha-p2
HEAD_BEFORE: 416ec6a0911fd1bee8fee2fa24f49cc9c314ca27
FILES_ADDED: internal/zmf/pool/pool.go (940) internal/zmf/pool/sidecar.go (103) internal/zmf/pool/recover.go (162) internal/zmf/pool/pool_test.go (553) ZMF_GACHA_P2_REPORT.md (412)
FILES_MODIFIED: 无
TESTS_ADDED: 8 (T-P2-01..T-P2-08)
GATE_OUTPUT: vet=exit 0 零输出 | pool=8 pass/0 fail/0 skip | full=36 包 ok, 0 FAIL
CROSS_STAGE_RERUN: 无
REDLINE_DIFF: `git diff --name-only -- internal/server internal/zmf/gene internal/nightrun internal/zmf/compile internal/store web zmf-data.js go.mod go.sum` → 空
DEVIATIONS: 见 ZMF_GACHA_P2_REPORT.md 第 7 节共 16 条；核心：liked_count 首次记 0、新增 LikeCard/SetImageResolver 补规格签名装不下的入参、sidecar 无权重因子故恢复后权重按新卡重算、新增 5 个通用错误码、warning 阈值与文案为本次判断
ORCHESTRATOR_NOTES: 编排者独立变异（WeightPinnedBonus 0.5→0.0）确认 TestPinIncreasesWeight 精确 FAIL，已还原复跑全绿；B 自检 4 次变异含一次未红（外键 DSN），已按其结论改为双连接核验
NEXT_PRECONDITION: HEAD=zmf-gacha-p2, 树干净, vet 与全仓 36 包全绿
BLOCKERS: 无
