# ZMF v2 多智能体并行施工计划

日期：2026-11-30

## 目标

在 `zmf-main` 完成 v2 世界观系列与视频引流链路的网页版交付。夜跑作为独立领域实现，不与普通生图页面耦合。

本计划是施工任务书，不是产品验收结论。所有实现必须先通过自动化测试；真实 ComfyUI 出图、付费 H3 调用、远程 Git 写操作均不在本次自动执行范围内。

## 并行智能体

| 代号 | 职责 | 允许写入 | 禁止写入 |
|---|---|---|---|
| A | 数据模型、迁移、图鉴、406 批只读导入、槽位模板 | `internal/store/v2_*.go`、`internal/store/store.go`、`internal/zmf/catalog/`、`internal/importbatch/`、`internal/zmfseries/template.go`、根目录 JSON 资产 | 夜跑、H3、前端页面 |
| B | 系列、晨审、组装、配额、发布领域 API | `internal/zmfseries/`（不含 `template.go`）、`internal/server/h_zmfseries_*.go`、对应测试 | `store.go`、`routes.go`、夜跑执行器、H3 |
| C | 夜跑计划、冻结、执行、恢复、对账、锁与回写 | `internal/nightrun/`、`internal/server/h_nightrun_*.go`、对应测试 | `store.go`、`routes.go`、前端、H3 |
| D | H3 官方文档核实、客户端/mock、任务查询、下载、cut_sheet | `internal/h3/`、`internal/server/h_h3_*.go`、对应测试 | 图片夜跑、前端、付费调用 |
| E | v2 网页工作台与导航 | `web/js/views/v2-*.js`、`web/js/v2-api.js`、`web/css/v2.css`、`web/js/app.js`、`web/index.html`、前端测试 | `canvas.js`、后端、真实接口调用 |
| 集成者 | 共享文件合并、接口联通、测试、构建、报告 | `routes.go`、共享集成文件、`ZMF_REPORT.md` | 不经核实覆盖智能体已完成实现 |

## 共享接口合同

### 系列

```text
GET    /api/zmf/series
POST   /api/zmf/series
GET    /api/zmf/series/{id}
PATCH  /api/zmf/series/{id}/slots/{slotId}
POST   /api/zmf/series/{id}/review
POST   /api/zmf/series/{id}/assemble
POST   /api/zmf/series/{id}/variants/portrait
```

系列创建响应必须包含 15 个槽位，`slot_no` 为 1–15 且各一次。

### 夜跑

```text
POST /api/zmf/nightrun/plans
POST /api/zmf/nightrun/plans/{id}/freeze
POST /api/zmf/nightrun/plans/{id}/start
GET  /api/zmf/nightrun/plans/{id}
POST /api/zmf/nightrun/items/{id}/reconcile
POST /api/zmf/nightrun/items/{id}/retry
```

夜跑不得直接调用 ComfyUI，所有生产出图统一进入 `/api/zmf/generate`。

### H3

```text
POST /api/zmf/h3/clips
GET  /api/zmf/h3/clips/{id}
POST /api/zmf/h3/clips/{id}/refresh
POST /api/zmf/h3/clips/{id}/verdict
POST /api/zmf/series/{id}/cut-sheet
```

H3 字段名、端点、鉴权方式必须先读官方文档。无法核实时只实现接口与 mock，并在报告中写明，不猜测真实 API 参数。

## 夜跑状态机

```text
planned -> compiled -> submitting -> submitted -> running -> succeeded
                \          \           \          \
                 \          \-> unknown \-> failed
                  \-> failed
```

规则：

1. `planned`：计划项已生成，尚未编译。
2. `compiled`：已经过 Resolve → Validate → Compile → Apply，并持久化 Spec 哈希。
3. `submitting`：提交意图和请求标识已先落库，但远端结果尚未确认。
4. `submitted`：远端 task ID 已持久化。
5. `running`：远端正在执行。
6. `succeeded`：结果已下载并落库。
7. `failed`：已确认失败，可以显式重试。
8. `unknown`：提交后状态不明，禁止自动重试，只能按远端 task ID 或请求标识对账。

恢复规则：

