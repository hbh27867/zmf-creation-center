# ZMF 后端修复报告（分支 client-v2.1-review）

- 基线 HEAD：`515f267`（tag `zmf-ui-plain`），开工时工作树干净。
- 范围：只执行《ZMF 后端审查定案》第一部分 1.1–1.10 的六项修复 + 1.10 三项定案。**第二部分「新旧对比实验判定规则」未执行**：未跑对照批、未建任何 `ZMF_AB` 相关文件、未做 A/B 实验准备；修复过程中触到 `ZMFVerdictsByCatalogModeAndTemplate` 这类统计函数属于第一部分范围。
- 纪律：未 push、未开 issue、未加 `t.Skip`、未装依赖；用户开发服务（3415 端口，pid 10544）未杀、未占用、未往其库写数据。

## 一、提交序列

| 短哈希 | message | 内容 |
|---|---|---|
| `e8c9c1d` | `zmf-fix: 盲审服务端化` | 修复 1（服务端剥离 + reveal 接口 + 前端最小改动） |
| `fe44004` | `zmf-fix: 外键 DSN 与孤儿行核查` | 修复 2 前置核查报告（DSN 代码已于历史提交落地，本轮复核） |
| `8aa9b96` | `zmf-fix: 淘汰原因枚举与模板哈希排序与 stop 竞态` | 修复 6a 枚举校验 + 6c stop 竞态；6b 排序口径复核 |

> 说明：修复 3（catalog_mode 严格化）、修复 4（边表事务）、修复 5（V3Card active_version）的代码在历史提交 `6cb1f51`（`zmf: fk dsn, side-table tx, catalog active version, status_log track, catalog_mode strict`）中已落地，本轮逐项对照方案复核通过，**本轮无新代码增量**，因此没有为它们制造空提交。详见第四节与第五节。

## 二、六项修复明细

### 修复 1：盲审服务端化（Critical）— 提交 `e8c9c1d`

**服务端**

- `internal/server/h_zmfseries.go:47` 注册新路由 `GET /api/zmf/review/reveal/{candidate_id}`。
- `internal/server/h_zmfseries.go:290-298` 盲审隐藏键表：`recipe_id`、`catalog_mode`、`template_id`、`spec_hash`、`semantic_signature`、`batch_id`、`slot_id`。
- `internal/server/h_zmfseries.go:300-314` `stripBlindReviewKeys`：递归遍历 JSON 树，命中隐藏键即删除（覆盖嵌套 candidate/slot 对象，防止字段在子对象里复现）。
- `internal/server/h_zmfseries.go:318-336` `reviewQueue`：解析 `blind=true`/`blind=1`；盲审时把响应体序列化→反序列化为通用树→剥离隐藏键后返回。非盲审响应保持原样。
- `internal/server/h_zmfseries.go:338-341` `revealCandidate`：调用域层 `RevealCandidate`。
- `internal/zmfseries/review.go:175-197` `Service.RevealCandidate`：候选已写入人工判定（`Verdict != ""`）才返回完整候选 + 格位 + 系列上下文；未判定返回 `409`，错误码 `verdict_not_recorded`。

**测试**

- `internal/server/h_zmfseries_blind_test.go`（新）：
  - `TestReviewQueueBlindStripsIdentityFields`：盲审响应 JSON 递归收集全部键，断言七个隐藏键均不存在；同一测试的非盲审分支断言 `slot_id`/`batch_id` 仍在（剥离只对盲审生效）。
  - `TestRevealCandidateRequiresVerdictAndExposesFields`：未判定候选 reveal 返回 409 且 `code=verdict_not_recorded`；已判定候选 reveal 返回 200，`slot_id`/`batch_id`/`series_name` 回传。

**前端（`web/js/views/v2-review.js`，最小改动，未动 howto/页壳结构）**

