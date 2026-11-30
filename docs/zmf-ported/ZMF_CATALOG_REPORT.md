# ZMF Catalog 工程报告

日期：2026-12-01
工作树：`C:\tmp_zmf\zmf_clean_review_20261129`（分支 `fix/zmf-v21-candidate`）
基线：`d9598636b8da5475879c98b3a0cb7bfa28e406f7`
执行方式：盘点 → legacy 原样迁移 → v3 派生重构 → 双轨并存，全部本地提交，**未 push、未启动真实出图、未改任何 ledger**。

## 0. 提交与 Tag

| 阶段 | Commit | Tag |
|---|---|---|
| 阶段 1 legacy 原样迁移 | `ebb20f5` | `zmf-catalog-legacy` |
| 阶段 2 v3 派生重构 | `24ec355` | `zmf-catalog-v3` |
| 阶段 3 双轨与对照 | `39acd96` | `zmf-catalog-ab` |
| A 臂对齐 + 风格复核接口 | `efe264b` | —（追加修复，不打 tag） |
| 最终报告 | 见最新提交 | — |

每个阶段提交前 `go vet ./...` 与 `go test -count=1 ./...` 均通过，无 FAIL。测试共 **18 个**（任务书 17 个 + 风格复核接口 1 个），见第 5 节。

## 1. 阶段 0：只读盘点

- 源文件：`handraw-skill/gallery/zmf-data.js`，SHA-256 `04b90f96c0f2a8396fcfef4f0df2b3ce65de49afc236b0c9a20a1a678f2212a7`，1,707,747 字节，`VERSION=ZMF-R4-candidate`。全程只读，未改动。
- 计数：STYLES 63 / COLORS 170 / LAYOUTS 123 / SCENES 175 / RECIPES 259；LAMP 170 键；COMPGUIDE 123 键。
- 首条字段：STYLES `number,generation_name,traits,img,reference,sources,traits_raw,curation_notes`；COLORS `id,name_zh,prompt_zh,quote_zh,img,hex,samples,sources`；LAYOUTS `id,name,mechanism,full_prompt,img,keywords,sources`；SCENES `id,series,title,zmf_name,pal,batch,ref,img,prompt,sources`；RECIPES `id,series,style,color,layout,title,source,sources,themes,img,width,height,auto,status`；LAMP 值为 5 元字符串数组；COMPGUIDE 值为 Markdown 字符串。
- 配方越界：color 不在 C-37~C-42 的 259 条；layout 不在 ZL-001~ZL-010 的 222 条；style 非 `ZM-` 前缀的 184 条。`scene_id`：222 条含键、210 非空、12 显式 null、37 缺失。
- SCENES series 分布：ZM26 人工终审候选 44 / 尘世长卷 22 / 九霄神游 18 / 真人武侠秀场 18 / 诸界乱游 13 / 东方神话 12 / V626 上一期候选 11 / 妖都浮生 11 / 见字如晤 11 / 诗里·人间 6 / 壁纸级图片 4 / 市井奇想 3 / 灵动仙姿 2。顶层 `prompt_moss` 83 条，variants 98 条且 `prompt_moss` 98 条。
- v2 现状：图鉴走 `docs(kind=zmf_catalog,id=active)`，活跃池数量与源完全一致（63/170/123/175/259），无专用迁移表；`zmf_spec`/`zmf_evidence` 无五轨物理列，`recipe_id` 为 7 个计划 ID 而非 259 个配方 ID。
- 未触发硬停；`ZMF_HALT.md` 未创建。完整盘点见 `ZMF_CATALOG_GAP.md`。

## 2. 阶段 1：legacy 原样迁移

