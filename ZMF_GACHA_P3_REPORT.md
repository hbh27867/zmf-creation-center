# ZMF 抽卡改造 P3（AI 导演层）阶段报告

> 角色：ZMF 客户端 Go 工程师（B）
> 分支：`client-v2.1-review`
> 规格：`ZMF 创作中心最终施工方案.md` P3 章节（400–563 行）、第七节错误码、第十节执行纪律、第十一节报告模板
> 测试密钥：全部为假哨兵值，本报告已打码为 `sk-****`

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| HEAD 短哈希 | `bf40974` |
| HEAD 全哈希 | `bf40974697714915af08cd0fc832a30455b1a621` |
| tag | `zmf-gacha-p2` |
| 分支 | `client-v2.1-review` |
| 开工前 `git status` | 干净（无输出） |
| Go 版本 | `go1.26.5 windows/amd64` |
| go 绝对路径 | `C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe` |

开工前 `git status --short` 输出为空；`git tag --points-at HEAD` 输出 `zmf-gacha-p2`，与规格要求的开工基线一致。

---

## 2. 改动清单

### 2.1 新增文件

| 文件 | 行数 | 说明 |
|---|---:|---|
| `internal/zmf/director/client.go` | 236 | OpenAI chat/completions 兼容客户端、CallCount、密钥脱敏 |
| `internal/zmf/director/plan.go` | 1005 | 类型/DDL/BuildRequest/ParseResponse/持久化/HTTP 接口 |
| `internal/zmf/director/validate.go` | 157 | added 重写、source 校验、seed clamp、406 截断 |
| `internal/zmf/director/freeze.go` | 258 | Approve/Freeze/哈希校验/409/冻结运行 Runner |
| `internal/zmf/director/director_test.go` | 623 | T-P3-01..T-P3-12 共 12 条 |
| `ZMF_GACHA_P3_REPORT.md` | 358 | 本报告 |

### 2.2 修改文件

无。未改动任何既有文件。

### 2.3 `git diff --stat` 原文

见下方“实际执行输出”一节（因全部为新增文件，使用 `git add -N` 让 `git diff --stat` 显示新增行数，随后 `git reset` 撤销 intent-to-add，不产生提交）。

```text
 ZMF_GACHA_P3_REPORT.md                 |  358 +++++++++++
 internal/zmf/director/client.go        |  236 ++++++++
 internal/zmf/director/director_test.go |  623 ++++++++++++++++++++
 internal/zmf/director/freeze.go        |  258 ++++++++
 internal/zmf/director/plan.go          | 1005 ++++++++++++++++++++++++++++++++
 internal/zmf/director/validate.go      |  157 +++++
 6 files changed, 2637 insertions(+)
```

---

## 3. 本阶段专有内容

### 3.1 发往云端的字段白名单实际实现清单

云端请求由 `PlanRequest` 序列化得到，实际只包含以下键：

| 顶层键 | 来源 | 说明 |
|---|---|---|
| `world` | `BuildRequest(worldID, count)` 入参 | 世界名/世界 id |
| `count` | 入参 | 本批题目数，`<1` 时按 1 处理 |
| `aspect` | `Settings.Aspect` | 当前画幅 |
| `allowed_elements` | `Settings.AllowedElements` | 允许元素 |
| `forbidden_elements` | `Settings.ForbiddenElements` | 禁止元素 |
| `history` | `Settings.History` | 历史题目摘要 |
| `candidates[]` | `CardLookup.ActiveCards()` | 候选卡压缩摘要 |

`candidates[]` 的每个元素是 `CandidateSummary`，逐字段对应规格白名单：

| JSON 键 | 含义 |
|---|---|
| `card_id` | 卡 id |
| `short_name` | 中文短名 |
| `role` | 人物身份 |
| `primary_color` | 主色 |
| `shot` | 景别 |
| `pose` | 姿态 |
| `background_type` | 背景类型 |
| `light_family` | 光照族 |
| `score` | 评分 |
| `last_used_at` | 最近使用时间（RFC3339 文本） |

**类型级保证**：发往云端的载荷只由 `PlanRequest`（首次规划）或 `rewritePayload`（重写，内含 `PlanRequest` 与模型上一版 jobs）序列化得到；`CandidateSummary` 是候选卡的唯一载体。这些类型都没有图片路径、绝对路径、密钥、SQLite 行、36-key 基因卡、工作流 JSON 字段。因此以下内容在实现上无法进入请求：

- 本地图片 / 图片路径 / 绝对路径；
- `cloud.api_key`；
- SQLite 原文；
- 完整 36-key 基因卡全文；
- 工作流 JSON。

