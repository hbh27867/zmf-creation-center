# ZMF 抽卡改造 P5 阶段报告（夜跑执行层）

> 阶段：P5 · tag `zmf-gacha-p5` · 规格：`ZMF 创作中心最终施工方案.md` P5 章节
> **本阶段为分工异常后的补全交付，作者构成与验收方式见第 7 节第 1 条，请先读那条再读测试结果。**

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| 分支 | `client-v2.1-review` |
| 开工 HEAD | `1419e52`（tag `zmf-gacha-p4`） |
| 开工工作树 | 干净 |
| 工具链 | go1.26.5（绝对路径，不在 PATH） |
| 开工门禁基线 | `go vet ./...` 零输出；全仓 38 包 ok / 0 FAIL |
| 前置跨阶段要求 | P0 的 7 条测试必须仍绿（同包共存） |

---

## 2. 改动清单

全部为**新增文件**，未修改任何既有文件。

```
 internal/nightrun/scheduler.go             | 771 ++++++++++++++++++++
 internal/nightrun/state.go                 | 564 ++++++++++++++++++
 internal/nightrun/reconcile.go             | 112 ++++++
 internal/nightrun/scheduler_gacha_test.go  | 598 +++++++++++++++++++++
 4 files changed, 2045 insertions(+)
```

`git diff --stat` 对已跟踪文件为空（新增文件尚未纳入索引，故用 `wc -l` 与 `git status --porcelain` 佐证）：

```
$ git status --porcelain
?? internal/nightrun/reconcile.go
?? internal/nightrun/scheduler.go
?? internal/nightrun/scheduler_gacha_test.go
?? internal/nightrun/state.go
```

**P0 的三个文件零改动**：`preflight.go`、`model_manifest.go`、`preflight_test.go` 均未出现在 status 中。

---

## 3. 本阶段专有内容

### 3.1 状态机转换表

合法状态集合：`queued`、`submitting`、`accepted`、`running`、`done`、`failed`、`unknown`、`skipped`。

| 从 | 允许到 | 说明 |
|---|---|---|
| `queued` | `submitting`、`skipped`、`failed` | 装填后进入提交 |
| `submitting` | `accepted`、`failed`、`unknown` | 提交回执丢失 → `unknown` |
| `accepted` | `running`、`failed`、`unknown` | 已有 prompt_id |
| `running` | `done`、`failed`、`unknown` | 轮询结果 |
| `done` / `failed` / `unknown` / `skipped` | — | 终态，不可再转 |

非法转换由 `TransitionTask` 拒绝并返回错误，**不改动状态**（`TestTransitionRejectsIllegal` 锁定）。

### 3.2 超时与 unknown 的处理决策

| 时机 | 判定 | 动作 | 是否重发 |
|---|---|---|---|
| 提交前超时（未拿到 prompt_id） | `isTimeout` 且仍有重试次数 | 记 `submit_retry` 事件，重试 | 是（最多 `MaxSubmitAttempts`，默认 2） |
| 提交返回 4xx（非 408/429） | `isDefiniteReject` | `failed`，记拒绝原因 | 否 |
| 提交返回 OOM | `isComfyOOM`（含 `out of memory` / `allocation on device` / 独立词 `oom`） | `failed`，**参数不变** | 否 |
| 提交结果不明（网络中断、重试耗尽） | 兜底 | `unknown`，只对账 | **绝不重发** |
| 已拿到 prompt_id 后等待超时 | `TaskTimeout`（默认 30 分钟） | `unknown`，只查 `/history` | **绝不重发** |
| 轮询被中断 | `Sleep` 返回错误 | `unknown` | 否 |

`unknown` 的任务在 `Run` 中不会被装填（只处理 `queued`），因此不存在"重启后又发一次"的路径。

### 3.3 对账报告字段（`reconcile.go`）

`ReconcileReport` 为纯只读观测，**不写任何任务状态**：

| 字段 | 含义 |
|---|---|
| `plan_id` | 计划 |
| `planned` | 计划任务总数 |
| `completed` / `failed` / `unknown` / `skipped` / `queued` | 各状态计数 |
| `missing_artifacts` | 状态为 done 但 `output_path` 为空或文件不存在的 `idem_key` 列表 |
| `orphan_artifacts` | 产物目录中没有任何任务认领的图片文件名 |

### 3.4 其他已实现要点

- **并发恒为 1**：`Run` 起 **一个** worker goroutine + 容量 1 的 channel，无 worker pool。
- **幂等键**：`{job_id}#s{seed}`（`IdemKey`），`zmf_run_tasks` 主键。
- **产物不覆盖**：`{job}_s{seed}.png` → `_r2` → `_r3`（最多 100 轮），落盘用 `O_EXCL`。
- **心跳**：`HeartbeatPath` 原子写（临时文件 + rename），JSON 含 `plan_id`/`job_id`/`idem_key`/`status`/`updated_at`，按 `HeartbeatInterval`（默认 30s）节流，任务起止强制写。
- **磁盘硬停**：`DiskFree < MinFreeBytes`（默认 2 GiB）→ 停止装填、写 `disk_low` 事件、`summary.Paused=true`。
- **ETA**：最近 10 条 `duration_ms` 均值；**不足 10 条返回「未知」**，不编数字。
- **冻结快照只读**：`checkFrozen` 仅校验 `plan_id` 身份，全程不写 `frozen_plan.json`。
- 表：`zmf_run_tasks`、`zmf_run_events`（`CREATE TABLE IF NOT EXISTS`，幂等）。