- 新表 `zmf_catalog_legacy(card_id, track, payload_json, source_sha256, source_version, imported_at)`，主键 `(card_id, track, source_sha256)`；`track` 限定七轨。
- 导入结果：**1083 行**（63+170+123+175+259+170+123），`source_sha256=04b90f96…`。
- 幂等：同 hash 二次导入 新增 0 / 跳过 1083。改 VERSION 产生新 hash 后追加 1083 行，总计 2166，`ZR2-J01` 保留两个版本。删除 1 条 recipe 的模拟新版本成功导入 1082 行且计数准确。
- 导入器不再硬编码阶段 0 数量（修复后允许未来版本增删条目），仅保留结构/ID/类型校验与 RECIPES 非空硬停。
- `ResolveLegacy(db, recipeID)` 只返回显式绑定的 style/color/layout/scene 与同源 LAMP/COMPGUIDE；缺失 `scene_id` 不推断。
- 只读保护：`/api/zmf/legacy/*` 非读方法在认证前返回 405，`Allow: GET, HEAD`。
- `reference_library`：`reference_library.json` 标记 `not_for_production=true`；`productionPack()` 统一守卫，`/api/resources/*`、画廊列表/条目/图片返回 403 `E_CATALOG_NOT_PRODUCTION`。`/files/pack/` 预览图**故意保留**（基线懒加载测试依赖，且预览图非图鉴条目）。
- 门禁修复：基线 `TestDefaultMJ45V2Profile` 因 Windows CRLF 检出导致内嵌工作流哈希漂移；仅在 `profile.Default()` 返回前归一化 CRLF→LF，未改工作流参数与测试期望。

## 3. 阶段 2：v3 派生重构

- 新表 `zmf_catalog_v3`（六轨 + status/origin/transform_version/selected_n/total_n/motion_pass_rate/workflow_hash_segment/updated_at）与 `zmf_catalog_map`（legacy→v3 血缘，action 限定 kept/cleaned/merged/dropped）。
- 转换 `transform_version=v3-1`，确定性且幂等（两次转换内容哈希一致）。
- **v3 卡 65 张**：style 25（**production 2 / probe 23**）、lamp 6、layout 10、scene_family 18（13 derived + 5 manual）、subject 5、series_template 1。
- **map 1083 行**：kept 271 / cleaned 29 / merged 191 / **dropped 592**。
- dropped 原因：color 164 条「无灯锁三元组」；lamp 164 条「无灯锁三元组」；layout 113 条「不在 ZL-001–ZL-010」；compguide 113 条「不在 ZL-001–ZL-010」；style 38 条「非 ZM- 风格」。完整 ID 列表见 `C:\tmp_zmf\zmf_v3_gate.VPKQmg\transform_stats.json` 的 `dropped` 字段。
- 风格清洗：含 `不/无/避免/禁止` 的句子移入 `style_avoid`；含人物/服饰/建筑类名词的句子移入 `curation_notes`；`generation_name` 保留并标 `not_for_prompt=true`；清洗前后 traits 均保留。**清洗较激进，25 张风格仅 2 张达到 production**，需人工复核（见清单 b）。
- 灯锁：仅 C-37~C-42，`key_light/ambient/shadow_ratio` 取 LAMP 与编译器内置表，LAMP 优先；`forbidden_drift=[]`。
- 构图：仅 ZL-001~ZL-010，`mechanism` 合并 COMPGUIDE；`slot_roles` 按任务书精确映射，ZL-001/ZL-005 为 reserve，ZL-007 `motion_suitability=low` 且不进 default15。
- 场景族：13 个 derived（按 series 聚合，`SF-01`~`SF-13`，`status=probe`，`prompt_moss` 存 `source_prompts` 不编译，`supporting_environment_pool=[]`——源数据无结构化环境字段，未从自由文本推断）。
- 手动：5 主体（SUB-SG-01~05，`age_rule=adult`，`costume_family=青绿绶带加象牙白战衣加少量金饰`）、5 场景族（SF-SG-01~05）、1 模板 ST-SG-01「青绶三国·江东帷帐」（`lamp_id=C-40`，`scene_family_ids=SF-SG-01~05`，`subject_ids=SUB-SG-01~05`，`slot_template=default15`）。全部 `origin=manual, status=probe`。
- **ST-SG-01 最终 style_id = `ZM-R2-C`**：`ZM-R2-L` 清洗后为 probe，按规则回退。
- `ResolveV3(db, series_id, slot_no)` 返回 style/lamp/layout/scene_family/subject；retired 或缺失卡返回 `E_CATALOG_NOT_PRODUCTION`。
- legacy 配方 259 条全部 map `kept`，原因「保留为 legacy 配方，待对照后决定」。

### 3.1 人工结果写回（2026-11-29 ledger，只读）