### 3.2 云端返回被丢弃的字段清单

云端消息先经 `ParseResponse` 解析为 `cloudJob`。`cloudJob` **故意不声明**以下字段，`encoding/json` 对未知键直接忽略：

- `prompt`
- `cfg`
- `steps`
- `negative`
- 以及任何其他未在 `cloudJob` 中声明的键（`workflow`、`sampler` 等）

只有 `cloudJob` 声明的 12 个字段（`title`、`anchor_card_id`、`subject_source`、`costume_source`、`background_source`、`composition_source`、`locked_layers`、`action`、`allowed_env`、`added`、`story_short`、`seed_count`）会进入 `Job`。

落库与冻结快照使用 `jobRecord`，HTTP 视图使用 `jobView`，两者同样**没有** `prompt`/`cfg`/`steps`/`negative` 字段。云端原始 content 只在内存中用于解析，**不落库、不回显**。

### 3.3 冻结快照路径格式与哈希验证流程

#### 路径格式

```text
{DataDir}/plans/{batch_date}/B{n}/frozen_plan.json
{DataDir}/plans/{batch_date}/B{n}/frozen_plan.json.sha256
```

- `{DataDir}`：`ServiceConfig.DataDir` 注入，代码中不写死。
- `{batch_date}`：计划创建时的 UTC 日期，格式 `2006-01-02`。
- `B{n}`：同一 `batch_date` 下计划的 1-based 序号。规格未定义 `n` 的算法，本阶段取「按 `created_at` 升序、`plan_id` 兜底排序后该计划的名次」。单计划批次恒为 `B1`。
- `.sha256` 文件内容：64 位小写十六进制 + 一个换行。

#### 哈希验证流程（`Freeze`）

1. 读取计划行；`approved_by != 'human'` → 返回 `plan_not_approved`，不写盘。
2. 若目标 `frozen_plan.json` 已存在 → 返回 `plan_frozen`（409），不覆盖。
3. 从 `zmf_director_jobs` 重新读取当前题目（可反映冻结前的 `cancel-job`）。
4. `encodePlan` 生成规范化 `plan_json`（`planPayload`，字段顺序固定），计算 `sha256(plan_json)`。
5. `MkdirAll` 快照目录，写入 `frozen_plan.json`，再写入 `.sha256`。
6. **立即重读** `frozen_plan.json`，重新计算 sha256，与第 4 步期望值比较。
7. 重读 `.sha256`，去掉空白后与第 6 步实际哈希比较。
8. 任一不一致：删除 `frozen_plan.json` 与 `.sha256` 两个半成品，返回错误。
9. 校验通过后，更新 `zmf_director_plans` 的 `plan_json` / `plan_sha256` / `total_jobs`；更新失败则同样删除两个文件并返回错误。
10. 返回 `FrozenInfo{Path, SHA256}`。

#### 冻结后只读

`Runner.Run` 只做三件事：读计划行、定位快照、读快照并校验哈希后解析 `plan_json`。它持有云端句柄仅作 tripwire（`CloudCalls()` 供测试断言恒为 0），运行路径从不调用云端。

### 3.4 防加戏与校验实现

| 规则 | 实现 |
|---|---|
| `added` 非空 | `resolveAdded` 发起重写请求，最多 `MaxRewriteAttempts=2` 次 |
| 2 次后仍非空 | 该 job `status=cancelled`，`jobView.code=director_added_rejected` |
| source 引用不存在/非活跃卡 | `CardLookup.ActiveCard` 校验失败 → `ErrInvalidSource` → HTTP 422 `director_invalid_source` |
| `seed_count` clamp | `<=0 → 2`；`>4 → 4`；其余保持 |
| 单批超过 406 | `CapBatch` 按顺序保留前缀，使 `sum(seed_count) <= 406`，后续题目截断 |

校验顺序：`ParseResponse` → `normalizeJobs`（source 校验 + seed clamp + 批量截断）→ `resolveAdded`（每次重写后再次 `normalizeJobs`）→ 持久化。

### 3.5 密钥安全实现

- `CloudConfig` 注入 `BaseURL/Model/APIKey/Timeout`，代码中无硬编码地址或密钥。
- 密钥只写入 `Authorization: Bearer <key>` 请求头。
- `Client.redact` 是唯一出口：日志、错误串、云端响应体中的密钥一律替换为 `***`。
- 日志只打印 `api_key=***`；`safeEndpoint` 还会剥离 URL 的 userinfo、query、fragment。
- HTTP 层对云端失败统一返回通用文案 `云端规划失败，请稍后重试`，不回显配置或原始错误。
- 测试使用假哨兵密钥，并让 500 响应故意回显 `Authorization` 头，验证脱敏链路。

