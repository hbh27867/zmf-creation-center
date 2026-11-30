# DONE_W2

- 模式：**核对**。四项修补（模板哈希、v3-2 清洗、主体对齐、状态审计）随 W1 合并进入本树，W2 未重写代码。
- 分支：`night/w2-fix`（HEAD `a7f11e7`），已合并 main：`d5fc380`
- 唯一代码改动：`docs/zmf-ported/zmf-data.js` 恢复源字节 `04b90f96…f2212a7`（W1 的副本被行尾规范化为 `5573bd…`，导致导入行 `source_sha256` 错误）

## 规范化替换清单（`internal/zmf/profile/template.go`）

必选：`76.value`（正向）、`26.text`（负向）、`16.seed`、`276.noise_seed`、`437.filename_prefix`、`407.filename_prefix`
可选：`419.image`（参考图；无参考图工作流跳过）
节点按 id 升序、键排序、紧凑 JSON、LF。steps/CFG/sampler/scheduler/模型引用不替换。

## 数字

- 模板哈希：默认工作流 `8ab2349c…e03499`；模型 profile hash `a2668dd4…c3ff`；工作流文件 `92a233d9…009d3`
- legacy 导入：1083 行 = style 63 + color 170 + layout 123 + scene 175 + recipe 259 + lamp 170 + compguide 123（与源报告一致）
- v3 状态（style 轨）：
  - v3-1：probe 23、production 2（v3-1 保留，符合“不删”）
  - v3-2：probe 3、review_pending 22、**production 0**
- dry-run：90 草稿 = A 45 + B 45；45 对槽位匹配；45 对 hero_subject/hero_action 全同；45 对 workflow_template_sha256 全同；45 对 reference_sha256 与 seed 全同；与已存 `ZMF_AB_DRYRUN.json` 逐字节一致
- 406 批回算：未执行（未提供 2026-11-29 ledger 输入目录）；台账哈希列保持 `pre_template_hash`，属信息项不属错误

## 测试

- 修补 5 组：`TestWorkflowTemplateHashIgnoresVariableInputs`、`TestControlPlan{90Drafts,PairsShareReference,TemplateAndSubject,CatalogMode}`、`TestV3_2StylesNeverReachProduction`、`TestStyleStatusRequiresReasonAndWritesSingleLog`、`TestStyleReview…`、`TestPreLabelResponseOmitsCatalogMode`、`TestAttributionStatsKeepSeparateCatalogModeDenominators` —— 全绿
- 全量：`go vet ./...` 通过；`go test ./...` 仅白名单 2 红（`TestV2SeriesH3AndNightRunIntegration`、`TestSlotAndReasonAssetsMatchContracts`）
- 输出：`handoff/test-output/W2_a7f11e7.txt`

## 未完成

无（406 回算按上面说明未执行）。
