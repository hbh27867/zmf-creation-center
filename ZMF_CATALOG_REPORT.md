# ZMF_CATALOG_REPORT — 图鉴迁移与双轨对照

日期：2026-12-01。HEAD：`a23866e`（tag `zmf-catalog-v3`）。状态：**阶段 0–3 完成**。阶段 2 按用户决定新增 v3-3（v3-1 规则：production 门槛 + 建筑专名移 curation_notes），正式库已删除 v3-2；闸门采用白名单口径（2 个既有红）。

## 1. 阶段 0 统计

见 `ZMF_CATALOG_GAP.md`。摘要：

- 源：`zmf-data.js`，`04b90f96…f2212a7`，1,707,747 字节，VERSION `ZMF-R4-candidate`
- 条数：STYLES 63 / COLORS 170 / LAYOUTS 123 / SCENES 175 / RECIPES 259 / LAMP 170 键 / COMPGUIDE 123 键
- RECIPES：259 个 ID 全列在 GAP；style 分 ZM 75 / X25 78 / P01 19 / V626 7 / 空 58 / 其它 22；color 259 条全部不在 C-37…C-42；layout 222 条不在 ZL-001…ZL-010；style 184 条不以 ZM- 开头
- SCENES：13 个 series（最大 44）；顶层 prompt_moss 83、variants 内 98、无 prompt_moss 92
- zmf_spec：100 条，style/color/layout/recipe 非空 100%，scene_id 0%
- 硬停三项均未触发

## 2. 阶段 1（legacy 层）— 已落地

| 项 | 实测 |
|---|---|
| 各 track 行数 | style 63 / color 170 / layout 123 / scene 175 / recipe 259 / lamp 170 / compguide 123 = **1083** |
| 源哈希 | `04b90f96c0f2a8396fcfef4f0df2b3ce65de49afc236b0c9a20a1a678f2212a7` |
| 幂等 | 重复导入 0 新增（`TestLegacyCatalogImportIsIdempotent`） |
| 只读 | `/api/zmf/legacy/**` 非 GET 返回 405（`TestLegacyCatalogWriteEndpointsReturnMethodNotAllowed`） |
| 参考库 | `not_for_production=true`，生产路径 403 `E_CATALOG_NOT_PRODUCTION`（`TestProductionRejectsBuiltinReferenceLibraryLayouts`） |
| ResolveLegacy | `internal/zmf/catalog/legacy.go:176` 存在 |

测试 5/5 PASS：`TestLegacyCatalogTrackCountsMatchStage0`、`TestLegacyCatalogPayloadsMatchSourceCanonicalJSON`、`TestLegacyCatalogImportIsIdempotent`、`TestLegacyCatalogWriteEndpointsReturnMethodNotAllowed`、`TestProductionRejectsBuiltinReferenceLibraryLayouts`。

## 3. 阶段 2（v3 层）— 已按本命令规则落地（v3-3）

| 项 | 实测 |
|---|---|
| 映射表 action 计数（v3-3） | kept 274 / merged 191 / cleaned 26 / dropped 592，合计 1083，legacy 无遗漏 |
| v3 卡（正式库只剩 v3-3） | 65：style 25（**production 2：ZM-R2-C sources=6、ZM-R2-Y sources=4；probe 23**）、lamp 6、layout 10、scene_family 18、series_template 1、subject 5 |
| v3-2 | 按用户指示已从正式库删除：v3 65 行 + map 1083 行；代码路径与临时库测试保留 |
| origin | derived 54 / manual 11 |
| 手工条目 | SUB-SG-01…05、SF-SG-01…05 均在，origin=manual、status=probe |
| ST-SG-01 | lamp `C-40`、style `ZM-R2-C`（**fallback=true**，原因「ZM-R2-L 清洗后为 probe 或 traits 为空」）、scene_family_ids SF-SG-01…05、slot_template default15、slot_layouts 不含 ZL-007 |
| 人工回写 | **0 条**：正式库没有被命令所指的 2026-11-29 验收批表，`selected_n/total_n` 全 0，不猜 |

测试 7/7 PASS（同上 7 条）+ 新增 v3-3 3 条 PASS：`TestV3_3MapAndDeterminism`、`TestV3_3StyleStatusUsesSourcesGate`、`TestV3_3TracksAndTemplate`。`TestV3_2StylesNeverReachProduction` 继续在临时库上验证 v3-2 代码路径；正式库已无 v3-2 数据。

## 4. 阶段 3（双轨与对照）— 已落地

| 项 | 实测 |
|---|---|
| catalog_mode | 存在旁表 `zmf_spec_catalog`（保持 zmf_spec 25 列契约）；归因按 mode + 模板哈希分段 |
| 对照计划 | 90 条 = A 45（legacy_recipe）+ B 45（v3）；每槽 3 条；未提交任何出图任务 |
| dry-run | `docs/zmf-ported/ZMF_AB_DRYRUN.json`：90 草稿、45 对；hero_subject/hero_action、参考图哈希、seed、workflow_template_sha256 成对一致 |
| 盲审 | 预标注响应剥离 catalog_mode/recipe_id/template_id（`TestPreLabelResponseOmitsCatalogMode`） |
| control_recipe_ids 空 | 422（`TestControlPlanRequiresHumanRecipeSelection`） |
| 归因分段 | 两 mode 各自成段、分母不合并（`TestAttributionStatsKeepSeparateCatalogModeDenominators`） |
| 图鉴页 | legacy / v3 / 参考库 三标签已分离；参考库无“锁入世界观”按钮 |

测试 5/5 PASS：`TestControlPlanHas90DraftsInPairedArms`、`TestControlPlanPairsShareReferenceAndSeed`、`TestControlPlanSharesTemplateAndSubjectAcrossArms`、`TestControlPlanRequiresHumanRecipeSelection`、`TestPreLabelResponseOmitsCatalogMode`（另有归因与状态接口两条同组通过）。

## 5. 测试结果与 go test 摘要

- 命令要求的 17 条：阶段 1 的 5 条、阶段 2 的 7 条、阶段 3 的 5 条 **全部存在且 PASS**；另加 v3-3 的 3 条硬断言 **PASS**（共 20 条）。
- 全量：`go vet ./...` 通过；`go test ./...` **32 包 ok、2 包 FAIL**：
  - `TestV2SeriesH3AndNightRunIntegration`（`h3_primary_required`）
  - `TestSlotAndReasonAssetsMatchContracts`（原因图 15→16）
  - 两者为既有冲突，未改测试。
- 闸门口径按用户决定采用白名单：除上述 2 个既有红外全绿。

## 6. 未完成项及原因

1. 阶段 2 第 12 条人工回写未做：等你提供 2026-11-29 验收批位置。
2. v3-1 未进正式库（只有临时库测试用到），按需再导。
3. 阶段 3 的 A 臂配方仍需你填 `control_recipe_ids`。

## 7. 留给你的人工事项

a. 从 259 条 RECIPES 里挑 A 臂配方，填 `control_recipe_ids`（清单见 `ZMF_CATALOG_GAP.md` 第 3 节）。
b. 过一遍清洗后的 ZM 风格卡 traits，确认没有清洗坏（当前 22 张 review_pending）。
c. 过一遍 5 个主体（SUB-SG-01…05）与 5 个场景族（SF-SG-01…05），要改指出条目。
d. 打开图鉴页确认 legacy / v3 / 参考库 三标签分开（已实现，地址 `http://127.0.0.1:18578/#atlas`）。
e. 确认 `ZMF_AB_DRYRUN.json` 同槽位两臂的参考图与种子一致（已程序校验 45 对 0 不一致）。
