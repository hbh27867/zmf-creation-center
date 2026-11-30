# ZMF v2 多智能体并行施工与夜间无人值守任务书

> 使用方法：把本文件全文发给总控 AI。总控 AI 再按“智能体任务卡”分别启动子智能体。所有智能体共享同一接口合同，但只在各自负责的文件范围内写入。

## 1. 总目标

完成 ZMF v2 网页版：

```text
世界观 series
  → 15 个镜头槽位 shot_slot
  → 槽位候选图
  → 横竖双版
  → H3 片段
  → 60 秒视频素材与 cut_sheet
  → 四平台发布记录与数据回流
```

本轮以网页版为主交付。夜间无人值守只允许执行已冻结的本地出图计划；真实付费 H3 调用、远程 Git 写操作、自动发布不在默认授权范围内。

## 2. 任务粒度原则

每个子任务必须满足：

1. 有唯一负责人。
2. 有明确输入和输出。
3. 能在 2–6 小时内形成一个可测试闭环。
4. 不跨越多个业务领域。
5. 完成后能通过自动化测试或明确的 mock 合同测试。
6. 不依赖“另一个智能体正在写但尚未交付”的未冻结接口。

禁止把“完成世界观、夜跑、动态化和全部页面”作为一个智能体任务。

## 3. 智能体角色与职责

| 代号 | 角色 | 核心职责 | 交付物 |
|---|---|---|---|
| A | 数据与迁移智能体 | SQLite 表、字段迁移、406 批只读导入、槽位模板、图鉴迁移 | schema、迁移、导入器、模板、测试 |
| B | 系列业务智能体 | 世界观、晨审九维、自动降级、主备选、竖版 Spec、S1–S6 配额、发布记录 | 领域包、API handler、单元测试 |
| C | 夜跑智能体 | 计划、冻结、编译、提交、恢复、对账、锁、结果回写、夜跑报告 | 夜跑状态机、执行器、API、恢复测试 |
| D | H3 智能体 | 官方文档核实、客户端或 mock、查询、下载、提示词模板、cut_sheet | H3 包、API、mock、测试、文档核实结论 |
| E | 前端智能体 | 今日、世界观、晨审、组装、动态化、夜跑、配额、发布页与导航 | v2 页面、API 封装、前端测试 |
| F | 集成验收智能体 | 合并共享文件、联通接口、全量测试、浏览器点测、构建与报告 | 可运行网页版、ZMF_REPORT.md |

总控 AI 负责冻结合同、拆分任务、启动并行智能体、合并冲突、执行三个提交关卡。子智能体不自行提交 Git。

## 4. 依赖关系与执行顺序

```text
                         ┌─ A 数据与迁移 ─────────────┐
                         │                            ├─ B 系列业务 ─┐
共享接口合同 ────────────┤                            └──────────────┤
                         ├─ D H3 客户端/mock ────────────────────────┤
                         └─ E 页面骨架与 mock 数据 ──────────────────┤
                                                                    ↓
C 夜跑智能体：可先写独立状态机和 fake executor，A/B 合同落地后接入真实 Spec 与 /api/zmf/generate
                                                                    ↓
                                                              F 集成验收
```

### 并行波次

#### 波次 0：总控冻结合同

- 建立 API 请求/响应样例。
- 建立数据库字段与状态枚举。
- 建立文件所有权表。
- 建立错误码与 409/422 语义。
- 冻结后才允许子智能体写代码。

#### 波次 1：同时启动 A、C、D、E、F

- A：完成数据层。
- C：先实现纯状态机、fake executor、恢复逻辑和测试，不直接依赖尚不存在的表。
- D：独立实现 H3 客户端或 mock。
- E：按合同完成页面和 mock 数据，不等待后端。
- F：先写集成测试清单、夜跑故障注入测试和浏览器验收脚本。