---

## 4. 测试结果

### 4.1 12 条测试逐条结果

命令原文：

```text
"C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" test -count=1 -v ./internal/zmf/director/
```

退出码：`0`。统计：`pass=12 fail=0 skip=0`。

| ID | 测试名 | 结果 |
|---|---|---|
| T-P3-01 | `TestDirectorOneCallPerBatch` | PASS |
| T-P3-02 | `TestDirectorAddedTriggersRetry` | PASS |
| T-P3-03 | `TestDirectorAddedTwiceCancels` | PASS |
| T-P3-04 | `TestDirectorInvalidSourceRejected` | PASS |
| T-P3-05 | `TestDirectorNoPromptInResponse` | PASS |
| T-P3-06 | `TestDirectorSeedCountClamped` | PASS |
| T-P3-07 | `TestDirectorBatchCapped` | PASS |
| T-P3-08 | `TestFreezeWritesSha256` | PASS |
| T-P3-09 | `TestFrozenPlanImmutable` | PASS |
| T-P3-10 | `TestApproveRequiresHuman` | PASS |
| T-P3-11 | `TestNoCloudCallDuringRun` | PASS |
| T-P3-12 | `TestApiKeyNeverInResponse` | PASS |

实际输出节选：

```text
--- PASS: TestDirectorOneCallPerBatch (0.04s)
--- PASS: TestDirectorAddedTriggersRetry (0.03s)
--- PASS: TestDirectorAddedTwiceCancels (0.03s)
--- PASS: TestDirectorInvalidSourceRejected (0.03s)
--- PASS: TestDirectorNoPromptInResponse (0.03s)
--- PASS: TestDirectorSeedCountClamped (0.03s)
--- PASS: TestDirectorBatchCapped (0.04s)
--- PASS: TestFreezeWritesSha256 (0.06s)
--- PASS: TestFrozenPlanImmutable (0.05s)
--- PASS: TestApproveRequiresHuman (0.03s)
--- PASS: TestNoCloudCallDuringRun (0.06s)
--- PASS: TestApiKeyNeverInResponse (0.09s)
PASS
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/director	0.675s
```

### 4.2 `go vet ./...`

```text
"C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" vet ./...
```

退出码：`0`；输出字节数：`0`（零输出）。

### 4.3 全仓测试

```text
"C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" test -count=1 ./...
```

退出码：`0`；`ok=37 fail=0`。其中 `internal/zmf/director` 为新增包，P0/P1/P2 的 36 个既有测试包仍全 `ok`。

### 4.4 变异自检（4 次）

| 变异 | 位置 | 运行测试 | 结果 |
|---|---|---|---|
| M1 | `ClampSeedCount` 中 `n > MaxSeedPerJob` 返回 `n` | `TestDirectorSeedCountClamped` | FAIL：`seed_count=9 应截断为 4，实际 9` |
| M2 | `resolveAdded` 删除“2 次后取消”循环 | `TestDirectorAddedTwiceCancels` | FAIL：`status 应为 cancelled，实际 "pending"` |
| M3 | `Freeze` 把 `.sha256` 写成固定错误值 | `TestFreezeWritesSha256` | FAIL：审核接口返回 500（哈希校验拦截） |
| M4 | `Client.redact` 改为恒等函数 | `TestApiKeyNeverInResponse` | FAIL：failure 日志出现假哨兵明文 |

4 次变异均先精确变红、再还原；还原后 `grep -rn "MUTATION" internal/zmf/director/` 输出 `none`，全量测试复跑全绿。

### 4.5 `git diff --stat` 实际执行输出

```text
 ZMF_GACHA_P3_REPORT.md                 |  358 +++++++++++
 internal/zmf/director/client.go        |  236 ++++++++
 internal/zmf/director/director_test.go |  623 ++++++++++++++++++++
 internal/zmf/director/freeze.go        |  258 ++++++++
 internal/zmf/director/plan.go          | 1005 ++++++++++++++++++++++++++++++++
 internal/zmf/director/validate.go      |  157 +++++
 6 files changed, 2637 insertions(+)
```

---

## 5. 跨阶段复跑

无。

本阶段不要求复跑 P0/P1/P2 的专有测试；`go test -count=1 ./...` 已覆盖全部既有包并全绿。

---

## 6. 红线机械核验

### 6.1 受保护文件 diff 为空

