# ZMF 晨审闭环实施报告

日期：2026-11-30。基线：`0640b9c`。第 1–7 节随一次性提交 `1013f99 zmf: review loop hardening` 交付；第 8 节为同日后续真实夜跑续记，相关修复仍在工作树，未 push。

## 1. 十二项审计与实施结果

原始只读证据见 `ZMF_REVIEW_GAP.md`。下表中的“当前”为本轮实施后的工作树状态。

| # | 项目 | 当前 | 实施证据 |
|---|---|---|---|
| 1 | 24 图快筛、Space、隐藏元数据 | 已有 | `web/js/views/v2-review.js`：`PAGE_SIZE=24`、`keyAction`、快筛队列；`internal/zmfseries/review.go`：`ReviewQueue` |
| 2 | 仅快筛通过二审、同槽并排、主图参考 | 已有 | `v2-review.js`：`comparison`；`internal/zmfseries/service.go`：`triage_required` |
| 3 | 四态、null_note、0 撤销留痕 | 已有 | `service.go`：`Undo`；`review.go`：`UndoReview`；`internal/store/v2_schema.go`：`zmf_review_history` |
| 4 | 淘汰原因 / 显式暂不归因、未归因计数 | 已有 | `service.go`：`Unattributed`；`review.go`：`ReviewSummary.Unattributed` |
| 5 | 五维一致性 + 五维可动性 | 已有 | 原 `service.go` 的 `validateDimensions`；UI 空值待人工选择，不代填 pass |
| 6 | 失败自动降级与风险标记 | 已有 | 原 `service.go` 降级逻辑；`review_closure_test.go` 覆盖 |
| 7 | Tab 才揭晓元数据 | 已有 | `v2-review.js`：`keyAction("Tab")`、`details` |
| 8 | 主线 / 小样 / 竖版队列与统计 | 已有 | `candidateCohort`、`ReviewQueue`、`TodaySummary.PendingCohorts` |
| 9 | 主备数量与 S1–S6 自动更新 | 已有 | `quota.go`：`productionLandscape` 过滤后重算；`ReviewSummary.Slots` |
| 10 | H3 人工主选 + 双检门禁 | 已有 | `review.go`：`H3Eligible`；`internal/server/h_h3.go`：提交前门禁；`h_h3_gate_test.go` |
| 11 | 淘汰盲评抽样与黄红预警 | 已有 | `SampleRejected`、`SaveSampleResults`、`SampleReport`；前端抽样面板与配额批次警示 |
| 12 | CSV 台账导出 | 已有 | `ExportReviewBatch`、`reviewCSVHeader`；保存后自动导出，SQLite 仍为真相源 |

新增第 16 条原因“平台安全风险”：`responsibility=compiler`、`track=负向约束`，见 `ZMF_REASON_MAP.json`。

## 2. 双采组改造

- 新计划 `quota_unit=group`；旧冻结计划保留 `image`，不重写。
- 每组 = 1 张 `moss_base` + 1 张 `krea2_refine`；只有二采生成候选。
- `quota=N` 展开为 N 个独立 item，各自 seed 与决策后缀独立。
- 两组阶段图、两条证据、一个候选、一个组记录；缺任一阶段继续 running。
- 新计划硬上限 360 组，默认预算 75 组；旧 image 计划仍为 406 张。
- SQLite 通过增量列与 `zmf_v2_night_group` 兼容旧库。

## 3. 实际修改文件

后端：

- `internal/nightrun/{types,validate,service,local_executor}.go`
- `internal/store/{v2_schema,v2_repository,v2_nightrun_schema,v2_nightrun_repository,v2_review_repository}.go`
- `internal/zmfseries/{models,service,quota,assembly,publish,review,review_closure_test}.go`
- `internal/server/{h_h3,h_zmfseries,v2_integration,h_h3_gate_test}.go`
- `ZMF_REASON_MAP.json`

前端：

- `web/js/v2-api.js`
- `web/js/views/{v2-review,v2-today,v2-motion,v2-nightrun,v2-quota}.js`
- `web/css/v2.css`
- `web/js/v2-api-groups.test.js`（双采组合同测试，非晨审七项）

