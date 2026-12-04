# ZMF 抽卡 P7 独立验收报告（角色 V）

- 仓库：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main`，分支 `client-v2.1-review`，HEAD = tag `zmf-gacha-p6`
- 工作树：P7 全部改动未提交（6 个已跟踪文件被修改 + 9 个未跟踪新文件），与验收命令描述一致
- 验收方式：整目录复制到仓库外临时副本 `…\Temp\zmf-p7-verify\zmf-copy`（删 `.git` 与 `dist`，`diff -r` 校验与工作树逐字节一致），所有变异只在副本内做，每次变异前备份、变异后还原并用 `cmp` 校验
- 对 `zmf-main` 全程只读：未修改、未新增、未删除任何文件，未执行 `git add` / `stash`
- 工具链：go1.26.5（绝对路径）、node v22.22.2
- 独立性：未参与 P5/P6/P7 施工，未读过施工者对话，仅依据本命令、最终方案与仓库现状

## 1. 基线

### 1.1 环境性失败与处置（先说明，避免误读）

第一次跑 `go test -count=1 ./...` 时 `internal/server` 失败：

```
--- FAIL: TestArticleObsidianAPIAndSecurity (0.23s)
panic: invalid NewRequest arguments; malformed HTTP version "Teng\\AppData\\Local\\Temp\\zmf-p7-verify\\TestArticleObsidianAPIAndSecurity118051531\\002\\art-vault HTTP/1.0" [recovered, repanicked]
...
	.../internal/server/server_test.go:136 +0x13d