- ledger 共 **406** 条记录；**120 条**带显式 `fixed_parameters.spec` 五轨 ID，**286 条不可归因**（无 ID，未猜测）。
- **style 轨 120/120 全部命中** v3 风格卡（23 个 ID，如 ZM-R2-J 18 条、ZM-R2-C 14 条、ZM-R2-Y 12 条），`selected_n/total_n` 已写回。
- **color 轨 0 命中**：33 个 ID 全为 `CR2-*/CR3-*/CR4-*`（legacy 命名空间），**layout 轨 0 命中**：33 个 ID 全为 `LR2-*/LR3-*/LR4-*`。这些 ID 正是阶段 2 规则 drop 的对象，因此 v3 六灯/十构图的 `selected_n/total_n` 全部为 0/0。**这是预期行为，不是解析缺陷**（解析路径 `fixed_parameters.spec.{style_id,color_id,layout_id}` 已验证正确）。
- 含义：要让六灯十构图获得真实归因，需在阶段 3 的 A/B 对照中用 v3 ID 重新出图验收。

## 4. 阶段 3：双轨与对照

- `zmf_spec.catalog_mode`：`legacy_recipe | v3`，**可选字段，缺省 `legacy_recipe`**，既有 spec 与测试零改动；`insertRun` 与 `PutZMFSpec` 两条写路径均已写入。
- 归因统计 `GET /api/zmf/attribution`：按 `catalog_mode` 分段，各段独立分母（`selected/backup/rejected/null/total` + 淘汰原因计数），`merged=false`，**不跨模式合并**。
- 对照计划 `POST /api/zmf/control-plan`：`BuildControlPlan` 生成 **90 份草稿 = 15 槽 × 3 张 × 2 臂**；A 臂 `catalog_mode=legacy_recipe`（配方来自 `control_recipe_ids`），B 臂 `catalog_mode=v3`（经 ST-SG-01 与 `ResolveV3`）。配对草稿共享 `reference_sha256` 与 `seed`（`seed_base + slot*10 + index`）；两臂仅 Spec 派生源不同，编译器/负向词/参考图/seed/`age_rule` 完全一致。
- A 臂 `control_recipe_ids` 为空 → **422** `control_recipe_ids_required`，不自动猜测。
- 编译器：`age_rule=adult` 时移除 `mature woman` 负向词，无其它负向词改动。
- 预标注响应（`/api/zmf/tasks`、`/api/zmf/tasks/{id}`）剥离 `catalog_mode`/`recipe_id`/`template_id`（含 `data` 内嵌）。
- dry-run：`ZMF_AB_DRYRUN.json`（130,520 字节），90 份草稿，45 对配对 **0 不匹配**；未提交任何出图任务。A 臂当前使用 `ZR2-J01,ZR2-J02` 占位，**需人工确认或替换**（清单 a）。
- 阶段 3 被淘汰 Spec：dry-run 仅规划不编译/不裁决，**无淘汰 Spec**；对照摘要（各臂 selected/backup/rejected、已填充槽数、淘汰原因计数）将在真实 A/B 验收后由 `/api/zmf/attribution` 分段输出，本次仅给数字不给结论。

## 5. 测试结果（18/18 PASS，无 t.Skip）

| # | 阶段 | 测试 | 结果 |
|---|---|---|---|
| 1 | 1 | TestLegacyCatalogTrackCountsMatchStage0 | PASS |
| 2 | 1 | TestLegacyCatalogPayloadsMatchSourceCanonicalJSON | PASS |
| 3 | 1 | TestLegacyCatalogImportIsIdempotent | PASS |
| 4 | 1 | TestLegacyCatalogWriteEndpointsReturnMethodNotAllowed | PASS |
| 5 | 1 | TestProductionRejectsBuiltinReferenceLibraryLayouts | PASS |
| 6 | 2 | TestV3EveryLegacyEntryHasMapRow | PASS |
| 7 | 2 | TestV3TransformIsDeterministic | PASS |
| 8 | 2 | TestV3StyleTraitsExcludeNegativeMarkers | PASS |
| 9 | 2 | TestV3LampCardsAreExactlyC37toC42 | PASS |
| 10 | 2 | TestV3TenLayoutsDefault15ExcludesZL007 | PASS |
| 11 | 2 | TestV3ManualSubjectsAndSceneFamilies | PASS |
| 12 | 2 | TestV3SelectedNeverExceedsTotal | PASS |
| 13 | 3 | TestControlPlanHas90DraftsInPairedArms | PASS |
| 14 | 3 | TestControlPlanPairsShareReferenceAndSeed | PASS |
| 15 | 3 | TestControlPlanRequiresHumanRecipeSelection | PASS |
| 16 | 3 | TestPreLabelResponseOmitsCatalogMode | PASS |
| 17 | 3 | TestAttributionStatsKeepSeparateCatalogModeDenominators | PASS |
| 18 | 3+ | TestStyleReviewListsAttributedFirstAndRequiresConfirmation（复核接口，超出任务书 17 个） | PASS |