文档：

- `ZMF_REVIEW_GAP.md`
- `ZMF_REVIEW_REPORT.md`
- `ZMF_MOSS_SCENES_AUDIT.json`（附件要求的 MOSS 场景审计产物）

## 4. 七项测试与回归

七项晨审测试全部 PASS：

| 测试 | 结果 |
|---|---|
| `TestReviewAProbeExcludedFromMainRatiosAndSlotDecision` | PASS |
| `TestReviewBNullExcludedFromEveryDenominator` | PASS |
| `TestReviewCSelectedMotionFailurePersistsBackupRisk` | PASS |
| `TestReviewDRejectedWithoutAttributionWritesNothing` | PASS |
| `TestH3GateRejectsBeforeMockSubmit` | PASS |
| `TestReviewFSampleHidesOriginalAndPersists25PercentRed` | PASS |
| `TestReviewGCSVMatchesBatchAndNonHumanPathsNeverWriteHuman` | PASS |

Go 回归摘要：

- `go vet ./...`：通过。
- `go test ./...`：除下列两项旧测试冲突外，其余包通过。
- `go build ./cmd/zmf`：通过。
- `internal/nightrun`、`internal/store`、`internal/zmfseries`：通过。
- 前端回归：62/62 通过。

旧测试冲突（未修改期望、未加 `t.Skip`）：

1. `TestV2SeriesH3AndNightRunIntegration`：旧用例未人工主选即提交 H3；新门禁按合同返回 422 `h3_primary_required`。同一失败已在三轮完整/定向回归中复现，按要求记录并跳过后续修复。
2. `TestSlotAndReasonAssetsMatchContracts`：旧用例把原因数写死为 15；本轮明确要求新增第 16 条“平台安全风险”，因此返回 `reason map has 16 entries`。保留新合同，不改旧期望。

数据库副本迁移验收：

- 用 SQLite backup 从正式库创建 `C:\tmp_zmf\zmf_review_migration_20261130\db.sqlite`。
- 新进程启动成功；候选表新增 `scope/orientation/batch_id`。
- `zmf_review_history` 创建成功；未写任何人工历史。
- 根页、系列列表、晨审队列均返回 200。
- 验收进程已停止；正式库未被迁移或写入。

## 5. 未完成项与限制

- 盲审抽样集合尚未持久化；再次载入同一批次可能重新抽样，保存接口目前校验候选属于生产淘汰集合，未校验其是否在最近一次抽样集合内。
- 撤销恢复候选快照，但不会反向重算槽位主选绑定；撤销后如涉及主选，应重新执行组装主选。
- 候选写入与历史追加不是同一 SQLite 事务；历史/CSV 写失败时 API 返回错误，但候选可能已写入。未隐瞒此一致性窗口。
- 编译 prompt 依赖 Spec 元数据；若旧记录缺少该字段，Tab 面板不编造内容。
- 真实 H3 未授权，保持 mock；没有提交任何真实 H3 任务。
- 未修改 2026-11-29 验收记录、正式图鉴、四库、拼装器、出图工作流或自由画布。

## 6. 人工验收清单

- [ ] a. 打开晨审台：主线/小样/竖版分开；每页最多 24 图；Space 只写快筛。
- [ ] b. 未快筛图片不能四态终审；同槽候选并排；已选主图可作参考。
- [ ] c. 1 主选、2 备选、3 淘汰、4 null；null 无说明不得保存；0 撤销产生新历史。
- [ ] d. 淘汰无原因且未勾选“暂不归因”返回 422；未归因计数增加。
- [ ] e. 十项检查留空不能保存；失败必须写原因；selected 失败自动降级 backup。
- [ ] f. Tab 前看不到系列/槽位/recipe/pass/prompt；Tab 后显示真实已有元数据。
- [ ] g. 配额页不把 probe/portrait 计入主线；盲评 20 张推翻 5 张显示 25% 红色；CSV 行数与批次一致。
- [ ] H3 对非主选、双检未过图片返回 422，mock 提交数为 0。