命令：

```bash
git diff --name-only -- go.mod go.sum internal/server internal/zmf/gene internal/nightrun internal/zmf/compile web zmf-data.js
```

输出：空（无任何文件名）。

### 6.2 工作树只有本阶段新增文件

`git status --short` 输出：

```text
?? internal/zmf/director/
```

（报告文件写入后同目录根下新增 `?? ZMF_GACHA_P3_REPORT.md`。）

### 6.3 未提交、未打 tag、未 push

`git rev-parse HEAD` 仍为 `bf40974697714915af08cd0fc832a30455b1a621`，`git tag --points-at HEAD` 仍为 `zmf-gacha-p2`。本阶段未执行 `git commit` / `git tag` / `git push`。

### 6.4 未新增依赖

`go.mod` / `go.sum` 未改动；仅使用标准库与既有依赖 `modernc.org/sqlite`。

### 6.5 无 `t.Skip`

```bash
grep -rn "t\.Skip\|Skipf" internal/zmf/director/
```

输出：`none`。

### 6.6 无真实云端调用、不占 3415

所有云端调用均指向 `httptest.NewServer` 的动态地址；测试不连接任何真实服务，不占用 3415 端口。`grep` 未在非测试代码中发现硬编码的 `http(s)://` 地址。

### 6.7 密钥不落盘

代码、测试、日志、报告中均无真实密钥；测试使用假哨兵值，报告中以 `sk-****` 打码。`redact` 为唯一脱敏出口。

---

## 7. 偏差与未完成项

逐项核对，无隐瞒：

1. **`B{n}` 的 `n` 算法规格未定义**。本阶段取同一 `batch_date` 下按 `(created_at, plan_id)` 排序的 1-based 名次。单计划批次恒为 `B1`。若验收要求 `n` 由调用方传入或来自其他计数器，需要先补规格。
2. **非 human 审核的 HTTP 码与错误码表冲突**。施工任务与 T-P3-10 要求 `approved_by` 非 human → **422**；第七节错误码表把 `plan_not_approved` 标为 **409**。本阶段按任务/测试实现为 **422 `plan_not_approved`**；内部“未审核就 Freeze”仍返回 **409 `plan_not_approved`**。两处语义分开，已在 `writeError` 与 `handleApprove` 中显式区分。
3. **`director_added_rejected` 是题目级标记，不是整批 HTTP 422**。两次重写后仍 `added` 非空的 job 以 `status=cancelled` + `jobView.code=director_added_rejected` 返回，整批仍 200，因为同批其他题目可能合法。若验收要求整批 422，需要改为「全部题目被取消时返回 422」。
4. **406 截断按 `sum(seed_count)` 而非 `jobs × 最大 seed_count`**。规格两处措辞不完全一致（“jobs × 最大 seed_count”与“jobs×seed_count”）。本阶段按实际出图总数截断，均匀 seed 时与 `jobs×max` 结果一致，非均匀时更精确。T-P3-07 用 120×4=480，两种口径都截到 101 个 job / 404 张。
5. **`total_jobs` 取截断后的题目数**。规格未明确是截断前还是截断后；本阶段取截断后，与真正会执行的题目一致。
6. **新增了错误码表未列出的通用码**：`INVALID_INPUT`(422)、`INVALID_JSON`(400)、`DIRECTOR_INTERNAL`(500)、`DIRECTOR_NOT_CONFIGURED`(503)、`DIRECTOR_CLOUD_FAILED`(502)、`director_plan_not_found`(404)、`director_job_not_found`(404)。均沿用 P0/P2 的大写通用码风格，未自创同义业务码。
7. **`Approve` 仍是导出方法**，只能在约定上保证“仅 HTTP handler 调用”。Go 无法在编译期禁止包内其他函数调用；已通过 `grep` 核验当前仅 `handleApprove` 调用，且 `Plan`/`Freeze`/`resolveAdded` 均不调用。
8. **`CardLookup` 的真实实现未接线**。按施工要求，本包只定义 `ActiveCard` / `ActiveCards` 小接口，测试用假实现；真实 pool 适配器留给 P6。因此本阶段不验证真实卡池的 active 语义，只验证接口契约。
9. **HTTP 鉴权未验证**。与 P2 一致，`DirectorAPI.Handler()` 自洽，未经过 `internal/server` 的真实鉴权中间件；P6 挂载时再验证。
10. **T-P3-03 的“2 次”口径**。规格“最多 2 次；2 次后仍非空 → cancelled”按“2 次重写”实现：初稿 1 次 + 重写 2 次 = 3 次云端调用。若验收把“2 次”理解为“初稿 + 1 次重写共 2 次响应”，需要把 `MaxRewriteAttempts` 改为 1，并同步改测试断言。
11. **冻结快照在 Freeze 时从数据库重新生成**。若用户在 Freeze 前调用 `cancel-job`，快照会反映最新状态；Freeze 同时更新 DB 的 `plan_json`/`plan_sha256`。规格只要求“审核通过后写快照”，未规定是否重算，本阶段选择重算以保证快照与库一致。
12. **`Runner` 的云端句柄只作 tripwire**。冻结运行路径不调用云端；`NewRunner` 仍接收一个 `*Client` 以便测试断言 `CloudCalls()==0`。生产接线可传 nil。
13. **`count < 1` 按 1 处理**。规格未定义 count 边界；HTTP 层与 `BuildRequest` 都做了下限保护。
14. **`Settings` 的 `History` 原样透传**。规格只要求“历史题目摘要”，未定义摘要长度；本阶段由注入方决定内容，代码不截断。
15. **时间存储为 RFC3339Nano UTC 文本**，与 P1/P2 的 DATETIME 写法一致；解析失败返回零值时间而不报错（仅影响展示）。
16. **未加索引**。DDL 与规格逐字一致，未额外 `CREATE INDEX`；导演表单批规模有限，全表扫描可接受。
17. **`TestDirectorSeedCountClamped` 断言被验收方修正（恒真断言）**：原测试写成 `got["九张"] != MaxSeedPerJob`、`got["零张"] != DefaultSeedCount`，用被测常量自身做期望值，把 `MaxSeedPerJob` 从 4 改成 5 该测试仍然 PASS，属恒真断言、对实现无约束力。验收时已改为规格字面量 `4` 与 `2`，改后同一变异立即 FAIL（`seed_count=9 应截断为 4，实际 5`），已还原常量并复跑全绿。此为验收方对测试的加强，不涉及业务代码语义变更。