既有基线测试零修改（`control_plan_test.go` 为阶段 3 新增文件，非基线），自由画布冻结文件零 diff，未升级依赖，未改模型参数。

## 6. 未完成项与原因

1. **晨审 UI 隐藏 `catalog_mode`、图库 legacy/v3/reference_library 三分页**：本工作树 `client/web/js` 下**没有任何 ZMF 前端页面**（无引用 `/api/zmf` 或 `human_review` 的视图），无现成页面可改。已在后端做到预标注响应不含 `catalog_mode`，并提供分段归因接口；三分页需在 ZMF 前端落地时实现。
2. **v3 灯/构图轨归因为 0**：历史 ledger 只引用被 drop 的 `CR*`/`LR*` ID（见 3.1），需 A/B 真实出图后才有数据。
3. **风格清洗偏激进**：25 张仅 2 张 production，`curation_markers` 为启发式词表，需人工复核 traits。
4. **子智能体额度耗尽**：阶段 2 起由主会话单写者直接实现，保留只读核对与门禁；多智能体分工结构记录于 `C:\tmp_zmf\ZMF_CATALOG_NIGHT_TASKBOOK.md`。
5. `motion_pass_rate` 无数据来源，保持 NULL；`workflow_hash_segment` 取该卡归因记录中最常见的 `workflow_graph_sha256` 前 12 位。
6. `/files/pack/` 预览图未纳入 reference_library 守卫（基线懒加载测试依赖）。

## 7. 次日人工复核清单

- [ ] **a.** **A 臂已对齐为 `ZR2-C01~C06`**（style 同为 `ZM-R2-C`，series 尘世长卷），与 B 臂唯一差异回到派生方式；dry-run 已重导出（45 对 0 不匹配）。请确认这 6 条作为最终 A 臂，空配置保持 422。
- [ ] **b.** 风格复核：`GET /api/zmf/styles/review` 已提供左右并排（清洗前/后 traits + `style_avoid` + `curation_notes` + 阻断原因），**23 张有真实归因数据的卡排在最前**；`POST /api/zmf/styles/{id}/status` 需 `confirmed=true`，只翻 status 不碰 reviewer_type。**前端复核页尚不存在，需在 ZMF UI 落地时接入。**
  - 实测主因拆解（25 张 ZM 风格）：`sources<2` **18 张**（最大单一因素）、清洗后 traits 为空 **5 张**（其中 4 张同时 sources 不足）、两者都过 **2 张**。放宽 sources 门槛会让 18 张变 production，但仍需人工逐张确认 traits 质量。
- [ ] **c.** 复核 5 个手动主体、5 个手动场景族与 `ST-SG-01` 的风格选择（当前回退 `ZM-R2-C`）。
- [ ] **d.** 图库 legacy/v3/reference_library 三分页：**后端已区分，前端页面尚不存在**，需在 UI 落地时实现并确认 reference_library 无「锁定世界观」动作。
- [ ] **e.** 核对 `ZMF_AB_DRYRUN.json` 同槽同序 A/B 的 `reference_sha256` 与 `seed` 一致（已程序校验 45 对 0 不匹配）。
- [ ] **f.** 核对 18 个测试无跳过、全部提交仅在本地、未 push。

## 8. CRLF 归一化与 workflow 哈希核对（已闭环）

- 归一化后 `profile.Default()` 返回的工作流哈希 = `92a233d9…` = `default-profile.json` 记录的 `apiSha256`，**两者一致**，`TestDefaultMJ45V2Profile` 通过。
- 2026-11-29 ledger 的 `workflow_graph_sha256` 是**每条任务实例化后的图哈希**（406 条 406 个不同值，无一等于模板哈希），与模板哈希无关。因此 CRLF 归一化**不会**把归因切成两段。
- 语义澄清（历史）：`zmf_catalog_v3.workflow_hash_segment` 曾取实例图哈希前 12 位。自模板哈希改造起改为模板哈希前 12 位；406 批无完整 graph，取 `pre_template_hash`，见第 10 节。

## 9. 灯锁/构图归因 0/0（已确认无需处理）

