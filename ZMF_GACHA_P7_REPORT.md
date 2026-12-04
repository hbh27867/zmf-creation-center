# ZMF 抽卡改造 P7 阶段报告（接线与独立验收）

> 阶段：P7 · tag `zmf-gacha-p7` · 规格：`ZMF 抽卡 P7 接线与独立验收施工命令（无人值守）.md`
> 基线 tag：`zmf-gacha-p6`（`c564941`）

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| 分支 | `client-v2.1-review` |
| 开工 HEAD | `c564941` = tag `zmf-gacha-p6`（`git describe --tags --exact-match` 输出 `zmf-gacha-p6`） |
| 开工工作树 | 干净（`git status --porcelain` 为空） |
| Go | go1.26.5（绝对路径，不在 PATH） |
| 后端基线 | `go vet ./...` 零输出；`go test -count=1 ./...` = 38 包 ok / 0 FAIL；`--- PASS` 539 条 |
| 前端基线 | `node --test web/js/*.test.js web/js/views/*.test.js` = 167 pass / 0 fail |
| P5 来源取证 | `git log --stat zmf-gacha-p4..zmf-gacha-p5` + `handoff/gacha/runlog.jsonl` 的 P5 四条记录 |

**基线偏差（如实记录）**：首次后端基线跑出 1 条 FAIL —— `internal/jobs/TestDefaultWorkersIsFiveAndQueuesExcess`（10.18s，`timed out waiting for 7 images to finish (maxInFlight=5)`）。隔离复跑 3/3 通过（0.45s/0.44s/0.47s），全仓复跑 38 包全绿，判定为全仓并行编译+测试负载下的既有计时抖动，与本阶段无关，未做任何修改。该抖动在 P4、P5 阶段同样出现过，P7 全量门禁期间又复现 2 次，均隔离确认后复跑取干净基线。

**高风险文件清单**（P5 施工者 B 被 429 中断后由编排者补写的文件）：

| 文件 | 来源 | 附加标记 |
|---|---|---|
| `internal/nightrun/reconcile.go` | 编排者补写 | — |
| `internal/nightrun/scheduler_gacha_test.go` | 编排者补写的 14 条测试 | — |
| `internal/nightrun/scheduler.go` | P5 施工者 B 写，**P7-C 期间 +35 行** | 跨阶段改动，交 V 重点查「状态不明只查询」 |

---

## 2. 改动清单

```
 internal/server/server.go                     |  +7
 internal/server/v2_integration.go             |  +5
 internal/zmf/gene/extract_spec.go             |  +4
 internal/zmf/pool/pool.go                     | +37
 internal/nightrun/scheduler.go                | +35
 web/js/zmf-labels.js                          | +25
 web/js/views/gacha.test.js                    | +59 / -2
 web/js/views/gacha.js                         |  +3 / -1
 新增：
 internal/zmf/routes_manifest.go               |  71
 internal/zmf/routes_test.go                   | 384
 internal/server/h_gacha.go                    | 910
 internal/zmf/review/review.go                 | 677
 internal/zmf/review/adapters.go               | 159
 internal/zmf/review/review_test.go            | 559
 internal/zmf/gene/spec_file.go                | 131
 internal/zmf/gene/spec_file_test.go           | 107
 internal/zmf/e2e/e2e_test.go                  | 911
 internal/zmf/e2e/stubs.go                     | 463
 internal/nightrun/scheduler_p7fix_test.go     | 798
 web/js/views/gacha-review.js                  | 188
 web/js/views/gacha-review.test.js             | 234
 报告：
 ZMF_GACHA_P7_VERIFY.md (807) / ZMF_GACHA_P7_VERIFY_R2.md (840)
```

`git diff --stat zmf-gacha-p6`（已跟踪文件）：`8 files changed, 172 insertions(+), 3 deletions(-)`。未跟踪新文件 14 个。

---

## 3. 本阶段专有内容

### 3.1 29 条路由表（`internal/zmf/routes_manifest.go`，注册唯一来源）

