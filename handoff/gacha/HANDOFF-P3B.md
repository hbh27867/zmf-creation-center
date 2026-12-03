STAGE: P3.5
TAG_EXPECTED: zmf-gacha-p3b
HEAD_BEFORE: 7717decf64c5e4e5a642e374035a8776f6be3195
FILES_ADDED: internal/zmf/gene/extract_spec.go (410) internal/zmf/gene/extract_vision.go (229) internal/zmf/gene/extract_queue.go (308) internal/zmf/gene/extract_test.go (540) ZMF_GACHA_P3B_REPORT.md (278)
FILES_MODIFIED: 无
TESTS_ADDED: 8 (T-P3B-01..T-P3B-08)
GATE_OUTPUT: vet=exit 0 零输出 | gene=14 pass/0 fail/0 skip | full=37 包 ok, 0 FAIL
CROSS_STAGE_RERUN: P1 六条 6/6 pass
REDLINE_DIFF: `git diff --name-only -- go.mod go.sum internal/server internal/nightrun internal/zmf/pool internal/zmf/director internal/zmf/compile web zmf-data.js` → 空
DEVIATIONS: 见报告第 7 节共 15 条；核心：spec_json 现状与文档分段不符故设 SpecSource 注入端口（真实适配器留 P6）、palette/post 不落键（32 槽位→30 键）、6 个默认值取 center/single/key_light/none/medium/[]、视觉模式未上传图片字节、HTTP 路由留 P6
ORCHESTRATOR_NOTES: 编排者独立变异（视觉开关判定改为恒假）确认 TestVisionRequiresOptIn 精确 FAIL，已还原复跑 14/14 全绿
NEXT_PRECONDITION: HEAD=zmf-gacha-p3b, 树干净, vet 与全仓 37 包全绿
BLOCKERS: 无
