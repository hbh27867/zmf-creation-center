STAGE: P4
TAG_EXPECTED: zmf-gacha-p4
HEAD_BEFORE: d30f655cff1a93b6b70394453446d89e11b0c902
FILES_ADDED: internal/zmf/geneengine/merge.go (351) internal/zmf/geneengine/recompute.go (210) internal/zmf/geneengine/compile_en.go (182) internal/zmf/geneengine/dedup.go (154) internal/zmf/geneengine/engine_test.go (641) ZMF_GACHA_P4_REPORT.md (338)
FILES_MODIFIED: 无
TESTS_ADDED: 14 (T-P4-01..T-P4-14)
GATE_OUTPUT: vet=exit 0 零输出 | geneengine=14 pass/0 fail/0 skip | full=38 包 ok, 0 FAIL | compile_diff=0 字节
CROSS_STAGE_RERUN: 无
REDLINE_DIFF: `git diff --stat zmf-gacha-p3..HEAD -- internal/zmf/compile/` → 空（0 字节）
DEVIATIONS: 见报告第 7 节共 21 条；核心：①config.json 实际 23 条基线 vs 规格 22 条（取配置原文）②palette/post 无 36 key 槽位，调色板从背景层抽 HEX、post 用固定常量 ③本包自定 Job（director.Job 无 ratio）④渲染行为英文骨架+中文值 ⑤NegativeBudget=40 自定 ⑥相似度用 rune 级 Levenshtein
ORCHESTRATOR_NOTES: 验收加强 TestDedupBlocksSimilar 的下界为字面量 0.90（原为常量自比），并记录"阈值被调低"方向未覆盖的残余风险；另记录 internal/jobs 既有计时测试在全仓负载下抖动 1 次（隔离 3/3 通过，未改）
NEXT_PRECONDITION: HEAD=zmf-gacha-p4, 树干净, vet 零输出, geneengine 14 条全绿, 全仓 38 包 ok, compile diff 为空
BLOCKERS: 无