| # | 方法 | 路径 | 阶段 |
|---|---|---|---:|
| 1 | GET | `/api/zmf/nightrun/preflight` | P0 |
| 2 | POST | `/api/zmf/nightrun/manifest/accept` | P0 |
| 3 | GET | `/api/zmf/gene/cards` | P1 |
| 4 | GET | `/api/zmf/gene/cards/{id}` | P1 |
| 5 | POST | `/api/zmf/gene/candidate-cache/init` | P1 |
| 6 | GET | `/api/zmf/gene/candidate-cache` | P1 |
| 7 | POST | `/api/zmf/pool/like` | P2 |
| 8 | POST | `/api/zmf/pool/hide` | P2 |
| 9 | POST | `/api/zmf/pool/unhide` | P2 |
| 10 | POST | `/api/zmf/pool/pin` | P2 |
| 11 | GET | `/api/zmf/pool/cards` | P2 |
| 12 | POST | `/api/zmf/pool/recover` | P2 |
| 13 | POST | `/api/zmf/gacha/plan` | P3 |
| 14 | GET | `/api/zmf/gacha/plan/{plan_id}` | P3 |
| 15 | POST | `/api/zmf/gacha/approve` | P3 |
| 16 | POST | `/api/zmf/gacha/cancel-job` | P3 |
| 17 | POST | `/api/zmf/gene/extract` | P3.5 |
| 18 | POST | `/api/zmf/gene/extract/batch` | P3.5 |
| 19 | GET | `/api/zmf/gene/extract/queue` | P3.5 |
| 20 | POST | `/api/zmf/gene/extract/vision` | P3.5 |
| 21 | POST | `/api/zmf/gacha/run` | P5 |
| 22 | GET | `/api/zmf/gacha/run/{plan_id}/status` | P5 |
| 23 | POST | `/api/zmf/gacha/run/{plan_id}/stop` | P5 |
| 24 | GET | `/api/zmf/gacha/run/{plan_id}/reconcile` | P5 |
| 25 | POST | `/api/zmf/review/session/start` | P7-B |
| 26 | POST | `/api/zmf/review/judge` | P7-B |
| 27 | POST | `/api/zmf/review/undo` | P7-B |
| 28 | POST | `/api/zmf/review/session/end` | P7-B |
| 29 | GET | `/api/zmf/review/session/{id}/summary` | P7-B |

- 挂载点：`internal/server/v2_integration.go` 的 `registerV2(m)` → `internal/server/h_gacha.go` 的 `registerGacha(m)`，位置在 `if s.DB == nil { return }` 之内、夜跑初始化之前。
- 注册遍历 `ZMFRoutes`：对每条用 scratch mux 探测 handler pattern，取不到即 panic（漏挂是启动期错误，不是运行期 404）。
- 方法不匹配：**显式注册** 405。原因是 `routes.go` 末尾有 `m.HandleFunc("/", s.ui)` SPA 兜底，方法不符会落到首页 200，ServeMux 不会自动给 405。
- `approved_by='human'` 的唯一写入点是 `POST /api/zmf/gacha/approve` 的 handler（`director/freeze.go:51`，仅 `plan.go:882` 一处调用）。

### 3.2 viewed 口径（定死，`internal/zmf/review/review.go`）

| 统计量 | 定义 | 实现 |
|---|---|---|
| `liked` | 当前有效判定为喜欢的图片数 | 事件流折叠后计数 |
| `rejected` | 当前有效判定为不要的图片数 | 同上 |
| `skipped` | 当前有效判定为跳过的图片数 | 同上 |
| `viewed` | `liked + rejected + skipped` | 只显示未判定的不计入 |
| `like_rate` | `liked ÷ (liked + rejected)`，**分母为 0 返回 `null` 而不是 0** | JSON 序列化为 `null` |

- 事件表 `zmf_review_events` 只追加：撤回写 `verdict='undo'` 的补偿事件，`undoes_event_id` 指向被撤回事件，**全阶段无任何 `DELETE FROM zmf_review_events`**（`grep` 零匹配）。
- 撤回喜欢：卡未被复用且未提取基因卡 → 删卡池行 + 权重行 + 同名 sidecar；已复用或已提取 → `status=hidden` 保留三者。
- `reviewerType="human"` 只由 `/review/judge` 的 handler 写入。

### 3.3 桩端到端冒烟（`TestE2EStubClosedLoop`，13 步全过）

| 步 | 断言 | 结果 |
|---:|---|---|
| 1 | GET 预检 → `result=pass` | PASS |
| 2 | 开始会话 `source=history_406` → 返回 session_id | PASS |
| 3 | 喜欢 3 / 不要 1 / 跳过 1，每次 200 | PASS |
| 4 | 撤回不要的那张再判不要 → 事件表有 1 条 undo | PASS |
| 5 | 摘要 `viewed=5, liked=3, rejected=1, skipped=1, like_rate=0.75` | PASS |
| 6 | 结束会话 → 3 张基因卡全部通过 `Validate`，云端 `CallCount=0` | PASS |
| 7 | POST 规划 `count=20` → 云端 `CallCount=1`，来源都在卡池内 | PASS |
| 8 | 批准 → `approved_by=human`，`frozen_plan` 的 sha256 文件存在 | PASS |
| 9 | 轮询到结束 → 任务全 done；运行期间云端仍为 1；`/prompt` 次数 = 任务数 | PASS |
| 10 | 读 `frozen_plan.json` → sha256 与第 8 步一致 | PASS |
| 11 | GET 对账 → 缺失产物 0、孤儿产物 0 | PASS |
| 12 | 新会话 `source=batch` → 待审队列含本批全部产物 | PASS |
| 13 | GET 卡池 → 活跃卡恰好 3 张，各有 sidecar | PASS |