- `v2-review.js:223`：queue 请求固定带 `blind=true`。
- `v2-review.js:129`：`buildReviewPayload` 中 `slot_id` 改为可选——盲审响应已剥离该字段时不再抛「候选或格号数据不完整」；服务端 `ReviewCandidate` 对既有候选本就允许空 `slot_id`，按 `candidate_id` 回填槽位。
- `v2-review.js:203,247-248,282`：保存成功后调用 `GET /api/zmf/review/reveal/{candidate_id}`，把揭晓详情存入 `revealedItems` Map；`revealedItem(id)` 供详情模型取用。reveal 失败不回滚已保存判定，详情保持盲态。
- `v2-review.js:541`：`reviewDetailModel` 优先使用 reveal 回传的详情载荷。
- 测试：`web/js/views/v2-review.test.js` 新增「队列请求固定带 blind=true，保存后走 reveal 接口揭晓」用例。

**分组兜底方案（对应任务说明的 slot_id strip 后分组问题）**

- 现状：盲审响应剥离了候选的 `slot_id`；审图页按格分组的键原本取 `entry.slot?.id`。
- 选型：分组键回退顺序为 `slot.id → slot.slot_no → "none"`（`v2-review.js:642`）。`slot_no` 只是 1–15 的格号，不携带系列或臂别身份，满足「盲审不泄漏」；比在服务端另发 opaque 分组键改动更小，也不破坏现有格位语义。
- 未剥离的字段：`series_id`（审图保存 POST 的 URL 仍需要）、`series_name`（详情视图在揭晓前不渲染，沿用既有盲态展示逻辑）。

### 修复 2：外键 DSN（Critical）— 提交 `fe44004`

- 核查报告：`handoff/foreign_key_check.md`（方法、库路径、只读副本方式、结果、上下文计数齐全）。
- DSN 现状复核：`internal/store/store.go:197-200` `sqliteFileDSN` 本体只带 `busy_timeout(5000)`；`store.go:205-207` `sqliteOpenDSN` 在其上追加 `&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)`，`Open`（`store.go:210`）使用后者。外键与 WAL 是**按连接**生效的 pragma，必须随 DSN 带到池内每条连接；schema 开头的 `PRAGMA foreign_keys=ON` 只覆盖初始化连接，不能替代 DSN 传递。
- 既有测试 `TestStoreOpenEscapesSpecialPathCharsInDSN`（`store_test.go:81`）钉死了 `sqliteFileDSN` 的精确返回串，故未改动该本体；运行效果与方案要求一致。

### 修复 3：catalog_mode 严格化（High）— 历史提交 `6cb1f51`，本轮复核

- 写入侧：`internal/store/zmf.go:95-97` `PutZMFSpec` 在 `CatalogMode == ""` 时返回错误，错误信息带 `task_id`、`run_id`、`spec_hash`，可定位到具体 spec。
- 读取侧：`zmf.go:150-155` `zmfSpecCols` 三层 COALESCE 第三层字面量为 `'unknown'`；`zmf.go:351-352`、`zmf.go:385-386` 两个 verdict 汇总查询第三层同为 `'unknown'`。
- 复核结论：符合方案。夜跑遗留的 105 条无 catalog 旁表行在统计口径里单独落到 `unknown` 段，不再被静默计入 `legacy_recipe`（A 臂）分母。
- 注意：`store.go:481` 旧 `InsertRun` 自动路径仍保留 `legacy_recipe` 兜底，属另一写入路径，本轮按既有决定未动（见第六节偏差说明）。

### 修复 4：边表事务（High）— 历史提交 `6cb1f51`，本轮复核

- `internal/store/zmf.go:110-135` `PutZMFSpec`：主行 + `zmf_spec_catalog` 旁表写入包在同一 `Begin()/Commit()` 事务，任一步失败回滚。
- `internal/store/zmf.go:188-207` `PutZMFEvidence`：`zmf_evidence` 主行 + `zmf_evidence_template` 旁表写入同一事务。
- 回滚断言：`internal/store/zmf_side_table_tx_test.go`（触发器注入边表写入失败，断言主行也被回滚为 0 行）。