## 7. 浏览器验收与出图前置结论

2026-11-30 使用 `ZMF_HOME=C:\tmp_zmf\zmf_browser_review_20261130` 隔离库启动 `http://127.0.0.1:3416/`，未写入正式运行时数据库。

- 今日页：真实 API 标识、三队列待审计数、上一批未审提示均正常渲染。
- 晨审台：主线/小样/竖版队列、快筛/四态终审页签、24 图分页器、Tab 元数据按钮、只读补跑草稿和盲审抽样区正常。修复了 `replaceChildren` 将空条件渲染成字面量 `null` 的问题；最终构建复查空文本 `null` 节点为 0。
- 夜跑台账：360 组双采说明、只执行冻结计划、unknown 禁止自动重试提示正常；无系列时新建按钮按预期提示先创建世界观，没有创建或启动计划。
- 配额页：按组结算与双采说明正常；空库显示“暂无系列”。
- 控制台：最终页面无应用脚本错误。服务重启瞬间出现过连接重置/拒绝，重载后消失。

MOSS 审计源锁定为 `C:\Users\hello Teng\.zcode\skills\handraw-skill\gallery\zmf-data.js`：1,295,239 字节，SHA-256 `e6a94d62799db83b9d23d11f3347960de57c74722d1a22078f8e453ac98254da`，`VERSION=ZMF-R4-candidate`。生成的 `ZMF_MOSS_SCENES_AUDIT.json` 为 145,201 字节，含 `scene_count=157`、`top_prompt_moss_count=65`、`variant_prompt_moss_count=79`。

真实出图未启动，原因不是双采代码未完成，而是附件前置条件未满足：

1. 157 个场景、65 条顶层 prompt、79 条变体 prompt 中，命中“三国 / Three Kingdoms / 江东 / Jiangdong”的数量均为 0，不能把通用水岸、窗边或乐器场景改标签冒充三国覆盖。
2. 附件所述用户参考图未在 Downloads、Documents、Pictures 找到；不能用无关图片替代。
3. 最新 MOSS 源缺少计划所需的 `ZL-009`、`C-40`、`C-41`；仓库旧图鉴虽含这些条目，但与当前 MOSS 源不等价，直接混用会破坏来源一致性。
4. 52/52 个原风格引用图缺失；124/157 个场景引用既无本地原图也无内嵌缩略图。
5. 14 个变体缺少 `style_candidate_id`；92/157 个场景没有顶层 `prompt_moss`。这些限制必须在候选生成前明确处理，不能自动补造。

因此本轮没有创建 `S-三国青绶江东-001`、没有生成 90 组 dry-run catalog、没有冻结或启动真实夜跑。真实 H3 仍未授权且保持 mock。解锁出图所需的最小输入是：用户指定参考图路径、确认使用哪一份图鉴/MOSS 源，以及提供或批准缺失的 `ZL-009`、`C-40`、`C-41` 定义。

## 8. 后续真实夜跑与竖屏补跑（同日续记）

用户在后续消息中明确授权真实图片夜跑，并提供参考图路径；该授权取代第 7 节“真实出图未启动”的当时前置条件结论。H3 仍只允许 mock，本轮没有提交真实 H3 任务。

### 8.1 原 90 组结算

- 计划：`nightplan_three_kingdoms_portrait_fix_90_20261130`。
- 最终状态：`completed`，revision 17，90/90 succeeded，0 failed，0 unknown。
- `completed_at=2026-11-30T09:56:26.0747656Z`。
- 对账：180 条阶段图、180 条证据、90 个候选、90 个 run/spec、90 个组记录；malformed group 0，外键违规 0。
- 历史 `pause_reason=WATCHDOG_STALE` 保留，作为运行过程证据。

### 8.2 首次竖屏补跑误报与修复