B 可在 A 的表结构合同冻结后立即启动；如果 A 尚未完成，B 先写领域逻辑和接口，不直接改 `store.go`。

#### 波次 2：领域联调

- A 交付 schema 与 store 方法。
- B 接入真实数据库，完成系列 API。
- C 接入 B 的 Spec 编译和 `/api/zmf/generate`。
- D 交付 H3 mock/真实客户端。
- E 从 mock 切到真实 API。

#### 波次 3：集成验收

- F 合并 `routes.go`、导航等共享文件。
- 执行 Go 测试、vet、前端测试。
- 启动本地网页，用浏览器验收关键路径。
- 构建网页版；Windows exe 只做兼容构建验证。

## 5. 共享接口合同

### 5.1 系列 API

```text
GET    /api/zmf/series
POST   /api/zmf/series
GET    /api/zmf/series/{id}
PATCH  /api/zmf/series/{id}/slots/{slotId}
POST   /api/zmf/series/{id}/review
POST   /api/zmf/series/{id}/assemble
POST   /api/zmf/series/{id}/variants/portrait
GET    /api/zmf/publish
POST   /api/zmf/publish
```

### 5.2 夜跑 API

```text
POST /api/zmf/nightrun/plans
POST /api/zmf/nightrun/plans/{id}/freeze
POST /api/zmf/nightrun/plans/{id}/start
GET  /api/zmf/nightrun/plans/{id}
POST /api/zmf/nightrun/items/{id}/reconcile
POST /api/zmf/nightrun/items/{id}/retry
GET  /api/zmf/nightrun/plans/{id}/events
```

### 5.3 H3 API

```text
POST /api/zmf/h3/clips
GET  /api/zmf/h3/clips/{id}
POST /api/zmf/h3/clips/{id}/refresh
POST /api/zmf/h3/clips/{id}/verdict
POST /api/zmf/series/{id}/cut-sheet
```

### 5.4 错误语义

- `422`：Spec 或业务输入不合法，E_ 违规。
- `409`：计划已冻结、锁冲突、重复提交或版本冲突。
- `404`：资源不存在。
- `502`：外部生成服务不可用。
- `unknown`：提交后状态不明，必须对账，不能自动重试。

## 6. 夜跑专项设计

### 6.1 夜跑状态机

```text
planned
  → compiled
  → submitting
  → submitted
  → running
  → succeeded

compiled   → failed
submitting → unknown
submitted  → failed
running    → failed
unknown    → submitted/running/succeeded/failed  # 只能通过对账
failed     → compiled                              # 仅显式重试
```

### 6.2 提交顺序

每个计划项必须严格按照以下顺序：

1. 计算槽位 S1–S6 配额。
2. Resolve → Validate → Compile → Apply。
3. 持久化 `compiled` 和 `spec_hash`。
4. 获取 plan/item 锁。
5. 先持久化 `submitting` 和唯一请求标识。
6. 调用 `/api/zmf/generate`。
7. 持久化远端 task ID。
8. 转为 `submitted/running`。
9. 查询并下载结果。
10. 写入 run/image/spec/evidence/candidate。

禁止先 POST 后落账。禁止夜跑直接调用 ComfyUI。禁止状态不明时自动重提。

### 6.3 恢复矩阵

| 重启前状态 | 恢复动作 |
|---|---|
| `planned` | 可继续编译 |
| `compiled` | 可继续提交 |
| `submitting` | 标记 `unknown`，禁止重复 POST |
| `submitted` | 只按 task ID 查询 |
| `running` | 只按 task ID 查询 |
| `succeeded` | 校验结果完整性，不重复生成 |
| `failed` | 保留失败记录，等待显式重试 |
| `unknown` | 只允许对账，不允许自动重试 |

### 6.4 无人值守前置检查

夜跑启动前必须完成：

