# MERGE_LOG

| 时间 | 代号 | 最后心跳 | 距今 | 最新 sha | 状态 | 备注 |
|---|---|---|---|---|---|---|
| 02:42 | C0 | — | — | 632d964 | PREP | BASE=632d964（tag zmf-v2.1）；等待源树提交四项修补 |
| 02:5x | C0 | — | — | 65c3263 | RUNNING | 源树 SRC=65c3263 已验证（15 文件、干净、7 提交）；worktree `..\zmf-wt-w1` 已建，W1 启动 |
| 02:5x | W1 | 启动 | 0 分钟 | 632d964 | RUNNING | 盘点→format-patch --relative=client→am --3way；白名单闸门 |
| 02:42 | W2/W3/W4 | — | — | — | WAITING | 依赖闸门 1 |
| 02:42 | R | — | — | — | WAITING | 依赖闸门 2 |

## 闸门白名单（用户批准）

- `internal/server` → `TestV2SeriesH3AndNightRunIntegration` 红，其余必须绿
- `internal/zmf/catalog` → `TestSlotAndReasonAssetsMatchContracts` 红，其余必须绿

## 闸门记录

| 时间 | 事件 | 结果 |
|---|---|---|
| 03:0x | W1 提交 `40f99de` | 移植完成，但 13 包红（CRLF/列数/节点 419） |
| 03:2x | C0 接手修正 `e7be306` | 白名单外全绿；profile hash 与工作流哈希复核通过 |
| 03:2x | 合入 W1 | main `008d7ed`，tag `zmf-merged-catalog`；越界文件 6 个（只读路由/参考库装载）接受并记录 |
| 03:10 | W2 `a7f11e7` | 核对模式；dry-run 45 对一致；zmf-data.js 恢复 `04b90f96…` |
| 03:10 | 合入 W2 | main `d5fc380` |
| 03:2x | W4 `7c5cbad` | 4 提交、99/99 JS；范围 8 文件无越界；仅扩 import 未改期望 |
| 03:2x | 合入 W4 | main 见 git log（顺序提前于 W3，因文件不重叠；记录偏差） |
| 03:2x | W3 `95c4d5f` | 4 提交、101/101 JS；范围 7 文件无越界；3 个测试文件全为新增 |
| 03:2x | 合入 W3 | main `7fec14c`；`ZMF_UI_GAP.md` 两节合并保留；jobs 计时测试偶发红，单跑 3/3 通过 |
| 03:2x | 闸门 2 收口 | 全部 MERGED；tag `zmf-ui-ab`；Go 白名单外全绿；JS 111/111 |