故障流程 `TestE2EUnknownThenResume`（4 步）：第 2 个任务拿到 prompt_id 后桩断连 → 关闭调度器、重载同一 SQLite → 该任务**未被再次 POST `/prompt`**，经 `/history` 接管为 done → 其余任务各只提交一次、`frozen_plan` 哈希不变。4 步全 PASS。

---

## 4. 测试结果

```
$ go vet ./...
exit 0，零输出

$ go test -count=1 ./...
ok  41 包 / 0 FAIL

$ go test -count=3 -run 'TestE2E' ./internal/zmf/e2e/
ok  internal/zmf/e2e  12.389s

$ node --test web/js/*.test.js web/js/views/*.test.js
# tests 173 / pass 173 / fail 0
```

| ID | 测试 | 结果 |
|---|---|---|
| T-P7-01 | `TestRoutesManifestHas29` | PASS |
| T-P7-02 | `TestAllManifestRoutesMounted` | PASS |
| T-P7-03 | `TestWrongMethodReturns405` | PASS |
| T-P7-04 | `TestFrontendPathsAllMounted` | PASS |
| T-P7-05 | `TestViewedCountsAllVerdicts` | PASS |
| T-P7-06 | `TestLikeRateExcludesSkip` | PASS |
| T-P7-07 | `TestLikeRateNullWhenNoDenominator` | PASS |
| T-P7-08 | `TestUndoAppendsNotDeletes` | PASS |
| T-P7-09 | `TestUndoLikeRemovesFreshCard` | PASS |
| T-P7-10 | `TestUndoLikeHidesReusedCard` | PASS |
| T-P7-11 | `TestReviewViewUsesJudgeNotPoolLike` | PASS |
| T-P7-12 | `TestE2EStubClosedLoop` | PASS |
| T-P7-13 | `TestE2EUnknownThenResume` | PASS |

规格 13 条全绿。另有超出规格的守卫测试：review 包 +4、gene 包 +4、zmf 包 +1、nightrun 包（`scheduler_p7fix_test.go`）多条、前端 +6（172 → 173 净增 1 条主测试，其余为既有测试的加强）。前端总数 **167 → 173**。

**修复轮记录**：第 1 轮 V 判 FAIL（survived 4 + 覆盖率 70.9%/71.4%），修复后第 2 轮 V 判 PASS（survived 0，覆盖率 91.9%/89.8%）。两轮报告均在仓库根。

---

## 5. 跨阶段复跑

| 复跑对象 | 命令 | 结果 |
|---|---|---|
| P0–P6 全部后端 | `go test -count=1 ./...` | 41 包 ok / 0 FAIL |
| P0–P6 全部前端 | `node --test ...` | 173 pass / 0 fail |
| P5 冒烟（新增） | `go test -count=3 -run TestE2E` | 3 次全过 |
| P0 预检七条 | 含于全量 | 全绿 |
| P5 十四条 | 含于全量 | 全绿（其中 `TestSchedulerSerialOnly` 已被修复轮加强） |

---

## 6. 红线机械核验

```
$ git diff zmf-gacha-p6 -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js
（0 字节）
$ git diff zmf-gacha-p6 -- internal/zmf/compile/
（0 字节）
$ git diff zmf-gacha-p6 -- go.mod go.sum
（0 字节）
$ git diff zmf-gacha-p6 -- LICENSE NOTICE.md
（0 字节）
$ grep -rn "DELETE FROM zmf_review_events" --include=*.go internal/
（无匹配）
$ grep -rn "t.Skip" internal/zmf/review internal/zmf/e2e internal/zmf/routes_test.go internal/nightrun/scheduler_p7fix_test.go
（无匹配）
```

- 未 push（`git status -sb` 显示 `ahead`，无上游推送动作）。
- 未占用 3415 端口；全部测试使用 httptest 桩，未连接 `127.0.0.1:8188`，未发起真实云端请求。
- 未读取真实 406 批 ledger、未触碰 `%APPDATA%\zmf-client`。

---

## 7. 偏差与未完成项