- 数据库可写，WAL 正常。
- ComfyUI 健康检查通过。
- 当前工作流 binding 与 SHA-256 符合冻结值。
- 没有其他夜跑计划处于 running。
- 活跃 series 不超过 2 个。
- 总预算不超过默认 75，硬上限 406。
- 槽位计划已经冻结。
- 输出目录可写。
- 可用磁盘空间不低于 5 GB。
- 日志目录已经创建。
- 当前没有需要用户确认的 unknown 任务。
- 夜跑不会调用付费 H3。
- 夜跑不会自动发布。

### 6.5 运行中监控

由独立 watchdog 进程每 60 秒读取数据库并写入心跳，不依赖 AI 对话轮询。

监控指标：

```text
plan_id
status
started_at
last_heartbeat_at
planned_count
compiled_count
submitting_count
submitted_count
running_count
succeeded_count
failed_count
unknown_count
active_slot_count
queue_depth
disk_free_bytes
comfyui_healthy
estimated_remaining_minutes
```

页面必须显示：

- 总进度条。
- 每槽位状态与候选数。
- 当前正在执行的 task ID。
- 失败与 unknown 列表。
- 最近一次心跳。
- 预计剩余时间。

### 6.6 异常处理矩阵

| 异常 | 处理 |
|---|---|
| ComfyUI 不可达 | 暂停派发新任务；30 秒间隔探测 3 次；仍失败则计划暂停，不重复提交 |
| POST 超时 | 标记 `unknown`；按请求标识/task ID 对账；禁止自动重提 |
| 409 锁冲突 | 指数退避 1/2/4/8/16 秒，最多 5 次 |
| 数据库锁定 | 使用 busy_timeout；有限重试；仍失败则暂停计划 |
| worker 崩溃 | 重启后按状态机恢复；`submitting` 一律转 `unknown` |
| 15 分钟无进度 | 心跳标记 stale；暂停派发；记录诊断快照 |
| 磁盘低于 5 GB | 停止新提交；保留队列和日志 |
| 端口冲突 | 不杀用户进程；换用配置端口或暂停并报告 |
| 预算达到上限 | 立即停止派发，未执行项保持 planned |
| 出现未知状态 | 停止计划，等待人工对账 |
| H3 状态不明 | 禁止自动重试，只按远端任务查询 |
| 数据回写失败 | 不标记 succeeded；保留远端 task ID，恢复后继续回写 |

### 6.7 日志沉淀

日志分为三层：

1. 进程日志：标准输出与错误。
2. 结构化事件日志：JSONL，一行一个事件。
3. 夜跑结算报告：Markdown + JSON 汇总。

JSONL 最小字段：

```json
{
  "ts": "2026-11-30T23:00:00Z",
  "plan_id": "...",
  "item_id": "...",
  "series_id": "...",
  "slot_id": "...",
  "stage": "submit",
  "status": "unknown",
  "attempt": 1,
  "task_id": "...",
  "spec_hash": "...",
  "error_code": "SUBMIT_TIMEOUT",
  "message": "...",
  "duration_ms": 30000
}
```

日志禁止记录 API key、完整请求头、用户隐私数据。可以记录 Spec 哈希、任务 ID、状态与错误码。

### 6.8 次日人工复核

复核顺序：

1. 先处理 `unknown`，确认是否有重复扣费或重复出图。
2. 核对计划总数、成功数、失败数、候选数与槽位填充率。
3. 检查同槽位是否出现超过 2 条相同 semantic_signature。
4. 检查是否存在跨槽位错误回写。
5. 检查 null 是否被错误排除或错误计入分母。
6. 逐槽位人工晨审，不把自动结果当成 selected。
7. 对失败进行聚类：编译器、主体、构图、色光、风格、服务错误。
8. 检查 01/15 的留白与构图加严项。
9. 更新下一晚 S1–S6 配额，但不回填历史 ledger。
10. 形成次日复盘：哪些槽位需要 fix_spec、redesign、relock。

## 7. 智能体任务卡