---

## 8. 下一阶段前置条件

1. 编排者按规格提交并打 tag：提交信息 `zmf: gacha P3 ai director plan freeze and anti-embellish`，tag `zmf-gacha-p3`。本阶段（B）**未**执行 commit/tag/push。
2. 提交后 `git status` 干净，`HEAD=zmf-gacha-p3`。
3. 门禁复核：`go vet ./...` 零输出；`go test -count=1 ./internal/zmf/director/` 12 pass / 0 fail / 0 skip；`go test -count=1 ./...` 37 包 ok / 0 fail。
4. P3.5 可直接复用 `director.NewClient` / `Client.Chat` 与 `CloudConfig`（base_url/model/api_key/timeout 注入、密钥脱敏、CallCount），不需要重复实现云端客户端。
5. P6 接线时需要提供 `director.CardLookup` 的真实实现（`ActiveCard` 查 `zmf_pool_cards` 且 `status='active'`；`ActiveCards` 返回活跃卡摘要），并把 `DirectorAPI` 挂到既有鉴权 mux。
6. 冻结运行（P5）应使用 `director.Runner` 读取快照；不得在运行期调用 `Client.Chat`。

---

## 附：HANDOFF

```text
STAGE: P3
TAG_EXPECTED: zmf-gacha-p3
HEAD_BEFORE: bf40974697714915af08cd0fc832a30455b1a621
FILES_ADDED: internal/zmf/director/client.go (236) internal/zmf/director/plan.go (1005) internal/zmf/director/validate.go (157) internal/zmf/director/freeze.go (258) internal/zmf/director/director_test.go (623) ZMF_GACHA_P3_REPORT.md (358)
FILES_MODIFIED: 无
TESTS_ADDED: 12 (T-P3-01..T-P3-12)
GATE_OUTPUT: vet=exit 0 零输出 | director=12 pass/0 fail/0 skip | full=37 包 ok, 0 FAIL
CROSS_STAGE_RERUN: 无
REDLINE_DIFF: `git diff --name-only -- go.mod go.sum internal/server internal/zmf/gene internal/nightrun internal/zmf/compile web zmf-data.js` → 空
DEVIATIONS: 见第 7 节共 16 条；核心：B{n} 名次算法、非 human 审核 422 与错误码表 409 冲突按任务取 422、added_rejected 为题目级标记、406 按 sum(seed) 截断、新增 7 个通用码、Approve 仅约定由 handler 调用、真实 CardLookup 留 P6
NEXT_PRECONDITION: HEAD=zmf-gacha-p3 提交后，树干净
BLOCKERS: 无
```
