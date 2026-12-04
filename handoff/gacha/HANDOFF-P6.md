STAGE: P6
TAG_EXPECTED: zmf-gacha-p6
HEAD_BEFORE: d230d6a
FILES_ADDED: web/js/views/gacha.js (162) web/js/views/gacha.test.js (160) ZMF_GACHA_P6_REPORT.md
FILES_MODIFIED: web/js/app.js (+6) web/js/zmf-labels.js (+18) ZMF_GACHA_MULTIAGENT_RUNBOOK.md (状态表)
TESTS_ADDED: 6 (T-P6-01..T-P6-06)
GATE_OUTPUT: node=167 pass/0 fail（基线 161 + 6）| vet=exit 0 零输出 | go=38 包 ok, 0 FAIL
CROSS_STAGE_RERUN: 全量前端 167/167 + 全量后端 38 包（含 P0 7 / P1+P3.5 14 / P3 12 / P4 14 / P5 14）
REDLINE_DIFF: `git diff --name-only -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js internal/zmf/compile go.mod go.sum` → 空
DEVIATIONS: 见报告第 7 节共 8 条；最关键：后端路由未挂载（三页暂不可真实运行）、viewed 无判定口径、抽卡按钮未绑行为、看图页无真实图片
ORCHESTRATOR_NOTES: 变异验证去掉 is-blurred 分支后「模糊不泄露」测试 not ok，已还原并复跑 167 全绿；注释中的禁词字面量已改写避免机械扫描误判
NEXT_PRECONDITION: 收尾——挂载 P0–P5 的 API 到 internal/server mux、补 viewed 口径、补图片与抽卡按钮行为、人工过三页
BLOCKERS: 无