```

原因是 `t.TempDir()` 落在含空格的用户目录（`C:\Users\hello Teng\…`），测试把路径拼进裸 HTTP 请求行导致 `httptest.NewRequest` panic。**这是环境路径问题，不是 P7 缺陷**：把 `TMPDIR/TEMP/TMP` 指到无空格目录 `C:\zmf-tmp` 后，该测试单独复跑通过，全量也全绿。此后所有测试都在该 TMPDIR 下运行。

```
$ go test -count=1 -run TestArticleObsidianAPIAndSecurity ./internal/server/
ok  	github.com/hbh27867/zmf-creation-center/client/internal/server	0.561s
```

### 1.2 go vet

```
$ go vet ./...
（零输出，exit 0）
```

### 1.3 go test -count=1 ./...（基线全绿）

```
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-ab-dryrun	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-catalog-import	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-catalog-transform	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/extensions	1.178s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/appdir	0.764s
...
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/review	3.029s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec	0.577s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow	1.328s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmfseries	1.298s
?   	github.com/hbh27867/zmf-creation-center/client/tools/signsums	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/web	[no test files]
```

统计：`ok` 41 个包、`no test files` 8 个、`FAIL` 0 个。与验收命令预期的「后端 41 包 ok」一致。

已知抖动 `internal/jobs` 的 `TestDefaultWorkersIsFiveAndQueuesExcess` 本次未触发（`ok internal/jobs 7.435s`），无需隔离复跑。

### 1.4 node --test（基线全绿）

```
$ node --test web/js/*.test.js web/js/views/*.test.js
# tests 172
# suites 0
# pass 172
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 805.4768
```

与预期「前端 172 pass」一致。

## 2. 必做变异清单（25 条）

约定：每条只做一处最小变异，只跑对应测试；`exit≠0` 且非编译错误记为 killed，测试仍通过记为 survived。

| # | 测试（实际名） | 变异 | 结果 | 备注 |
|---|---|---|---|---|
| 1 | `TestSchedulerSerialOnly` | 把单 goroutine 改为 2 个 worker | **SURVIVED** | **survived**：2 个 worker 下该测试 8/9 次仍通过（见 §2.2 复跑证据） |
| 2 | `TestIdempotentSkipsDone` | 删除 done 跳过判断（done 也进入执行队列） | **SURVIVED** | survived（等价变异：done→submitting 被状态机拒绝，process 首步即返回；强变异 M02b 被杀死） |
| 3 | `TestUnknownNeverResubmits` | unknown 分支改为进入执行队列（重新 /prompt） | **SURVIVED** | survived（等价变异：unknown→submitting 被状态机拒绝；强变异 M03b 被杀死） |
| 4 | `TestTimeoutAfterPromptIdQueries` | 拿到 prompt_id 后超时改为重新提交 | killed |  |
| 5 | `TestOOMNoParamDowngrade` | OOM 后把 steps 减半 | killed |  |
| 6 | `TestFailedTaskNotBlockBatch` | failed 后 return 退出 worker 循环 | killed |  |
| 7 | `TestFrozenPlanNotWritten` | 运行结束时向 frozen_plan.json 追加一个字段 | killed |  |
| 8 | `TestOutputNotOverwritten` | 去掉 _r2 后缀轮转逻辑，直接覆盖同名文件 | killed |  |
| 9 | `TestResumeFromCheckpoint` | 重启时把全部任务重置为 queued | killed |  |
| 10 | `TestHeartbeatWritten` | 注释掉心跳写入（beat 直接返回） | killed |  |
| 11 | `TestEtaUnknownWhenInsufficient` | 不足 10 个样本时返回 0（Known=true） | killed |  |
| 12 | `TestDiskLowPausesFill` | 磁盘阈值从 2GB 改为 0 | killed |  |
| 13 | `三页渲染结果都不出现技术编号` | 在抽卡页插入一句 CFG 文本 | **SURVIVED** | **survived**：只拦 6 个固定 token，CFG 文本未被该测试发现 |
| 14 | `抽卡页文案全中文，且每页只有一个主按钮` | 抽卡页多加一个 btn-primary | killed |  |
| 15 | `判定走 judge、退格把图放回队头、退出时结束会话` | undo 改为空操作（不发撤回、不回队头） | killed |  |
| 16 | `TestLikeRateExcludesSkip` | like_rate 分母加上 skipped | killed |  |
| 17 | `TestPoolUnhideRestores` | unhide 改为空操作 | killed |  |
| 18 | — | — | 未执行 | 见 §2.2 |
| 19 | `TestAllManifestRoutesMounted` | 从注册循环中跳过 1 条路由 | killed |  |
| 20 | `TestFrontendPathsAllMounted` | 从 ZMFRoutes 中删除前端用到的 1 条（/api/zmf/pool/cards） | killed |  |
| 21 | `TestUndoAppendsNotDeletes` | undo 改为 DELETE 原事件 | killed |  |
| 22 | `TestUndoLikeRemovesFreshCard` | 撤回喜欢时不删 sidecar | killed |  |
| 23 | `TestE2EStubClosedLoop` | 运行期间让调度器调用一次云端客户端（运行入口加一次 Plan） | killed |  |
| 24 | `TestE2EStubClosedLoop` | approve handler 不写 approved_by | killed |  |
| 25 | `TestE2EUnknownThenResume` | 重启时 unknown 改为 queued | killed |  |

| 25 | `TestE2EUnknownThenResume` | 重启时 unknown 改为 queued | killed | `/prompt` 次数 2，want 1 |

统计：**killed 21 条，survived 4 条（#1、#2、#3、#13），无法执行 1 条（#18）**。

### 2.1 清单名 → 实际测试名 映射

| 清单名 | 实际测试名 | 位置 |
|---|---|---|
| TestSchedulerSerialOnly … TestDiskLowPausesFill（12 条） | 同名 | `internal/nightrun/scheduler_gacha_test.go` |
| TestDrawPageNoTechTerms | `三页渲染结果都不出现技术编号` | `web/js/views/gacha.test.js:151` |
| TestDrawPageSinglePrimary | `抽卡页文案全中文，且每页只有一个主按钮` | `web/js/views/gacha.test.js:113` |
| TestReviewUndoRestores | `判定走 judge、退格把图放回队头、退出时结束会话` | `web/js/views/gacha-review.test.js:182` |
| TestReviewSkipNotCounted | `TestLikeRateExcludesSkip` | `internal/zmf/review/review_test.go:280` |
| TestPoolHiddenRecoverable | `TestPoolUnhideRestores` | `internal/zmf/pool/pool_test.go:281` |
| TestAllCopyFromDictionary | **未找到语义对应测试** | — |
| TestAllManifestRoutesMounted / TestFrontendPathsAllMounted | 同名 | `internal/zmf/routes_test.go:124 / :264` |
| TestUndoAppendsNotDeletes / TestUndoLikeRemovesFreshCard | 同名 | `internal/zmf/review/review_test.go:325 / :369` |
| TestE2EStubClosedLoop / TestE2EUnknownThenResume | 同名 | `internal/zmf/e2e/e2e_test.go:463 / :738` |

`TestAllCopyFromDictionary` 的判定依据：`grep -rn "AllCopy|CopyFrom|硬编码"` 在 `web/js`、`internal` 全无命中；全仓没有任何测试扫描页面源码里的中文字面量或校验「文案必须来自 `t()`」。最接近的是 `web/js/zmf-labels.test.js` 的「第四节词典逐条在册」，它只校验词典条目本身，不校验页面是否绕过词典。用替代变异 M18b 实测（§2.2），该测试对硬编码文案无感。

### 2.2 三条非 killed 的实测证据

**#1 TestSchedulerSerialOnly（survived，真实缺陷）**：把 `worker.Add(1)` + 单 goroutine 改成 2 个 worker 后，该测试**连续 6 次全部通过**；加上此前 3 次中的 1 次失败，合计 9 次里只有 1 次抓到。

```
六次结果: ['PASS', 'PASS', 'PASS', 'PASS', 'PASS', 'PASS'] → killed 0/6
（此前一轮：run1 PASS / run2 FAIL / run3 PASS）
```

根因已定位（同一变异下用独立客户端测量）：harness 的状态库是单连接 SQLite，每个任务写状态约 9ms，而 fake 的 `submitDelay` 只有 5ms，两个 worker 的提交窗口因此不重叠：

```
（2 worker + 自建 20ms 客户端）peak=2  submit1 654→675  submit2 663→684
（2 worker + 原 fake 5ms）      peak=1  ← 测试看到的就是 1
```

结论：这条测试在本机**几乎抓不到「并行化」回归**，它守住的只是「本机时序下看起来串行」。这属于测试夹具时序缺陷，不是等价变异。

**#2 TestIdempotentSkipsDone / #3 TestUnknownNeverResubmits（survived，等价变异）**：把 `if task.Status != TaskQueued { continue }` 放宽到「done 也入队」或「unknown 也入队」后，测试仍通过，原因是 `process` 第一步 `UpdateStatus(TaskSubmitting)` 被状态机拒绝（`state.go:57-66`：`TaskDone: {TaskSkipped}`、`TaskUnknown: {Accepted,Running,Done,Failed}` 都不含 `Submitting`），函数立即返回，可观测行为没变。补做更强的变异（重启时把 done/unknown 直接 SQL 重置为 queued，绕开状态机）后两条都被杀死：

```
M02b  done→queued   : scheduler_gacha_test.go:269: 提交次数 = 2, want 1（已 done 的必须跳过）
M03b  unknown→queued: scheduler_gacha_test.go:290: 提交次数 = 1, want 0（unknown 绝不重发）
```

判定：这两条属于 mutation testing 意义上的等价变异（等价于原实现），测试对**真实的重发行为**是有效的；但按验收文档「仍然通过即记 survived」的字面规则，仍如实记为 survived。

**#13 TestDrawPageNoTechTerms（survived，真实缺陷）**：在抽卡页插入 `el("p", { class: "gacha-cfg" }, "CFG 7.5 / steps 20")` 后，该测试仍通过——它只拦 `["catalog_mode","recipe_id","template_id","ZR2-","ST-SG-","legacy_recipe"]` 六个固定 token，任何其他技术文本都能穿过。同一次变异在**全量**前端测试里会被另一个测试 `抽卡页文案全中文` 拦住（`not ok 86`，`# pass 171 / # fail 1`），但那是靠「3 个以上英文字母」的规则，对中文技术词（如「采样步数 20」）无效。所以「页面不出现技术术语」这条语义，被点名的测试没有守住。

**#18 TestAllCopyFromDictionary（无法执行）**：无对应测试。替代验证 M18b（在抽卡页硬编码「这句中文是硬编码的，没有走词典」）后：

```
$ node --test web/js/*.test.js web/js/views/*.test.js   （M18b 生效时）
# pass 172
# fail 0
```

即：硬编码文案不会被任何前端测试发现，「文案一律走 t()」目前是无人守的约定。

## 3. 高风险文件附加检查

### 3.1 覆盖率（`go test -coverpkg=./internal/nightrun -coverprofile`）

为公平起见，把能触达 nightrun 的包全部计入（`internal/nightrun`、`internal/zmf/e2e`、`internal/zmf`、`internal/zmf/review`、`internal/zmf/pool`、`internal/zmf/gene`、`internal/server`），合并 profile 后按文件去重统计：

| 文件 | 语句覆盖率 | 要求 | 判定 |
|---|---:|---:|---|
| `internal/nightrun/scheduler.go` | **263/371 = 70.9%** | ≥80% | **不达标** |
| `internal/nightrun/reconcile.go` | **35/49 = 71.4%** | ≥80% | **不达标** |
| `internal/nightrun/scheduler_gacha_test.go` | 不可测量 | ≥80% | 见 §3.2 |

只跑 `./internal/nightrun` 单包时更低：scheduler.go 54.7%、reconcile.go 67.3%（`settleUnknown` 单包 0%，只有 e2e 才覆盖到）。

函数级明细（合并 profile）：

```
scheduler.go  Run 85.7%  summary 91.7%  process 69.2%  settleUnknown 66.7%
              submitWithRetry 70.0%  beat 62.1%  adopt 72.7%  copyFile 58.3%
              safeJoin 70.0%  checkFrozen 72.7%  ETA 83.3%  formatETA 40.0%
              joinMessages 0.0%  isTimeout 0.0%
reconcile.go  Reconcile 71.7%  isImageFile 66.7%
```

未覆盖的关键分支：`settleUnknown` 的四个提前返回、`isTimeout`（提交超时重试判据）、`joinMessages`、`process` 里 `len(history.Images)==0`、`Sleep` 中断、`safeJoin` 越界、`copyFile` 错误路径、`beat` 的节流分支。

### 3.2 `scheduler_gacha_test.go` 的覆盖率不可测（说明，不是缺陷）

Go 不会对 `_test.go` 插桩：合并 profile 中该文件的 block 数为 **0**（`grep -c scheduler_gacha_test.go cover_nr_more.out` → 0）。因此「该文件语句覆盖率 ≥80%」在工具层面无法度量，也不能用「0%」判它不合格。替代证据是**逐测试的变异击杀矩阵**：该文件 14 条测试中 13 条有击杀证据（11 条由清单变异直接 killed；`TestIdempotentSkipsDone` / `TestUnknownNeverResubmits` 由强变异 M02b/M03b killed），`TestSchedulerSerialOnly` 仅 1/9 次被杀死（§2.2 #1）。同理，该文件内的「分支」都是测试桩分支（`fakeComfy.Submit/History`、`stepClock`、`harness`），对它们做变异只能检验桩自身，不构成对生产代码的守护证据，故按上述矩阵替代。

### 3.3 分支变异（每文件 ≥3 个）

| 文件 | 编号 | 分支 | 变异 | 结果 |
|---|---|---|---|---|
| reconcile.go | B01 | done 且无产物才记缺失 → 改为所有无产物任务都记缺失 | if task.Status != TaskDone { report.MissingArtifacts = … | killed |
| reconcile.go | B02 | 未被认领的图片记为孤儿 → 判定取反（认领过的才算孤儿） | if _, ok := claimed[absolute]; ok { report.OrphanArtifa… | killed |
| reconcile.go | B03 | queued 计数 → 删除该 case | （删除该 case） | killed |
| scheduler.go | SB1 | 接管循环要求 prompt_id 非空 → 去掉该条件（无 prompt_id 也去查询/接管） | if task.Status == TaskUnknown { | killed |
| scheduler.go | SB2 | summary 的 failed 计数 → 删除该 case | （删除该 case） | killed |
| scheduler.go | SB3 | isComfyOOM 判定 → 恒为 false（OOM 不再单独归类） | if isComfyOOM(err) && false { | killed |

补充：`scheduler.go` 的 12 条清单变异本身也全是分支级变异（deadline 判定、OOM 判定、done/unknown 过滤、磁盘阈值、ETA 样本阈值、心跳写入、`_r2` 轮转、冻结快照写入），其中 9 条 killed（M04–M12），3 条 survived（M01–M03，见 §2.2）。

### 3.4 「状态不明只查询、绝不重发」逐条核查

| 位置 | 逻辑 | 是否违反 |
|---|---|---|
| `scheduler.go:364-372`（P7-C 新增） | 重启接管循环：仅当 `Status==unknown && PromptID!=""` 时调 `settleUnknown` | 不违反 |
| `scheduler.go:528-545`（P7-C 新增 `settleUnknown`） | 只调 `History`，从不调 `Submit`；`err/!Found/!Done/Error/无产物/adopt 失败` 一律保持 unknown | 不违反（M25、SB1 两条变异均被 e2e 杀死，证明该路径确实只读） |
| `scheduler.go:483-486` | 拿到 prompt_id 后超时 → `fail(TaskUnknown, "…只查询不重发")` | 不违反 |
| `scheduler.go:510-513` | 轮询被中断 → `fail(TaskUnknown, …)` | 不违反 |
| `scheduler.go:573` | 提交结果不明 → `TaskUnknown`，事件文案「只对账不重发」 | 不违反 |
| **`scheduler.go:547-574` `submitWithRetry`** | **提交超时（`isTimeout`）且 `attempt < MaxSubmitAttempts(=2)` 时 `continue` 重发，并写 `submit_retry` 事件** | **存在冲突，见下** |
| `reconcile.go` 全文 | 纯读：只 `os.Stat` / `os.ReadDir`，注释明确「decision to retry belongs to a human」，无 retry/resubmit 字样 | 不违反 |

关于 `submitWithRetry`：`POST /prompt` 超时属于「提交结果不明」——远端可能已经接单。此时再发一次 `/prompt` 就是重发，且没有 prompt_id 可供查询。代码把它限制在 2 次尝试、并在最终失败时落 `unknown`，但这仍是一条真实的「不明即重发」路径，与红线字面冲突。它属于 P5 既有逻辑（不是 P7-C 新增），P7 既未引入也未修复；`isTimeout` 覆盖率 0.0%，全仓没有任何测试引用 `submit_retry` / `isTimeout` / `MaxSubmitAttempts`，也就是说这条路径**没有任何测试守住**。

结论：P7-C 新增的接管逻辑本身严格「只查询、不重发」（这一点有 e2e 的 M25/SB1 变异证据）；但同文件内 P5 的提交超时重试路径与红线冲突且无测试覆盖，需要在闭环判定前裁决（要么改实现，要么在闭环文件里明确写入「已知偏差」）。

## 4. 额外抽查（清单之外 3+1 条）

| 编号 | 测试 | 变异 | 结果 | 输出摘要 |
|---|---|---|---|---|
| X01 | `TestTransitionRejectsIllegal` | 状态表允许 done → running | killed | scheduler_gacha_test.go:593: done → running 应被拒绝 |
| X02 | `TestLikeRateNullWhenNoDenominator` | 分母判定从 > 0 改为 >= 0（0 分母返回 0 而非 null） | killed | review_test.go:311: 分母为 0 时 like_rate 必须是 null，实际 NaN |
| X03 | `TestEndSessionEnqueuesLikesAndExtracts` | 结束会话把 reject 也入队提取 | killed | review_test.go:465: 结束会话失败: gene: 这张图还没有被喜欢，不能提取基因卡: img-d |
| X04 | `TestRoutesManifestHas29` | 路由表加一条重复项 | killed | routes_test.go:105: 路由表应恰好 29 条，实际 30 条 |

4 条全部 killed，说明状态转换表、null 语义、会话结束入队集合、路由表唯一性都有测试守住。

## 5. T-P6-03 / T-P6-04 断言对比

### 5.1 「一行未动」核实

```
$ git status --porcelain -- web/js/views/gacha.test.js
（空）
$ git diff HEAD --stat -- web/js/views/gacha.test.js
（空）
$ git diff --quiet zmf-gacha-p6 -- web/js/views/gacha.test.js ; echo $?
0
$ git log --oneline -- web/js/views/gacha.test.js
c564941 zmf: gacha P6 three gacha pages and nav
```

结论：**属实**。`gacha.test.js` 与 tag `zmf-gacha-p6` 逐字节一致，P7 阶段一行未改；`gacha.js`（被这两个测试渲染的三页）同样未被 P7 修改（不在 `git status` 的 6 个已修改文件中）。

### 5.2 断言原文（P6 tag 与工作树相同）

T-P6-03（`空卡池给出空状态提示，不渲染卡片`，gacha.test.js:123）：

```js
const page = renderGacha({ cards: [] });
const text = textOf(page);
assert.match(text, /先抽一批，看看有没有喜欢的/);
assert.equal(page.querySelectorAll(".gacha-card").length, 0);
assert.equal(primaries(page).length, 1);
```

T-P6-04（`看图页显示这张的来源行，并标明只读`，gacha.test.js:131）：

```js
const page = renderLook({ card: FIXTURE[0] });
const text = textOf(page);
assert.match(text, /这张的来源/);
assert.ok(text.includes(sourceLine(FIXTURE[0])), "必须原样显示来源渲染行");
assert.match(text, /只读，不能改/);
assert.equal(primaries(page).length, 1);
```

### 5.3 结论

**断言没有放宽**——不是「放宽」，而是「完全没有改动」。两条断言仍是 P6 原文，语义（空状态文案 + 卡片数为 0；来源行原样出现 + 只读标识）与 P6 完全一致。

需要如实记录一处**与施工命令的偏差**：P7-B 施工命令第 10 条要求「更新 gacha-review.test.js：T-P6-03、T-P6-04 改为基于新接口的断言，并在交接摘要中逐条说明修改前后的断言原文」。实际做法是新建 `gacha-review.test.js`（未跟踪新文件），两条 P6 断言原样保留，没有「改为基于新接口」。由于 P7 没有改动 `gacha.js`，保留原文在语义上是正确的（新审图页的等价语义由 `gacha-review.test.js` 自己的 5 条测试覆盖），但「改前/改后断言原文对照」这项交付物缺失。此项**不构成语义放宽**，仅记录为流程偏差。

## 6. 结论

**FAIL。**

判定依据（按验收文档的三条 PASS 条件逐条对照）：

| 条件 | 实际 | 判定 |
|---|---|---|
| survived 为 0 | survived 4 条（#1、#2、#3、#13）+ 无法执行 1 条（#18） | 不满足 |
| 高风险文件覆盖率均 ≥80% | scheduler.go 70.9%、reconcile.go 71.4% | 不满足 |
| 断言没有放宽 | T-P6-03/04 与 tag 完全一致 | 满足 |

### 问题清单（按严重度）

1. **#1 TestSchedulerSerialOnly 抓不到并行化回归（真实缺陷）**。变异「单 goroutine → 2 worker」下 9 次运行只有 1 次失败。根因：`newHarness` 的 `submitDelay = 5ms` 小于单连接 SQLite 每任务约 9ms 的状态写入耗时，两个 worker 的提交窗口不重叠。后果：夜跑「必须串行」这条红线实际上没有被机器守住。修法方向是让夹具的提交延迟显著大于状态写入耗时（或直接在 fake 里断言并发峰值而不是靠时序），不应改生产代码。
2. **#13 「三页不出现技术编号」只拦 6 个固定 token（真实缺陷）**。插入 `CFG 7.5 / steps 20` 后测试仍通过；换成中文技术词（如「采样步数 20」）时全仓无测试可拦。该测试名承诺的「技术术语不进界面」没有兑现。
3. **#18 「文案必须走词典」无任何测试（缺口）**。`TestAllCopyFromDictionary` 无对应测试；替代变异 M18b 证明页面硬编码中文后全量前端测试 172 条全绿。施工方案「文案一律走 t()」目前是无人守的约定。
4. **两个高风险文件覆盖率低于 80%**。scheduler.go 70.9%、reconcile.go 71.4%（已把 e2e/server 等能触达的包全部计入）。未覆盖分支集中在 `settleUnknown` 的四个提前返回、`isTimeout`、`process` 的「完成但无产物」、`beat` 节流、`safeJoin` 越界、`copyFile` 错误路径。
5. **`submitWithRetry` 的提交超时重试与「状态不明只查询、绝不重发」冲突，且零测试覆盖**。`isTimeout` 覆盖率 0.0%，全仓无 `submit_retry` 相关断言。这是 P5 既有逻辑，P7-C 未引入也未修复；但它在高风险文件清单里，必须裁决：改实现，或在闭环文件中把它写成「已知偏差」。
6. **#2 / #3 记为 survived，但属等价变异（说明，非缺陷）**。放宽 `done` / `unknown` 过滤后行为不变，因为 `process` 首步的状态转换被状态机拒绝；强变异 M02b/M03b 都被杀死。按文档字面规则计入 survived，但测试对真实重发行为是有效的。
7. **流程偏差（非语义问题）**：P7-B 要求把 T-P6-03/04 改为基于新接口的断言并给出改前/改后原文对照，实际未改（文件与 tag 一致），交付物缺失。
8. **环境说明**：`TestArticleObsidianAPIAndSecurity` 在含空格的临时目录下会 panic（`malformed HTTP version`），与本阶段代码无关；`TMPDIR=C:\zmf-tmp` 后全绿。建议把这条写进施工命令的前置说明，避免下一个 V 误判基线。

### 未发现问题的部分（供参考，不改变 FAIL 结论）

- 路由挂载：`TestAllManifestRoutesMounted` / `TestFrontendPathsAllMounted` / `TestRoutesManifestHas29` 三条变异全部 killed，29 条路由的挂载与前端字面量比对是真实有效的。
- 审图口径：viewed / like_rate / null / undo 追加不删除 / 撤回喜欢删卡与删 sidecar，全部 killed。
- 端到端：夜跑零云端调用、`approved_by=human`、重启后 unknown 只查询不重发，三条变异全部 killed（M23/M24/M25），桩闭环的机器证据成立。
- 冻结快照不被回写、产物不覆盖、心跳、ETA、磁盘阈值：全部 killed。

## 附录 A：25 条变异 diff 原文

每条为「副本内所做的唯一一处改动」，`-` 为原文、`+` 为变异后。

### M01（#1）TestSchedulerSerialOnly —— 把单 goroutine 改为 2 个 worker

文件：`internal/nightrun/scheduler.go`

```diff
-	worker.Add(1)
-	go func() {
-		defer worker.Done()
-		for task := range jobs {
-			s.process(ctx, task)
-		}
-	}()
+	worker.Add(2)
+	for w := 0; w < 2; w++ {
+		go func() {
+			defer worker.Done()
+			for task := range jobs {
+				s.process(ctx, task)
+			}
+		}()
+	}
```

### M02（#2）TestIdempotentSkipsDone —— 删除 done 跳过判断（done 也进入执行队列）

文件：`internal/nightrun/scheduler.go`

```diff
-		if task.Status != TaskQueued {
-			continue
-		}
+		if task.Status != TaskQueued && task.Status != TaskDone {
+			continue
+		}
```

### M03（#3）TestUnknownNeverResubmits —— unknown 分支改为进入执行队列（重新 /prompt）

文件：`internal/nightrun/scheduler.go`

```diff
-		if task.Status != TaskQueued {
-			continue
-		}
+		if task.Status == TaskDone || task.Status == TaskSkipped {
+			continue
+		}
```

### M04（#4）TestTimeoutAfterPromptIdQueries —— 拿到 prompt_id 后超时改为重新提交

文件：`internal/nightrun/scheduler.go`

```diff
-		if !s.cfg.Now().Before(deadline) {
-			s.fail(ctx, task, TaskUnknown, "已获得 prompt_id 后等待超时，状态不明，只查询不重发")
-			return
-		}
+		if !s.cfg.Now().Before(deadline) {
+			if again, failure := s.submitWithRetry(ctx, task); failure == nil {
+				promptID = again
+				deadline = s.cfg.Now().Add(s.cfg.TaskTimeout)
+				continue
+			}
+			s.fail(ctx, task, TaskUnknown, "已获得 prompt_id 后等待超时，状态不明，只查询不重发")
+			return
+		}
```

### M05（#5）TestOOMNoParamDowngrade —— OOM 后把 steps 减半

文件：`internal/nightrun/scheduler.go`

```diff
-		if isComfyOOM(err) {
-			return "", &taskFailure{status: TaskFailed, reason: "OOM: 显存不足"}
-		}
+		if isComfyOOM(err) {
+			s.cfg.Params.Steps = s.cfg.Params.Steps / 2
+			return "", &taskFailure{status: TaskFailed, reason: "OOM: 显存不足"}
+		}
```

### M06（#6）TestFailedTaskNotBlockBatch —— failed 后 return 退出 worker 循环

文件：`internal/nightrun/scheduler.go`

```diff
-		for task := range jobs {
-			s.process(ctx, task)
-		}
+		for task := range jobs {
+			s.process(ctx, task)
+			if stored, ok, gerr := s.cfg.Store.GetTask(ctx, task.IdemKey); gerr == nil && ok && stored.Status == TaskFailed {
+				return
+			}
+		}
```

### M07（#7）TestFrozenPlanNotWritten —— 运行结束时向 frozen_plan.json 追加一个字段

文件：`internal/nightrun/scheduler.go`

```diff
-	summary.Paused = paused
-	return summary, nil
-}
+	summary.Paused = paused
+	if path := strings.TrimSpace(s.cfg.FrozenPath); path != "" {
+		if raw, rerr := os.ReadFile(path); rerr == nil {
+			var doc map[string]any
+			if json.Unmarshal(raw, &doc) == nil {
+				doc["finished_at"] = s.cfg.Now().UTC().Format(time.RFC3339Nano)
+				if out, merr := json.Marshal(doc); merr == nil {
+					_ = os.WriteFile(path, out, 0o644)
+				}
+			}
+		}
+	}
+	return summary, nil
+}
```

### M08（#8）TestOutputNotOverwritten —— 去掉 _r2 后缀轮转逻辑，直接覆盖同名文件

文件：`internal/nightrun/scheduler.go`

```diff
-		name := base + ".png"
-		if round > 1 {
-			name = fmt.Sprintf("%s_r%d.png", base, round)
-		}
+		name := base + ".png"
```

### M09（#9）TestResumeFromCheckpoint —— 重启时把全部任务重置为 queued

文件：`internal/nightrun/scheduler.go`

```diff
-	tasks, err := s.cfg.Store.Tasks(ctx, planID)
-	if err != nil {
-		return RunSummary{}, err
-	}
-
-	// A resumed plan may still hold tasks
+	tasks, err := s.cfg.Store.Tasks(ctx, planID)
+	if err != nil {
+		return RunSummary{}, err
+	}
+	for _, task := range tasks {
+		if task.Status != TaskQueued {
+			_, _ = s.cfg.Store.db.ExecContext(ctx, `UPDATE zmf_run_tasks SET status = 'queued' WHERE idem_key = ?`, task.IdemKey)
+		}
+	}
+	tasks, _ = s.cfg.Store.Tasks(ctx, planID)
+
+	// A resumed plan may still hold tasks
```

### M10（#10）TestHeartbeatWritten —— 注释掉心跳写入（beat 直接返回）

文件：`internal/nightrun/scheduler.go`

```diff
-func (s *Scheduler) beat(task RunTask, status TaskStatus, force bool) {
-	if strings.TrimSpace(s.cfg.HeartbeatPath) == "" {
-		return
-	}
+func (s *Scheduler) beat(task RunTask, status TaskStatus, force bool) {
+	if true {
+		return
+	}
+	if strings.TrimSpace(s.cfg.HeartbeatPath) == "" {
+		return
+	}
```

### M11（#11）TestEtaUnknownWhenInsufficient —— 不足 10 个样本时返回 0（Known=true）

文件：`internal/nightrun/scheduler.go`

```diff
-	if count < 10 {
-		return ETA{Known: false, Text: "未知", Samples: count}, nil
-	}
+	if count < 10 {
+		return ETA{Known: true, Seconds: 0, Text: "0 秒", Samples: count}, nil
+	}
```

### M12（#12）TestDiskLowPausesFill —— 磁盘阈值从 2GB 改为 0

文件：`internal/nightrun/scheduler.go`

```diff
-	DefaultMinDiskFreeBytes int64 = 2 << 30
+	DefaultMinDiskFreeBytes int64 = 0
```

### M13（#13）三页渲染结果都不出现技术编号（清单名 TestDrawPageNoTechTerms） —— 在抽卡页插入一句 CFG 文本

文件：`web/js/views/gacha.js`

```diff
-  return el("section", { class: "v2-page gacha-page" },
-    pageHead(t("抽卡"), t("一次抽一批，喜欢就留下")),
-    body,
+  return el("section", { class: "v2-page gacha-page" },
+    pageHead(t("抽卡"), t("一次抽一批，喜欢就留下")),
+    el("p", { class: "gacha-cfg" }, "CFG 7.5 / steps 20"),
+    body,
```

### M14（#14）抽卡页文案全中文，且每页只有一个主按钮（清单名 TestDrawPageSinglePrimary） —— 抽卡页多加一个 btn-primary

文件：`web/js/views/gacha.js`

```diff
-      el("button", { class: "btn-primary", type: "button" }, t("抽一批"))),
-  );
-}
-
-// 看图页：大图 + 来源行（只读）+ 一个主按钮。
+      el("button", { class: "btn-primary", type: "button" }, t("抽一批")),
+      el("button", { class: "btn-primary", type: "button" }, t("再抽一批"))),
+  );
+}
+
+// 看图页：大图 + 来源行（只读）+ 一个主按钮。
```

### M15（#15）判定走 judge、退格把图放回队头、退出时结束会话（清单名 TestReviewUndoRestores） —— undo 改为空操作（不发撤回、不回队头）

文件：`web/js/views/gacha-review.js`

```diff
-    async undo() {
-      const payload = await call("POST", "/api/zmf/review/undo", { session_id: sessionId });
-      const item = history.pop();
-      if (item) queue.unshift(item);
-      if (payload?.summary) summary = payload.summary;
-      return item || null;
-    },
+    async undo() {
+      const payload = await call("POST", "/api/zmf/review/undo", { session_id: sessionId });
+      if (payload?.summary) summary = payload.summary;
+      return null;
+    },
```

### M16（#16）TestLikeRateExcludesSkip（清单名 TestReviewSkipNotCounted） —— like_rate 分母加上 skipped

文件：`internal/zmf/review/review.go`

```diff
-	if denominator := out.Liked + out.Rejected; denominator > 0 {
+	if denominator := out.Liked + out.Rejected + out.Skipped; denominator > 0 {
```

### M17（#17）TestPoolUnhideRestores（清单名 TestPoolHiddenRecoverable） —— unhide 改为空操作

文件：`internal/zmf/pool/pool.go`

```diff
-func (p *Pool) Unhide(cardID string) error { return p.setStatus(cardID, StatusActive) }
+func (p *Pool) Unhide(cardID string) error { _ = cardID; return nil }
```

### M19（#19）TestAllManifestRoutesMounted —— 从注册循环中跳过 1 条路由

文件：`internal/server/h_gacha.go`

```diff
-	for _, route := range zmf.ZMFRoutes {
-		pattern := route.Method + " " + route.Path
+	for _, route := range zmf.ZMFRoutes {
+		if route.Path == "/api/zmf/gene/cards" {
+			continue
+		}
+		pattern := route.Method + " " + route.Path
```

### M20（#20）TestFrontendPathsAllMounted —— 从 ZMFRoutes 中删除前端用到的 1 条（/api/zmf/pool/cards）

文件：`internal/zmf/routes_manifest.go`

```diff
-	{MethodGet, "/api/zmf/pool/cards"},
-
+
```

### M21（#21）TestUndoAppendsNotDeletes —— undo 改为 DELETE 原事件

文件：`internal/zmf/review/review.go`

```diff
-	r.mu.Lock()
-	result, err := r.sql.Exec(
-		`INSERT INTO zmf_review_events (session_id, image_id, task_id, verdict, undoes_event_id, created_at)
-		 VALUES (?, ?, ?, 'undo', ?, ?)`,
-		sessionID, target.ImageID, nullableText(target.TaskID), target.EventID, r.stamp(),
-	)
-	r.mu.Unlock()
+	r.mu.Lock()
+	result, err := r.sql.Exec(
+		`DELETE FROM zmf_review_events WHERE event_id = ?`, target.EventID,
+	)
+	r.mu.Unlock()
```

### M22（#22）TestUndoLikeRemovesFreshCard —— 撤回喜欢时不删 sidecar

文件：`internal/zmf/review/adapters.go`

```diff
-	if err := os.Remove(pool.SidecarPath(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
-		return fmt.Errorf("删除 sidecar: %w", err)
-	}
-	return nil
+	if _, statErr := os.Stat(pool.SidecarPath(path)); statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
+		return fmt.Errorf("检查 sidecar: %w", statErr)
+	}
+	return nil
```

### M23（#23）TestE2EStubClosedLoop —— 运行期间让调度器调用一次云端客户端（运行入口加一次 Plan）

文件：`internal/server/h_gacha.go`

```diff
-	summary, err := d.run.start(r.Context(), strings.TrimSpace(body.PlanID))
+	if d.directorSvc != nil {
+		_, _ = d.directorSvc.Plan(r.Context(), "w-rain", 1)
+	}
+	summary, err := d.run.start(r.Context(), strings.TrimSpace(body.PlanID))
```

### M24（#24）TestE2EStubClosedLoop —— approve handler 不写 approved_by

文件：`internal/zmf/director/freeze.go`

```diff
-	res, err := s.db.Exec(`UPDATE zmf_director_plans
-		SET approved_at = ?, approved_by = 'human' WHERE plan_id = ?`, now, plan.PlanID)
+	res, err := s.db.Exec(`UPDATE zmf_director_plans
+		SET approved_at = ? WHERE plan_id = ?`, now, plan.PlanID)
```

### M25（#25）TestE2EUnknownThenResume —— 重启时 unknown 改为 queued

文件：`internal/nightrun/scheduler.go`

```diff
-	for _, task := range tasks {
-		if task.Status == TaskUnknown && strings.TrimSpace(task.PromptID) != "" {
-			s.settleUnknown(ctx, task)
-		}
-	}
+	for _, task := range tasks {
+		if task.Status == TaskUnknown {
+			_, _ = s.cfg.Store.db.ExecContext(ctx, `UPDATE zmf_run_tasks SET status = 'queued' WHERE idem_key = ?`, task.IdemKey)
+		}
+	}
+	tasks, _ = s.cfg.Store.Tasks(ctx, planID)
```

## 附录 B：清单外变异 diff 原文

### B01 —— TestReconcileReportsMissingAndOrphan

文件：`internal/nightrun/reconcile.go`

```diff
-			if task.Status == TaskDone {
-				report.MissingArtifacts = append(report.MissingArtifacts, task.IdemKey)
-			}
+			if task.Status != TaskDone {
+				report.MissingArtifacts = append(report.MissingArtifacts, task.IdemKey)
+			}
```

### B02 —— TestReconcileReportsMissingAndOrphan

文件：`internal/nightrun/reconcile.go`

```diff
-		if _, ok := claimed[absolute]; !ok {
-			report.OrphanArtifacts = append(report.OrphanArtifacts, entry.Name())
-		}
+		if _, ok := claimed[absolute]; ok {
+			report.OrphanArtifacts = append(report.OrphanArtifacts, entry.Name())
+		}
```

### B03 —— TestReconcileReportsMissingAndOrphan

文件：`internal/nightrun/reconcile.go`

```diff
-		case TaskQueued:
-			report.Queued++
-
+
```

### SB1 —— TestUnknownNeverResubmits

文件：`internal/nightrun/scheduler.go`

```diff
-		if task.Status == TaskUnknown && strings.TrimSpace(task.PromptID) != "" {
+		if task.Status == TaskUnknown {
```

### SB2 —— TestFailedTaskNotBlockBatch

文件：`internal/nightrun/scheduler.go`

```diff
-		case TaskFailed:
-			summary.Failed++
-
+
```

### SB3 —— TestOOMNoParamDowngrade

文件：`internal/nightrun/scheduler.go`

```diff
-		if isComfyOOM(err) {
+		if isComfyOOM(err) && false {
```

### X01 —— TestTransitionRejectsIllegal

文件：`internal/nightrun/state.go`

```diff
-	TaskDone:       {TaskSkipped},
+	TaskDone:       {TaskSkipped, TaskRunning},
```

### X02 —— TestLikeRateNullWhenNoDenominator

文件：`internal/zmf/review/review.go`

```diff
-	if denominator := out.Liked + out.Rejected; denominator > 0 {
+	if denominator := out.Liked + out.Rejected; denominator >= 0 {
```

### X03 —— TestEndSessionEnqueuesLikesAndExtracts

文件：`internal/zmf/review/review.go`

```diff
-	liked := likedImages(effective(events))
+	liked := likedImages(effective(events))
+	for imageID, row := range effective(events) {
+		if row.Verdict == VerdictReject {
+			liked = append(liked, imageID)
+		}
+	}
```

### X04 —— TestRoutesManifestHas29

文件：`internal/zmf/routes_manifest.go`

```diff
-	{MethodGet, "/api/zmf/pool/cards"},
+	{MethodGet, "/api/zmf/pool/cards"},
+	{MethodGet, "/api/zmf/pool/cards"},
```

### M02b / M03b（强变异，补充证据）

```
文件：internal/nightrun/scheduler.go（在 Run 读任务后插入）
+ for _, task := range tasks {
+     if task.Status == TaskDone {   // M02b；M03b 为 TaskUnknown
+         _, _ = s.cfg.Store.db.ExecContext(ctx, `UPDATE zmf_run_tasks SET status = 'queued' WHERE idem_key = ?`, task.IdemKey)
+     }
+ }
+ tasks, _ = s.cfg.Store.Tasks(ctx, planID)
```

结果：M02b `提交次数 = 2, want 1`（killed）；M03b `提交次数 = 1, want 0`（killed）。