### 修复 5：V3Card active_version 单一事实源（Critical）— 历史提交 `6cb1f51`，本轮复核

- 激活版本单一事实源：`internal/store/catalog_v3.go:227-242` `CatalogActiveVersion` / `SetCatalogActiveVersion`（`kv` 表键 `zmf_catalog_active_version`，版本变更同时写 `status_log` 跟踪行）。
- 三处读取路径统一按 `(track, card_id, active_version)` 精确查：
  - `ListV3CardsLatest`：`catalog_v3.go:216`（先取激活版本再精确匹配）；
  - `V3Card`：`catalog_v3.go:283`（三参精确查）；
  - `SetV3CardStatus`：`catalog_v3.go:375`（按激活版本定位）。
- 未设置激活版本时 `ResolveV3` 直接报错不猜：`internal/zmf/catalog/v3.go:798-804`，版本为空返回 `ErrCatalogNoActiveVersion`。
- 断言：`internal/zmf/catalog/v3_active_version_test.go`（含 `TestResolveV3RequiresActiveVersion`）。

### 修复 6：三小项

**6a. 淘汰原因枚举校验 — 提交 `8aa9b96`**

- `internal/store/zmf.go:248-255` `SetZMFVerdict`：原因非空时必须命中 `ZMFRejectReasons()` 返回集合，否则报错；空原因仍按原规则在 `rejected` 时必填。
- 校验集合以代码里 `ZMFRejectReasons()`（`zmf.go:331-333`，15 词）实际返回为准，**未改动该函数本身**。`ZMFHumanRejectReasons()`（含「平台安全风险」共 16 词）是另一套人工审核路径，不受此校验影响。
- 测试：`internal/store/zmf_verdict_reason_test.go`（新）：自由文本原因被拒；枚举内原因被接受并持久化。

**6b. 模板哈希确定性排序 — 历史提交 `6cb1f51`，本轮复核**

- `zmf.go:354`、`zmf.go:388`：取 `template_sha256` 的相关子查询 `ORDER BY t.pass LIMIT 1`。
- 选型理由：选 `ORDER BY t.pass` 而非固定 `krea2_refine`。`pass` 是工作流档位名，字典序稳定、与行插入顺序无关；固定某一档会把不存在该档的任务强行空取，且与目录档位演进耦合。

**6c. stop 竞态 — 提交 `8aa9b96`**

- 选型：**重读重写**（方案选项一），未选目录级文件锁。理由：跨进程文件锁在 Go 标准库无跨平台原语（flock 仅 Unix、LockFileEx 仅 Windows），而重读重写不需要 OS 专属 syscall，且可直接单测。
- `internal/nightrun/controller.go:RequestStop`：写出 stop 文件后重读 `controller.json`；若记录的 `RunToken` 与目标 token 不同（或原先无身份、现已出现运行），按当前身份重写 stop 文件，避免旧 token 目标遮蔽新运行。
- 测试：`internal/nightrun/controller_queue_test.go` 新增 `TestRequestStopTargetsCurrentRunToken`：遗留旧 token 的 stop 文件在新 `Record` 后，`RequestStop` 必须重定向到当前身份，`StopRequested()` 为真且目标不再是旧 token。
- 残留窗口说明：`Record` 起始已清理不匹配的旧 stop 文件；重读重写只收窄「重启瞬间读到旧 identity」的主窗口，极端交错（重读后、重写前再次 `Record`）理论上仍存在，但概率窗口小于方案描述的主竞态。

## 三、孤儿行核查记录（修复 2 前置）