259 条配方 color 全为 `CR*`、layout 全为 `LR*`，一条都没用过 `C-37~C-42` 与 `ZL-*`，坐实旧配方从未接过灯锁；v3 灯/构图轨 `selected_n/total_n=0/0` 为预期，等 A/B 真实出图后用 v3 ID 重新验收。

## 10. 模板哈希 / v3-2 / 主体对齐 / 状态审计

### 10.1 模板规范化替换清单

常量 `profile.TemplateVariableFields`（唯一被替换为 `<VAR>` 的节点与字段）：

| 节点 | 字段 | 含义 |
|---|---|---|
| 76 | value | 正向提示词 |
| 26 | text | 负向提示词 |
| 16 | seed | KSampler seed |
| 276 | noise_seed | KSamplerAdvanced noise_seed |
| 437 | filename_prefix | 第一段输出前缀 |
| 407 | filename_prefix | 第二段输出前缀 |
| 419 | image | 参考图文件名 |

规范化：替换上述字段 → 节点按 id 排序 → 键排序序列化（Go JSON map 编码）→ 换行统一 LF → SHA-256。steps、cfg、sampler、scheduler、模型引用不替换。

### 10.2 406 批回算结果

- ledger 的 `graph` 字段实测只是记录 ID 字符串（如 `X1_S01_STEP0`），**不是完整 graph**；运行目录也没有工作流 JSON 文件。
- `zmf_ledger_template_hash`：**406 行，回算成功 0 条，`pre_template_hash` 406 条**。未猜测任何哈希。
- 新任务 evidence 写入 `workflow_template_sha256`（由同一 `profile.Default()` 计算）。
- v3 卡 `workflow_hash_segment`：有模板哈希时取前 12 位，否则 `pre_template_hash`；本次 v3-2 全部为 `pre_template_hash`。
- 归因分段键已改为 `catalog_mode|workflow_template_sha256`，各段独立分母。

### 10.3 v3-1 与 v3-2 风格卡对照

v3-2 共 25 张风格卡：**review_pending 22 / probe 3 / production 0**；v3-1 数据保留（65 卡 + 1083 map 行）。

### v3-1 与 v3-2 风格卡 status 对照

| 风格卡 | v3-1 | v3-2 |
|---|---|---|
| ZM-R2-C | production | review_pending |
| ZM-R2-J | probe | review_pending |
| ZM-R2-L | probe | review_pending |
| ZM-R2-Y | production | review_pending |
| ZM-R3-A01 | probe | review_pending |
| ZM-R3-A02 | probe | review_pending |
| ZM-R3-A03 | probe | review_pending |
| ZM-R3-A04 | probe | review_pending |
| ZM-R3-A05 | probe | review_pending |
| ZM-R3-A06 | probe | review_pending |
| ZM-R3-A07 | probe | review_pending |
| ZM-R3-A08 | probe | probe |
| ZM-R3-A09 | probe | review_pending |
| ZM-R3-A10 | probe | review_pending |
| ZM-R4-010 | probe | review_pending |
| ZM-R4-021 | probe | review_pending |
| ZM-R4-049 | probe | review_pending |
| ZM-R4-054 | probe | review_pending |
| ZM-R4-063 | probe | review_pending |
| ZM-R4-087 | probe | review_pending |
| ZM-R4-123 | probe | probe |
| ZM-R4-135 | probe | review_pending |
| ZM-R4-141 | probe | probe |
| ZM-R4-145 | probe | review_pending |
| ZM-R5-156 | probe | review_pending |

### v3-2 清洗后 traits 全文

