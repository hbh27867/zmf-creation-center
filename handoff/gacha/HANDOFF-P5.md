STAGE: P5
TAG_EXPECTED: zmf-gacha-p5
HEAD_BEFORE: 1419e52
FILES_ADDED: internal/nightrun/scheduler.go (771) internal/nightrun/state.go (564) internal/nightrun/reconcile.go (112) internal/nightrun/scheduler_gacha_test.go (598) ZMF_GACHA_P5_REPORT.md
FILES_MODIFIED: 无
TESTS_ADDED: 12 规格 (T-P5-01..T-P5-12) + 2 附加（对账/状态机）
GATE_OUTPUT: vet=exit 0 零输出 | nightrun=ok 全绿（含 P0 七条） | full=38 包 ok, 0 FAIL
CROSS_STAGE_RERUN: P0 七条 7/7 pass
REDLINE_DIFF: `git diff --name-only -- internal/zmf/compile web zmf-data.js go.mod go.sum internal/server internal/zmf/gene internal/zmf/pool internal/zmf/director internal/zmf/geneengine internal/nightrun/preflight.go internal/nightrun/model_manifest.go internal/nightrun/preflight_test.go` → 空
DEVIATIONS: 见报告第 7 节共 13 条；最关键一条：本阶段非标准「施工→独立验收」交付，B 写完 scheduler/state 后被 429 限流中断，reconcile/测试/报告由编排者补写，缺独立第三方验收
ORCHESTRATOR_NOTES: 变异验证 DefaultMinDiskFreeBytes 2<<30→1<<20 使 TestDiskLowPausesFill 精确 FAIL，已还原；P6 前建议人工抽查本阶段
NEXT_PRECONDITION: HEAD=zmf-gacha-p5, 树干净, vet 零输出, nightrun 全绿, 全仓 38 包 ok
BLOCKERS: 无