### A：数据与迁移智能体

输入：

- 本任务书。
- 现有 `internal/store/store.go`、`internal/store/zmf.go`。
- v2 表字段清单。
- 20261129 导入要求。

任务：

1. 新增九张 v2 表，全部带外键。
2. 扩展 `zmf_spec` 与 `zmf_evidence`。
3. 将 semantic_signature 唯一约束改为同槽位内最多 2 条。
4. 提供 15 槽位模板。
5. 提供 15 类淘汰原因及 responsibility/track 映射。
6. 定位并导入 `samples-public.csv`，全部标记 `scope=experiment`、`batch_id=20261129`、`imported=true`、`series_id=null`。
7. 断言总计 406、四态 43/23/337/3、七个计划计数吻合。
8. 图鉴迁移并保留否定句条目，标注 `inProduction=false` 的非生产风格。

完成标准：

- `go test ./internal/store/... ./internal/importbatch/...` 通过。
- 存量数据不丢失。
- 不修改历史 ledger。

### B：系列业务智能体

任务：

1. 创建 series 时生成 15 个槽位。
2. 实现风格、色光、灯锁、场景族、服饰规则、参考图。
3. 实现晨审两遍流程与九维字段。
4. selected + motion fail 自动降 backup 并标 `motion_risk`。
5. selected + series fail 自动降 backup 并标 `series_mismatch`。
6. 实现主图选择、槽位换序、01/15 约束提示。
7. 实现竖版 Spec：`orientation=portrait`，主体居中偏上，上 15%、下 20% 安全区。
8. 实现 S1–S6 配额与发布记录。

完成标准：

- 领域测试覆盖 15 槽位、降级、配额、竖版 Spec。
- 不直接调用 ComfyUI。

### C：夜跑智能体

任务：

1. 实现 plan/freeze/start/reconcile/retry API。
2. 实现状态机、计划锁、item 锁与请求标识。
3. 实现 submitting 先落账。
4. 实现重启恢复矩阵。
5. 接入 `/api/zmf/generate`，不直接调用 ComfyUI。
6. 实现结果回写 candidate。
7. 实现 watchdog 心跳与 JSONL 事件。
8. 实现夜跑结算报告。

完成标准：

- 冻结后修改返回 409。
- 同一计划重复启动不产生第二批任务。
- `submitting` 重启后零重复提交。
- 已提交任务重启后只查询。
- unknown 不自动重试。
- 夜跑不自动写 selected。
- 夜跑不改 20261129 历史记录。

### D：H3 智能体

任务：

1. 先读取 MiniMax 官方视频生成文档。
2. 核实端点、鉴权、字段、任务查询、结果下载。
3. 文档可读则实现真实客户端，默认仍不发送付费请求。
4. 文档不可读则实现接口与 mock，并明确报告。
5. 实现模板字段替换，不允许自由拼接。
6. 实现 clip 状态、retry_count、cost_usd、verdict。
7. 实现 cut_sheet 导出。
8. API key 只从 keyring 读取，不写日志。

完成标准：

- mock 测试覆盖提交、查询、失败、下载。
- 未核实字段不进入真实请求。
- 状态不明不自动重试。

### E：前端智能体

任务：

1. 实现今日页。
2. 实现世界观工作台。
3. 实现按 series → slot 分组的晨审台。
4. 实现 15 格系列组装台。
5. 实现动态化台。
6. 实现夜跑台账与实时监控。
7. 实现配额单。
8. 实现发布记录。
9. 重构导航，隐藏旧模块但保留代码。
10. 自由画布代码一行不动。

完成标准：

- 页面可在 mock 合同下独立运行。
- 所有按钮有明确加载、成功、失败状态。
- 夜跑页显示 unknown 与心跳。
- 不把自动分显示成人工 selected。

### F：集成验收智能体

任务：