- 报告文件：`handoff/foreign_key_check.md`。
- 方法：开发服务持有正式库，未直接打开；将 `db.sqlite`、`db.sqlite-wal`、`db.sqlite-shm` 一并复制到临时目录 `%TEMP%\zmf-fkcheck\`，对副本以 `file:...?mode=ro` 只读打开执行 `PRAGMA foreign_key_check`；全程未写正式库。临时核查器为 `go run` 程序，跑完已从仓库删除。
- 结果：**现存孤儿行 0 行**。pragma 覆盖库内全部外键约束，未发现指向缺失父行的子行。
- 上下文计数（只读）：`v3-3:65` 个 v3 卡片；`zmf_catalog_active_version` 键不存在（未激活版本）；`zmf_spec` 共 210 行，其中 105 行无 `zmf_spec_catalog` 旁表行。

## 四、1.10 三项定案（file:line 证据）

**a. `Retry()` 重试 Failed→Compiled 时是否清空 TaskID？**

- 结论：**不清空 TaskID**。`internal/nightrun/service.go:535` 进入 `Compiled`；`:536-539` 仅当 `item.TaskID == ""` 才清 `RequestID`/`SubmitAttempts`，`TaskID` 本身从不重置。下游 `processCompiled` 在 `service.go:743-755` 见到 `TaskID != ""` 只查询不重提（`:750` 事件日志「已有 task_id，仅查询不重提」）。即重试保留旧 ID，拿旧 ID 查询，不会重新 POST。

**b. 盲审是否有域层实现？**

- 结论：**没有**。`internal/zmfseries/` 全包（`models.go`、`service.go`、`review.go`、`repository.go`）无任何 blind 参数或剥离逻辑；HTTP 层此前也不传 blind。仓内既有的盲态处理只有服务端预标注响应 `blindZMFSpec`（`internal/server/h_zmf_control.go:190`），与审图队列无关。本轮修复 1 的剥离发生在服务端 handler，域层 `RevealCandidate` 只做「已判定才放行」的校验。

**c. `catalog_v3.go` 相关行号核实**

- `ListV3CardsLatest`：`internal/store/catalog_v3.go:216`。
- `V3Card`：`internal/store/catalog_v3.go:283`。
- `ResolveV3`：`internal/zmf/catalog/v3.go:790`（报错分支 `:802-803`）。

## 五、受影响测试断言变更清单

### 历史提交 `6cb1f51` 中已更新的断言（本轮复核仍成立）

| 文件 | 原断言/写法 | 新断言/写法 | 原因 |
|---|---|---|---|
| `internal/store/zmf_test.go:22` | `PutZMFSpec{TaskID, RunID, ThemeID, AutoPass}`（无 CatalogMode，靠默认兜底） | 补显式 `CatalogMode: "legacy_recipe"` | 空 catalog_mode 写入现在被拒，fixture 必须带合法档位 |
| `internal/store/zmf_test.go:84` | 同上，spec 无 CatalogMode | 补显式 `CatalogMode: "legacy_recipe"` | 同上 |
| `internal/store/v2_integrity_test.go:104` | `PutZMFSpec{...RecipeID:"R-1", ...}` 无 CatalogMode | 补显式 `CatalogMode: "legacy_recipe"` | 同上 |
| `internal/zmf/catalog/v3_test.go` | `db.V3Card("series_template", "ST-SG-01")` 两参 | 三参 `V3Card(..., catalog.V3TransformVersion)` / `V3TransformVersion2` | V3Card 口径改为 `(track, card_id, active_version)` 精确查 |
| `internal/zmf/catalog/v3_3_test.go` | 两参 `V3Card` | 三参 `V3Card(..., catalog.V3TransformVersion3)` | 同上 |
| `internal/store/zmf_catalog_mode_test.go`（新） | — | 空 mode 写入报错含 `catalog_mode`；无 mode 旧行落入 `unknown` 段、不泄漏进 `legacy_recipe` 段 | 锁定修复 3 新行为 |
| `internal/store/zmf_side_table_tx_test.go`（新） | — | 边表注入失败时主行回滚为 0 行 | 锁定修复 4 事务回滚 |
| `internal/zmf/catalog/v3_active_version_test.go`（新） | — | 无激活版本时 `ResolveV3` 报 `ErrCatalogNoActiveVersion` | 锁定修复 5 不猜测行为 |

### 本轮新增测试/断言

| 文件 | 内容 |
|---|---|
| `internal/server/h_zmfseries_blind_test.go`（新） | 盲审响应七键缺席；reveal 未判定 409 / 已判定 200 回传字段 |
| `internal/store/zmf_verdict_reason_test.go`（新） | 非法淘汰原因被拒；枚举内原因持久化 |
| `internal/nightrun/controller_queue_test.go` | 新增 `TestRequestStopTargetsCurrentRunToken`：stop 重定向到当前 RunToken |
| `web/js/views/v2-review.test.js` | 新增 queue 带 `blind=true`、保存后走 reveal 接口的控制器断言 |

## 六、与方案不符、以代码为准的点

1. **SlotCandidate 结构与方案描述不符**：方案 1.1 称 `SlotCandidate` 原样序列化 `recipe_id`/`catalog_mode`/`template_id`/`spec_hash`/`semantic_signature` 等字段；实际 `internal/zmfseries/models.go` 的 `SlotCandidate` 只有 `ID`、`SlotID`、`BatchID`、`Scope`、`Orientation`、`Rank`、`ImageID` 等，上述五个臂别字段在当前结构里并不存在。处理：剥离键表仍按方案七项建全并递归剥离，未来结构补入这些字段时同样生效；测试以「响应 JSON 不含这些键」为准。
2. **stop 竞态文件位置**：方案写 `internal/desktop/controller.go`，实际仓内 `internal/desktop/` 无 controller 文件；stop 竞态位于 `internal/nightrun/controller.go`。以代码为准，在 nightrun controller 上修复。
3. **修复 5 存储载体**：方案要求建独立表 `zmf_catalog_active_version(track, card_id, active_version)`；历史实现用 `kv` 表单键存全局激活版本（变更入 `status_log` 跟踪）。行为口径已满足「单一事实源、三处精确查、未设置即报错」；未拆独立表，避免改动已钉住的 `dbstore`/`v3` 测试接口。如需按 track/card 维度多版本并存，属后续演进项。
4. **旧 InsertRun 默认档位**：`store.go:481` 旧自动路径仍兜底 `legacy_recipe`，未纳入本轮严格化范围（与 `PutZMFSpec` 写入侧区分）；读取侧统计已不再把空模式并入 A 臂。
5. **排序口径**：方案给「`ORDER BY pass` 或固定 `krea2_refine`」二选一；实现取 `ORDER BY t.pass`，理由见 6b。

## 七、测试门禁结果

### Go（`go test -count=1 ./...`）

- 通过包：32 个（含 `internal/store`、`internal/nightrun`、`internal/zmfseries`、`internal/zmf/catalog` 之外的全部业务包）。
- 既有失败（状态与基线一致，未修好也未恶化）：
  - `internal/server`：`TestV2SeriesH3AndNightRunIntegration`，`v2_integration_test.go:217`，`422 {"code":"h3_primary_required","error":"H3 只接受人工主选图片"}`。
  - `internal/zmf/catalog`：`TestSlotAndReasonAssetsMatchContracts`，`assets_test.go:150`，`reason map has 16 entries`（16 vs 期望 15；与本轮 6a 枚举校验无关，按要求未顺手修）。
- 说明：全量并行跑时 `internal/store` 曾出现一次 `TestStoreBatchImagesLikeEscapeAndActiveImages` 活动图顺序断言失败；单跑及 store 包连跑 3 次均通过，根因是 `ORDER BY created_at, idx` 在时间戳并列时 tie-break 不稳定，属既有间歇性 flake，与本轮改动无关（本轮未触该查询路径）。最终全量跑 store 包为 ok。

### Node（`node --test web/js/*.test.js web/js/views/*.test.js`）

- 143 条全部通过，0 失败（基线 142 条 + 本轮新增 1 条控制器断言）；plain 系列盲审 token 断言继续通过。

## 八、收工状态

- 工作树：`git status --short` 为空（本报告写入后单独提交）。
- 未遗留临时文件；临时 FK 核查器已删除。