---

## 4. 测试结果

命令原文与退出码：

```
$ "C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe" test -count=1 -run 'TestScheduler|TestIdempotent|TestUnknown|TestTimeout|TestOOM|TestFailedTask|TestFrozen|TestOutput|TestResume|TestHeartbeat|TestEta|TestDiskLow|TestReconcile|TestTransition' -v ./internal/nightrun/
--- PASS: TestSchedulerSerialOnly (0.25s)
--- PASS: TestIdempotentSkipsDone (0.13s)
--- PASS: TestUnknownNeverResubmits (0.09s)
--- PASS: TestTimeoutAfterPromptIdQueries (0.13s)
--- PASS: TestOOMNoParamDowngrade (0.19s)
--- PASS: TestFailedTaskNotBlockBatch (0.27s)
--- PASS: TestFrozenPlanNotWritten (0.14s)
--- PASS: TestOutputNotOverwritten (0.14s)
--- PASS: TestResumeFromCheckpoint (0.29s)
--- PASS: TestHeartbeatWritten (0.14s)
--- PASS: TestEtaUnknownWhenInsufficient (0.17s)
--- PASS: TestDiskLowPausesFill (0.10s)
--- PASS: TestReconcileReportsMissingAndOrphan (0.13s)
--- PASS: TestTransitionRejectsIllegal (0.00s)
ok  github.com/hbh27867/zmf-creation-center/client/internal/nightrun  2.354s
exit code 0
```

| ID | 测试函数 | 结果 | 锁定行为 |
|---|---|---|---|
| T-P5-01 | `TestSchedulerSerialOnly` | PASS | 在飞任务峰值恒为 1 |
| T-P5-02 | `TestIdempotentSkipsDone` | PASS | 已 done 的幂等键不再提交 |
| T-P5-03 | `TestUnknownNeverResubmits` | PASS | unknown 不提交、不查询 |
| T-P5-04 | `TestTimeoutAfterPromptIdQueries` | PASS | 有 prompt_id 后超时只查 `/history` |
| T-P5-05 | `TestOOMNoParamDowngrade` | PASS | OOM 后 megapixels/steps 与前一任务完全相同 |
| T-P5-06 | `TestFailedTaskNotBlockBatch` | PASS | 单任务失败不阻塞后续 |
| T-P5-07 | `TestFrozenPlanNotWritten` | PASS | `frozen_plan.json` SHA-256 不变 |
| T-P5-08 | `TestOutputNotOverwritten` | PASS | 同名产物 → `_r2`，原文件内容不变 |
| T-P5-09 | `TestResumeFromCheckpoint` | PASS | 中断重启只跑未完成 |
| T-P5-10 | `TestHeartbeatWritten` | PASS | 心跳文件存在、含 plan_id 与 updated_at |
| T-P5-11 | `TestEtaUnknownWhenInsufficient` | PASS | 样本 <10 → ETA 文案「未知」 |
| T-P5-12 | `TestDiskLowPausesFill` | PASS | 磁盘不足 → 零提交 + `disk_low` 事件 |
| 附-1 | `TestReconcileReportsMissingAndOrphan` | PASS | 缺失产物与孤儿产物均被报出，状态不变 |
| 附-2 | `TestTransitionRejectsIllegal` | PASS | `done → running` 被拒绝且不改状态 |

**测试总数说明**：规格 P5 列 12 条，本阶段实交 **14 条**。多出的 2 条是 `reconcile.go` 与状态机的覆盖——规格要求交付 `reconcile.go` 但未给它命名测试，若不补则对账逻辑无测试。此处如实标注为「附加测试」，不计入规格的 12 条。

门禁三条：

```
$ ...\go.exe vet ./...
exit code 0，零输出

$ ...\go.exe test -count=1 ./internal/nightrun/
ok  github.com/hbh27867/zmf-creation-center/client/internal/nightrun  3.818s

$ ...\go.exe test -count=1 ./...
exit code 0，38 包 ok，0 FAIL
```

**负向验证**：把 `DefaultMinDiskFreeBytes` 从 `2<<30` 改成 `1<<20`，`TestDiskLowPausesFill` 立即 FAIL（`磁盘不足时 summary.Paused = false`），已还原并复跑全绿。

---

## 5. 跨阶段复跑

P0 的 7 条（同包，必须仍绿）：

```
$ ...\go.exe test -count=1 -run 'TestPreflight|TestManifest' -v ./internal/nightrun/
7 条 --- PASS（计数 7）
```