| 状态 | 重启后的动作 |
|---|---|
| `planned/compiled` | 允许继续 |
| `submitting` | 标记 `unknown`，禁止重复 POST |
| `submitted/running` | 只查询远端 |
| `succeeded/failed/unknown` | 不自动提交 |

409 锁冲突可退避重试最多 5 次。远端状态不明不设自动重试次数。

## 夜跑计划与冻结

1. 读取活跃 series，最多 2 个。
2. 主攻/备用预算分配为 70%/30%。
3. 读取每槽位 S1–S6 决策与候选数。
4. 生成 `plan_id + decision_id + series_id + slot_id + quota + seed + spec_hash`。
5. 计划、决策和编译结果在同一事务内冻结。
6. 冻结后修改返回 409。
7. 手动覆盖必须填写理由并生成新 revision，不修改旧冻结计划。
8. 同一计划重复启动不得生成第二批任务。

## 夜跑回写与结算

生成完成后：

- 写入 run、image、spec、evidence。
- 回填 `series_id`、`slot_id`、`decision_id`。
- 建立或更新 `zmf_slot_candidate`。
- 不自动写人工 `selected`。
- 不修改 20261129 历史 ledger。
- null 不进入任何统计分母。

结算输出每槽位候选数、S 决策、成功/失败/状态不明数量、槽位填充率和下一晚建议配额。

## 数据迁移约束

新增：

- `zmf_series`
- `zmf_shot_slot`
- `zmf_slot_candidate`
- `zmf_variant`
- `zmf_clip`
- `zmf_publish`
- `zmf_decision`
- `zmf_night_run`
- `zmf_night_plan`

扩展：

- `zmf_spec`：`series_id`、`slot_id`、`orientation`、`ref_image_path`、`scope`、`batch_id`、`pair_id`、`source_asset_id`、`imported`
- `zmf_evidence`：`triage_pass`、`batch_reason`、`null_note`、`series_check`、`motion_check`、`motion_risk`

存量数据必须保留。`semantic_signature` 唯一约束必须调整为“同槽位内最多 2 条”，不同槽位允许同签名。

## 验收硬用例

1. 20261129 导入总计 406，四态 43/23/337/3，七个计划计数吻合；null 不进分母。
2. 创建 series 后恰好 15 个槽位，编号 1–15 各一。
3. 同槽位第三条相同签名被拒；同 series 不同槽位 15 条全部通过。
4. selected 且 `motion_check=fail` 自动降 backup，并标记 `motion_risk`。
5. 1 selected + 2 backup 为 filled、配额 0；1 selected + 0 backup 为 topping、配额 2。
6. 12 个候选且无 selected 为 redesign、配额 0。
7. 竖版 Spec 的 `orientation=portrait`，构图包含上 15%、下 20% 安全区。
8. 冻结后修改返回 409；状态不明时零重复提交。
9. 夜跑不自动写人工 selected。
10. 夜跑不改 20261129 历史记录。
11. 自由画布出图不改变夜跑配额。
12. H3 真实字段未核实时不得发送真实请求。

## 三个提交关卡

1. `zmf: v2 schema, catalog, slot template`
   - A 完成后，集成者核对 schema、迁移、导入与模板测试。
2. `zmf: v2 series loop`
   - B/C 完成后，核对领域 API、夜跑状态机和八条核心测试。
3. `zmf: v2 delivery`
   - D/E 完成后，核对 H3/mock、页面、全量测试、网页构建与报告。

只有集成者执行提交与打 tag，智能体不自行提交。

## 红线

- 不 push，不创建或修改 Issue、PR、评论。
- 不升级依赖。
- 不改 MOSS/Krea2 模型、LoRA、采样器、调度器、步数、CFG、放大倍率。
- 不改既有测试期望值，不加 `tSkip`。
- 不写 `reviewer_type=human`。
- 状态不明禁止自动重试。
- 生产出图必须走 Resolve → Validate → Compile → Apply。
- H3 提示词只能由模板字段替换，不允许自由拼接。
- 自由画布代码一行不动。
- 不修改 20261129 验收 ledger，不给 null 补标注，不回填 rejectReason。
- 不打印或回显 API key。
- 网页版为主交付；Windows exe 仅做兼容构建验证。