1. 合并 `routes.go`、导航等共享文件。
2. 执行八条硬测试及夜跑故障注入测试。
3. 运行 `go vet ./...`、`go test ./...`、前端测试。
4. 启动网页版，用浏览器验证：
   - 新建 series 与 15 槽位。
   - 晨审加审与降级。
   - 组装换主图与竖版 Spec。
   - 夜跑冻结与状态展示。
   - H3 mock 与 cut_sheet。
   - 发布记录与今日汇总。
   - 自由画布不改变配额。
5. 构建网页版与 Windows 兼容 exe。
6. 写 `ZMF_REPORT.md`。

## 8. 结果交接机制

每个智能体完成后必须返回：

```text
智能体代号：
完成时间：
修改文件清单：
新增公共 API：
新增数据结构：
运行过的测试：
测试结果：
已知问题：
未完成项：
是否需要其他智能体配合：
```

禁止只回复“已完成”。没有文件清单和测试结果的交付视为未完成。

## 9. 冲突处理机制

### 文件所有权

- `internal/store/store.go`：A 所有。
- `internal/zmfseries/template.go`：A 所有。
- `internal/zmfseries/` 其他文件：B 所有。
- `internal/nightrun/`：C 所有。
- `internal/h3/`：D 所有。
- `web/js/views/v2-*.js`、`web/js/v2-api.js`、`web/css/v2.css`：E 所有。
- `routes.go`：总控/F 所有。
- `web/js/app.js`：E 提出 diff，总控合并。
- `web/js/views/canvas.js`：禁止修改。

### 合同变更

任何智能体需要修改共享接口时：

1. 在 `ZMF_V2_API_CONTRACT.md` 写变更提案。
2. 说明影响的调用方。
3. 由总控批准。
4. 所有相关智能体收到变更后再实现。

禁止私自改变字段名、状态枚举或错误码。

### 合并规则

- 优先使用独立 worktree；仓库无基线提交时使用独立目录副本，不新增额外基线提交。
- 子智能体不执行 `git add`、`git commit`、`git push`。
- 总控按文件所有权合并。
- 测试期望值不允许为了通过而修改。
- 同一失败最多修 3 次，仍失败则记录并阻断对应交付，不静默跳过。

## 10. 三个提交关卡

1. `zmf: v2 schema, catalog, slot template`
   - A 交付后提交。
2. `zmf: v2 series loop`
   - B/C 交付并通过核心测试后提交。
3. `zmf: v2 delivery`
   - D/E/F 交付、全量测试与网页验收通过后提交并打 tag。

不 push，不创建或修改 Issue、PR、评论。

## 11. 最终报告模板

```markdown
# ZMF v2 交付报告

## 交付物
- 网页版入口：
- Windows exe（若构建）：
- SHA-256：

## 自动化验证
- go vet：
- go test：
- 前端测试：
- 八条核心测试：

## 数据与导入
- 图鉴迁移：
- 20261129 导入：
- 总数与四态：
- 七个计划计数：

## 夜跑
- 状态机：
- 冻结与 409：
- 重启恢复：
- unknown 对账：
- 日志位置：

## H3
- 官方文档是否读取：
- 真实客户端或 mock：
- 已实现端点：
- 未验证项：

## 未完成项

## 次日人工复核清单
```

## 12. 总控启动提示词

> 你是 ZMF v2 总控工程师。请读取 `ZMF_V2_MULTI_AGENT_PLAN.md` 与本任务书，严格按照文件所有权和共享接口合同，同时启动 A、C、D、E、F 五个智能体；A 的表结构合同冻结后立即启动 B。C 必须独立实现夜跑状态机、冻结、恢复与对账，不直接调用 ComfyUI。所有智能体只写各自负责文件，不提交 Git、不远程写、不真实出图、不调用付费 H3。每完成一波先跑测试，再由总控合并共享文件并执行三个提交关卡。最终交付网页版和 `ZMF_REPORT.md`。