逐条：`TestPreflightBlocksMissingNodeClass`、`TestPreflightBlocksMissingInputName`、`TestPreflightBlocksMissingModelFile`、`TestPreflightWarnHashChange`、`TestPreflightPassAllOk`、`TestManifestAcceptRejectShortReason`、`TestPreflightNeverSubmitsToComfy` —— **7/7 PASS**。

---

## 6. 红线机械核验

```
$ git diff --name-only -- internal/zmf/compile web zmf-data.js go.mod go.sum internal/server internal/zmf/gene internal/zmf/pool internal/zmf/director internal/zmf/geneengine
（空）

$ git diff --name-only -- internal/nightrun/preflight.go internal/nightrun/model_manifest.go internal/nightrun/preflight_test.go
（空）

$ git status --porcelain
?? internal/nightrun/reconcile.go
?? internal/nightrun/scheduler.go
?? internal/nightrun/scheduler_gacha_test.go
?? internal/nightrun/state.go
```

- `go.mod` / `go.sum`：零改动，未新增依赖。
- `internal/zmf/compile/`：零改动。
- P0 三个文件：零改动。
- `t.Skip` / `t.Skipf`：`grep -rn "t.Skip" internal/nightrun/scheduler_gacha_test.go` 无匹配。
- 3415 端口未占用；全程未连接真实 ComfyUI（全部 `fakeComfy` 桩）。

---

## 7. 偏差与未完成项

1. **【最重要】本阶段不是标准的「施工 B → 独立验收 V」交付**。P5 施工智能体在写完 `scheduler.go`（771 行）与 `state.go`（564 行）后被平台限流中断（429），未产出 `reconcile.go`、测试与报告。为避免 tag 链断裂，由**编排者本人**补写 `reconcile.go`、14 条测试与本报告。后果：**P5 缺少独立的第三方验收环节**，门禁虽由编排者亲自执行并留了原始输出，但"运动员兼裁判"的结构性风险真实存在。P6 之前建议人工抽查本阶段（抽查方法见运行手册第 11 节第 6 条）。
2. **文件名偏离规格**：规格写 `scheduler.go` / `state.go` / `reconcile.go`，实际文件名与之一致；测试文件按避撞名原则命名为 `scheduler_gacha_test.go`（规格未指定测试文件名）。`scheduler.go` 与 `state.go` 未加 `gacha` 前缀，经确认与包内既有文件无类型/函数撞名。
3. **测试数 14 条 ≠ 规格 12 条**：多出 2 条为 `reconcile.go` 与状态机补充，已单列标注（见第 4 节）。
4. **提交请求体不是冻结工作流**：`buildSubmit` 构造的是最小可读结构（CLIPTextEncode ×2 + EmptyLatentImage + KSampler），真实参数通过 `extra_data.zmf` 携带。规格要求"继续经过统一 Resolve → Validate → Compile → Apply 链路"，本阶段**未接线**到既有链路，`internal/zmf/compile/` 保持零改动。真实接线属 P6。
5. **`Params` 只有 `megapixels` 与 `steps`**：规格未定义完整参数集，其余沿用冻结工作流默认值。
6. **`ComfyOutputDir` 为空时只记录目标路径、不复制文件**：这是为无 ComfyUI 环境下的测试与"仅登记"场景留的开关，生产必须配置。
7. **产物接管只取 `history.Images[0]`**：一张任务一张图，与 `batch_size=1` 一致；多图场景未实现。
8. **孤儿产物判定只认图片扩展名**（`.png/.jpg/.jpeg/.webp`），其他文件不参与对账。
9. **`zmf_run_events` 无 `plan_id` 列**：沿用既有 schema，`plan_id` 放在 `detail` JSON 里，查询需扫 detail。
10. **ETA 只统计 `status='done'`**：failed/unknown 的耗时不计入，避免把失败快慢混进估算。
11. **未实现「按 plan 并发多计划」**：规格要求夜跑串行，本阶段一个 plan 一个 scheduler 实例，多计划并行未提供。
12. **`Stop()` 只停止装填**：在飞任务跑完才退出，这是规格要求的行为，但意味着"立即停"不可用，需要外部 kill。
13. **`TestOOMNoParamDowngrade` 的 OOM 判定依赖错误文本**：桩用 `Invalid("COMFY_OOM", "CUDA out of memory")` 触发，真实 ComfyUI 的 OOM 文案若变化需同步维护 `containsOOM` 词表。

---

## 8. 下一阶段前置条件

1. 编排者提交（提交信息 `zmf: gacha P5 nightrun scheduler state and reconcile`）并打 tag `zmf-gacha-p5`。
2. 提交后 `git status --porcelain` 为空，`git rev-parse HEAD` = tag 指向提交。
3. 门禁复核：`go vet ./...` 零输出；`go test -count=1 ./internal/nightrun/` 全绿（含 P0 的 7 条）；`go test -count=1 ./...` 38 包 ok。
4. P6 只允许新增前端文件与接线，不得修改 P5 的四个文件；如需在 `Start` 边界接入预检门禁（P0 的 `RequirePass`），只能在 `internal/server` 层调用，不得改 `Service.Start` 语义。
5. **P6 开工前建议先人工抽查 P5**（第 7 节第 1 条的结构性风险）。
