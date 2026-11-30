# NIGHT_PLAN — 2026-12-01 夜间施工

- 第一行状态：RUNNING（源树已提交 `65c3263`，W1 已启动）
- BASE：`632d964201ac451a702d8b7f4295fc55a95822ae`（main，tag `zmf-v2.1`）
- 开工：2026-12-01 02:42；硬截止：2026-12-01 14:42（12h），到点强制收尾
- SRC：`65c3263ac67b6f6417db1d507bf427b4bbf647f0`（2026-12-01 02:5x 提交，15 文件，工作树干净，范围 `d9598636..SRC` 共 7 个提交）
- 本树：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main`
- 源树（只读）：`C:\tmp_zmf\zmf_clean_review_20261129`，分支 `fix/zmf-v21-candidate`

## 开工前置条件（不满足不起 W1）

1. 源树 15 个未提交文件（含未跟踪 `client/internal/zmf/profile/template.go`、`template_test.go`）已 commit，HEAD ≠ `cdef942`，且不 push。C0 把新 sha 记为本文件 SRC：
   - SRC：`65c3263ac67b6f6417db1d507bf427b4bbf647f0`（已验证：`git status` 为空，范围 7 个提交）
2. 若 SRC 仍为 `cdef942` 或源树 `git status` 非空，W1 不启动，写 `HALT_C0.md`。

## 闸门偏差（用户 2026-12-01 批准）

- 原方案要求 `go test ./...` 全绿。本树有 2 个**基线已知红**，按红线不改测试，闸门改为白名单：
  - `internal/server`：`TestV2SeriesH3AndNightRunIntegration`（`h3_primary_required`）
  - `internal/zmf/catalog`：`TestSlotAndReasonAssetsMatchContracts`（原因图 15→16）
- 判定：除这两个包外全部 `ok` 即视为通过；白名单红项写进 `MERGE_LOG.md` 与 `NIGHT_SUMMARY.md`。
- 其余包一旦新增红项，按原方案处理（REJECTED / HALTED）。

## 波次与分支

| 波 | 谁 | 分支 | worktree | 启动条件 |
|---|---|---|---|---|
| 1 | W1 合并 | `night/w1-merge` | `..\zmf-wt-w1` | SRC 已提交 |
| 2 | W2 后端修补 | `night/w2-fix` | `..\zmf-wt-w2` | 闸门 1 合并完成（BASE2） |
| 2 | W3 图鉴前端 | `night/w3-atlas` | `..\zmf-wt-w3` | 同上；复核视图等 `handoff/API_CONTRACT.md` |
| 2 | W4 审片前端 | `night/w4-review` | `..\zmf-wt-w4` | 同上 |
| 3 | R 验收 | 无（只读 main） | 无 | W2/W3/W4 合并完成或 T+8h |

## 文件写权限（硬边界，越界整分支 REJECTED）

- W1：`internal/zmf/**`、`internal/server/zmf_*.go`、迁移文件、`docs/zmf-ported/**`、`ZMF_MERGE_GAP.md`
- W2：`internal/zmf/**`、`internal/server/zmf_*.go`、迁移文件（编号 ≥ main 最大 +10）、`handoff/API_CONTRACT.md`
- W3：`web/js/views/v2-atlas.js`、`v2-atlas-core.js`、`v2-world.js`、对应 `*.test.js`、`ZMF_UI_GAP.md` 的 W3 节
- W4：`web/js/views/v2-review.js`、`v2-nightrun.js` 或 `v2-quota.js`（二选一）、`v2-today.js`、新建 `v2-ab-summary.js`、对应 `*.test.js`、`ZMF_UI_GAP.md` 的 W4 节
- 所有工作者可写：`handoff/heartbeat/<代号>.log`、`handoff/DONE_<代号>.md`、`handoff/HALT_<代号>.md`、`handoff/test-output/`
- 禁止触碰：`web/js/views/canvas.js`、`web/js/palette.js`（顶层）、`web/js/views/palette.js`、`web/js/app.js`、`web/index.html`、`web/js/v2-api.js`、`internal/desktop/**`、任何 `*_test.go` 的既有期望

## 环境与命令

- Go：`export PATH=/c/tmp_zmf/toolchains/go/bin:$PATH`
- Go 测试：`go vet ./...`；`go test -count=1 ./...`
- JS 测试：`node --test web/js/*.test.js web/js/views/*.test.js`（当前 89 条）
- 端口与运行时：各 worker 不启动服务；如需 mock 服务，必须 `ZMF_HOME` 指向独立临时目录

## 预筛结论（C0 已核对，写给 W1/W2）

- 源树无冻结参数越界：`profile.go` 只做工作流字节 CRLF→LF 归一化；`spec.go` 加 `catalog_mode` 校验与 `age_rule=adult` 负向词；未提交的 `jobs/zmf.go` 只写 `WorkflowTemplateSHA256`。未发现把 `seed` 写进 `SemanticSignature` 或给 binding 加 `ratio`。
- `zmf-data.js` 在源树 `handraw-skill/gallery/zmf-data.js`（`client/` 之外），SHA-256 = `04b90f96c0f2a8396fcfef4f0df2b3ce65de49afc236b0c9a20a1a678f2212a7`。W1 必须原样复制到 `docs/zmf-ported/zmf-data.js`，否则 R 的验收项 4a 必红。
- 本树前端已有 v2.1 实现（`v2-atlas.js` 308 行、`v2-review.js` 562 行）。W3/W4 是**在现有实现上叠加**，不得推倒重写；与方案冲突时以现有交互为准并在 DONE 里注明。

## 红线（全员）

不 push；不出图；不启动夜跑；不提交 H3；不改 2026-11-29 ledger；不升级依赖；不改既有测试期望；不加 `t.Skip`；不恢复账号/发布/社区/更新/遥测；页面人工判定只能由点击写入，不预填、不自动保存、不代填；工作区用独立 `ZMF_HOME`。

## 监控

C0 每 30 分钟读 `handoff/heartbeat/*.log`；45 分钟无心跳标 STALLED，不重启不接管。异常写 `MERGE_LOG.md`。