- **ZM-R2-C**：地面、水或行旅用有重量的明暗色块勾出形体；前景保留接触与表面纹理，远景按空气或水雾降低边缘对比
- **ZM-R2-J**：近处建筑骨线与接缝清楚，厚云用成片笔触和疏松碎边分层
- **ZM-R2-L**：底布的金纹以离散细点发亮，暗褶仍可辨
- **ZM-R2-Y**：以纸罩、木梁、暗瓦和局部亮边区分街巷材料
- **ZM-R3-A01**：袖口、手与纸纤维用清楚短线，远处栏杆和云层逐层疏化
- **ZM-R3-A02**：树干边缘和节点用粗重线条；冠叶先形成连续大暗块，再在边缘点少量漏光
- **ZM-R3-A03**：远景压成轻软的岸线和天际轮廓；灯与反光用稀疏短横笔，近处水面保留大片素底
- **ZM-R3-A04**：近处木框保留硬边与细密纹路；脸与布料用柔和转折；门外水道用拉开的短横线减细节
- **ZM-R3-A05**：钟体用有重量的实边和少量斑驳氧化纹，摆绳纤细；手、槌、钟缘的位置关系比人脸刻画更重要
- **ZM-R3-A06**：近物的毛边、皿口与木桌边缘清楚
- **ZM-R3-A07**：透幕用细长密褶传达薄厚；两侧石面和檐线用硬边切开软布
- **ZM-R3-A08**：（空）
- **ZM-R3-A09**：近鸟用层叠成束的羽片，远鸟以细剪影为主
- **ZM-R3-A10**：近平台用清楚的接缝和几何纹样；岩壁粗笔断边，楼檐短直线，瀑水成片后碎开
- **ZM-R4-010**：波峰用断续白笔，浪谷留宽而深的冷色，巨形腹侧用平整亮面与碎浪拉开质感
- **ZM-R4-021**：屉格和近桌用硬直细线，开放一侧的楼影逐层减笔
- **ZM-R4-049**：眼侧留细鳞暗缝，额脊用宽片硬棱
- **ZM-R4-054**：剪影从近层的清楚边转到远层薄雾中的淡轮廓
- **ZM-R4-063**：积雪以干净块面保留硬边；枝条用零散短线
- **ZM-R4-087**：亮团用相叠短弧和带暗隙的碎点，几条细长线扫过后折回；远檐用硬直线与亮弧区分
- **ZM-R4-123**：（空）
- **ZM-R4-135**：翼纹用沿翼面弯折的宽色带和细边，灯串一旦遇到实色翼缘就中断；近处摊台另保留几处小硬边
- **ZM-R4-141**：（空）
- **ZM-R4-145**：用宽弧褶面包住更窄的内层，深蓝间隙把袖层分开；脸与手是完整暖色块
- **ZM-R5-156**：写实数字绘画；前景荷花以柔软叠瓣和清楚花茎形成近景，宫殿与栏杆保留硬边，静水用极少横向反光；花瓣为半透柔面，荷叶为宽大实面，宫殿木石结构以低反光硬边区分；沿用红花静水幽都的柔瓣、建筑硬边与静水机制，但将前景花种和尺度细化为巨荷

ST-SG-01 的 `style_id` 保持 `ZM-R2-C`（v3-2 强制，不走回退逻辑）。

### 10.4 对照计划主体对齐

- **已修改 `BuildControlPlan`**：主体与动作按槽位统一分配（SUB-SG-01~05 轮换，动作取各自动作池），`hero_appearance` 共用 `costume_family`，`hero_relation` 共用常量，`age_rule=adult`。A 臂只从配方取 style/color/layout/scene（另带 `legacy_scene_id`），B 臂只从 `ResolveV3` 取 style/lamp/layout/scene_family。
- 重导出 `ZMF_AB_DRYRUN.json`：90 份草稿、45 对；**hero_subject / hero_action / hero_relation / age_rule / hero_appearance 逐对 0 不匹配**；A/B `style_id` 均为 `ZM-R2-C`；**90 份草稿 workflow_template_sha256 全部为 `8ab2349cba02d5a2409b6549479c0e7eb6714f895eb1653382e3095ac5e03499`**；每条 spec 显式带非空 `catalog_mode` 且与臂别一致。

### 10.5 新增 5 条测试

| 测试 | 断言 | 结果 |
|---|---|---|
| TestWorkflowTemplateHashIgnoresVariableInputs | 改 seed/提示词/前缀/参考图哈希不变；改 steps 变化 | PASS |
| TestControlPlanSharesTemplateAndSubjectAcrossArms | 90 草稿模板哈希相同；45 对主体/动作/关系/年龄/外观相同 | PASS |
| TestV3_2StylesNeverReachProduction | v3-2 无 production；非空 traits 为 review_pending | PASS |
| TestControlPlanDraftsCarryExplicitCatalogMode | 每条 spec catalog_mode 非空且与臂别一致 | PASS |
| TestStyleStatusRequiresReasonAndWritesSingleLog | 无 reason 422 且无日志；带 reason 成功且日志 +1 | PASS |

测试总数 23（原 18 + 新 5），`go vet ./...` 与 `go test -count=1 ./...` 全绿。