1. **规格假设的文件名与实际不符（已裁定）**：P7 文档要求「更新 `gacha-review.test.js`：T-P6-03、T-P6-04 改为基于新接口的断言」，但 P6 实际交付的是 `gacha.js` + `gacha.test.js`，没有 `gacha-review.*`。裁定为：新建 `gacha-review.js` 作为审图页；**T-P6-03/T-P6-04 原样保留**（它们只渲染不取数，与改接 `/review/judge` 无关）。V 两轮均核实 `gacha.test.js` 相对 `zmf-gacha-p6` 只有加强、没有放宽。
2. **`/pool/like` 缺省 `reviewer_type` 回落 `human`（已裁定为合规）**：`pool.go:784` 在请求体省略该字段时默认 `human`。严格字面看它是「handler 之外的第二条 human 写入路径」。裁定依据：写入发生在 `handleLike` handler 内，且 `/pool/like` 按 P7 文档是「保留给高级入口」的用户动作入口；真正的红线意图（禁止后台/AI 写 human）未被违反。收紧它会迫使修改 P2 的既有测试辅助函数 `likeViaAPI`（红线禁止改既有断言），因此保持原状并在此留痕，供人工复核。
3. **`internal/nightrun/scheduler.go` 在 P7-C 期间被改动 +35 行**：新增 `settleUnknown` 与 `Run` 中的接管循环，用于满足 T-P7-13 第 3 步（unknown 且有 prompt_id → 只查 `/history` 接管为 done）。属跨阶段改动，已列入高风险清单交 V 专项核查；V 两轮均确认该路径内无 `Submit`，且 `TestUnknownNeverResubmits`（提交 0、查询 0）仍绿。
4. **生产链路缺 `tasks.json` 写入方**：P5 从 `<dataDir>/plans/<plan_id>/tasks.json` 读冻结任务清单，但 `internal/zmf/compile` 只产出 workflow JSON，不产出 seed 级任务清单。冒烟测试按冻结题目自行生成夹具（已在测试内声明它不是结果，运行结果由 P5 调度器真实逐条提交给 ComfyUI 桩产生）。真实链路缺「compile → tasks.json」这一步，缺了会返回 422 `SNAPSHOT_UNAVAILABLE`。
5. **生产导演层仍为 503**：`settings` 里没有 `cloud.base_url` / `cloud.model` / `cloud.api_key`，`Cloud==nil` 时保持 `DIRECTOR_NOT_CONFIGURED`。P7 只补注入点，未内置默认地址或密钥。
6. **审图页未进导航**：`gacha-review.js` 已交付且被测试覆盖，但未加入 `GACHA_NAV`——因为 T-P6-01 锁死「导航恰好三个入口」，加第四项会打红它，而本阶段不许改既有断言。当前只能由模块入口 `renderReviewPage` 进入。是否新增第四入口属产品决定。
7. **第 12 步「待审队列」用 P1 的候选缓存实现**：29 条路由里没有专门的「待审队列」端点，冒烟以 `candidate-cache/init` + `candidate-cache` 列表代替。若方案本意是另一个端点，需补路由。
8. **新增 5 个规格表未覆盖的错误码**：`review_session_not_found`(404)、`review_session_ended`(409)、`review_nothing_to_undo`(422)、`review_invalid_verdict`(422)、`REVIEW_INTERNAL`(500)。最终方案第七节没有审图相关条目，不存在可复用的同义码。
9. **规格自身计数笔误**：第八节写「共 24 个接口，其中只读 10 个」，但表中 GET 只有 9 条。manifest 按表格逐条实现（9 个只读 + 15 个写），未按文字计数。
10. **`TestSchedulerSerialOnly` 的串行路径固定多花约 0.5s**（阻塞 gate 的观察窗口）。若将来单任务状态写入超过 500ms，窗口需调大。
11. **`internal/jobs` 既有抖动**：`TestDefaultWorkersIsFiveAndQueuesExcess` 在全仓并行负载下约半数概率超时，隔离 `-count=3` 1.0s 通过。三轮施工与两轮验收共撞到 5 次，均隔离确认后复跑，未修改该测试。

---

## 8. 下一阶段前置条件（真机首跑，不属于 P7）

1. 用户手动启动 ComfyUI，确认 `127.0.0.1:8188` 的 `object_info` 可读。
2. 配置 `cloud.base_url` / `cloud.model` / `cloud.api_key`，使导演层脱离 503。
3. 补齐「compile → `tasks.json`」这一环，否则 `POST /api/zmf/gacha/run` 返回 422。
4. 配置 `ComfyOutputDir`，否则调度器只记录目标路径、不复制产物，对账会把 done 任务报成缺失产物。
5. 运行 `GET /api/zmf/nightrun/preflight`，确认 `result=pass` 后再开始首跑。
6. 首周观察项沿用最终方案第六节「上线后两周观察项」。
