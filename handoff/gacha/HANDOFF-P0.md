STAGE: P0
TAG_EXPECTED: zmf-gacha-p0
HEAD_BEFORE: d45ae8f15de746542591a8dfec0019213ea3388a
FILES_ADDED: internal/nightrun/model_manifest.go (420) internal/nightrun/preflight.go (483) internal/nightrun/preflight_test.go (434) ZMF_GACHA_P0_REPORT.md (227)
FILES_MODIFIED: 无
TESTS_ADDED: 7 (T-P0-01..T-P0-07)
GATE_OUTPUT: vet=exit 0 零输出 | nightrun=ok, 0 fail 0 skip（7/7 PASS） | full=34 包 ok, 0 失败（exit 0）
CROSS_STAGE_RERUN: 无
REDLINE_DIFF: `git diff --name-only -- internal/zmf/compile web zmf-data.js internal/store internal/server go.mod go.sum` → 空
DEVIATIONS: 见 ZMF_GACHA_P0_REPORT.md 第 7 节共 11 条；核心三条为：仓库无 api_graph_moss.json（改用 profile.DefaultWorkflow()+Source.APISHA256）、profile.APIGraph() 不存在、未改 Service.Start（block 由 RequirePass 返回 409，P6 接线）
ORCHESTRATOR_NOTES: 编排者把两条测试名按规格表格校正为 TestPreflightWarnHashChange / TestManifestAcceptRejectShortReason；另做独立变异验证（model_file 分支 block→warn）确认测试会红，已还原
NEXT_PRECONDITION: HEAD=zmf-gacha-p0, 树干净, vet 与全仓 34 包全绿
BLOCKERS: 无