- 5 项首次补跑全部显示 `SUBMIT_LOCK_EXHAUSTED`，`submit_attempts=6`、`conflict_retries=5`、`task_id` 为空。
- 根因不是锁冲突：服务端返回 `duplicate_semantic_signature`，但旧客户端丢弃错误体并映射为 `LOCAL_CONFLICT`，随后把所有 409 都当作瞬时锁冲突重试。
- 修复：有限大小解析错误体，保留安全错误码与既有 taskId 引用；只有明确瞬时 409 才重试；重复签名立即终态，且不把旧 taskId 写入新 item。
- 新增回归：
  - `TestLocalExecutorPreservesDuplicateSignatureError`
  - `TestDuplicateSignatureConflictDoesNotRetry`
  - `TestLocalExecutorConflictClassification`
  - `TestLocalExecutorMalformedConflictStaysUnknownInService`
  - `TestUnknownConflictIsNotMarkedFailedOrRetried`
- 独立安全审查后的加固：非白名单或畸形 409 保持 `unknown`，不再回退为可重试锁冲突；`RelatedTaskID` 只接受严格 ZMF taskId 格式，错误码使用白名单；`duplicate_semantic_signature` 禁止原项手动 Retry，必须先建立新身份。
- 原瞬时 409 的初始提交 + 5 次重试、1/2/4/8/16 秒退避合同保持不变。

### 8.3 r3 与 r4

- r3：新主题/source 身份通过签名门禁并创建 5 个真实任务，但 ComfyUI 8188 当时未监听，5 项在提交前失败，错误码 `REMOTE_FAILED`。失败记录保留，未重提。
- 恢复：启动原有 `Stable_Start_MJ40_cute.bat`；`/system_stats` 实测 ComfyUI 0.45.2、Python 3.13.11、PyTorch 2.15.0+xpu、Intel Arc B580，健康检查通过。
- r4：保留原 seed、参考图、模型参数和工作流哈希，使用新主题/source/batch/item 身份建立独立计划 `nightplan_three_kingdoms_portrait_fix_5_20261130_r4`。
- r4 最终：`completed`，revision 14，5/5 succeeded；5 runs/specs、10 阶段图、10 证据、5 候选、5 组记录，malformed group 0。
- 实测尺寸：`moss_base` 为 768×1376；`krea2_refine` 候选为 1152×2064；全部为竖屏。
- 安全验收：文件全部存在，PNG 尺寸与数据库一致，SHA-256 全部一致，外键违规 0；候选全部来自 `krea2_refine`，`selected=0`、`human_verdict=""`；源 90 组重提 0，r3 失败任务重提 0，原 90 组与 r3 失败记录保持不变。
- 只读验收报告：`C:\tmp_zmf\three-kingdoms\portrait-fix-r4-verification.json`，`all_passed=true`。
- 人工视觉抽查：5 张候选均为竖屏古风人物构图；仍须由用户在晨审台完成主选/备选/淘汰，自动流程没有代填人工判定。

### 8.4 当前回归摘要

- `go vet ./...`：通过。
- `go build -o C:/tmp_zmf/zmf-multiagent-audit.exe ./cmd/zmf`：通过。
- `go test ./...`：31 包通过、2 包失败、6 包无测试。
- 两项旧测试冲突保持不变，未修改期望、未加 `t.Skip`：
  1. `TestV2SeriesH3AndNightRunIntegration`：旧用例未人工主选即提交 H3，新门禁按合同返回 422 `h3_primary_required`。
  2. `TestSlotAndReasonAssetsMatchContracts`：旧用例写死原因数为 15，当前合同为 16。

### 8.5 多智能体结果

- 夜跑状态机/409 安全审查：发现并修复 2 个 high、1 个 medium 边界；定向测试通过，vet/build 通过，全量测试仍只有上述两项旧合同冲突。
- 客户端缺口审计：附件写“26 项”，实际列出 32 项；按当前工作树统计为已有 0、部分 24、缺失 8。关键阻断包括 Z1/Z2/Z4/Z6/Z9 数据正确性未闭合、夜跑 controller/confirm/真实队列与日志尾缺失、工作台三栏与统一队列反馈不足、H24 暗房和 H25 上游修复缺失。
- 本轮只完成审计与夜跑安全修复，没有把客户端 32 项缺口标为已完成，也没有恢复账号、余额、发现、发布、灵感广场、自动发布、插件市场、自动更新或遥测路径。
