# ZMF 抽卡 P7-D 独立验收报告（第 2 轮 · 角色 V）

- 仓库：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main`
- 分支：`client-v2.1-review`；HEAD `c56494197ca1192e0e56f30f9f5a35eb378acabe`；tag `zmf-gacha-p6`
- 变异副本：`C:\zmf-verify\zmf-copy`（整目录复制，已删 `.git`、`dist`，位于仓库之外，路径无空格）
- Go：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe`（go1.26.5）
- 温度：`TMPDIR/TEMP/TMP=C:\zmf-verify\tmp`（规避含空格临时目录导致 `TestArticleObsidianAPIAndSecurity` panic 的既有环境问题）
- 工作树只读：全程未对 `zmf-main` 做任何写操作。验收结束时 `git status --short` 与开始时逐行一致，HEAD/tag 未变。

## 0. 结论

**PASS。**

- 必做变异 25 条：**killed 25 / survived 0**
- 清单外额外抽查 3 条：killed 3 / survived 0
- 高风险文件附加分支变异 10 条：killed 10 / survived 0
- 计入判定的变异合计 **38 条，全部 killed**
- 高风险文件语句覆盖率：`scheduler.go` **91.9%**、`reconcile.go` **89.8%**（均 ≥80%）；`scheduler_gacha_test.go` 为 `_test.go`，Go 不插桩，见 §6.2 的替代证据
- 既有断言：只增不减，**没有放宽**（§7）

另有 2 条我自设的探索性变异未计入判定（1 条等价变异、1 条弱变体），逐条说明见 §8，均不构成缺陷。

---

## 1. 基线与原文

### 1.1 副本完整性

```
$ diff -r --exclude=.git --exclude=dist <zmf-main> /c/zmf-verify/zmf-copy
（唯一差异）go.mod: golang.org/x/text 由 indirect 变为直接依赖
```

该差异由副本内 `go test -mod=mod` 自动整理产生，只发生在副本；仓库 `go.mod` 未被改动。

### 1.2 `go vet ./...`

```
$ go vet ./...
（无输出）
vet_exit=0
```

### 1.3 `go test -count=1 ./...`（后端基线原文节选）

```
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/internal/jobs	9.500s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/nightrun	16.344s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/server	55.131s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf	2.365s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/e2e	5.984s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool	2.709s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/review	2.626s
...
```

统计：`ok` **41** 个包、`no test files` 8 个、`FAIL` **0** 个。

`internal/jobs` 的 `TestDefaultWorkersIsFiveAndQueuesExcess` 本次未撞到抖动（整包 9.5s 通过），无需隔离复跑。

### 1.4 前端基线原文（尾部）

```
ok 172 - info() 产出 ⓘ 且 title 带悬停说明
ok 173 - statusLabel 经词典输出纯中文，与 t() 一致
1..173
# tests 173
# pass 173
# fail 0
# skipped 0
```

基线全绿，未触发「基线不绿立即停止」条款。

---

## 2. 清单名 → 实际测试名映射

| 清单名 | 实际测试名 | 位置 |
|---|---|---|
| TestDrawPageNoTechTerms | 「三页渲染结果都不出现技术编号」 | `web/js/views/gacha.test.js` |
| TestDrawPageSinglePrimary | 「抽卡页文案全中文，且每页只有一个主按钮」 | `web/js/views/gacha.test.js` |
| TestReviewUndoRestores | 「判定走 judge、退格把图放回队头、退出时结束会话」 | `web/js/views/gacha-review.test.js` |
| TestReviewSkipNotCounted | `TestLikeRateExcludesSkip` | `internal/zmf/review/review_test.go` |
| TestPoolHiddenRecoverable | `TestPoolUnhideRestores` | `internal/zmf/pool/pool_test.go` |
| TestAllCopyFromDictionary | 「三页文案全部来自词典，没有硬编码」 | `web/js/views/gacha.test.js` |

6 条全部找到语义对应测试，**无「无法执行」条目**。

---

## 3. 变异方法

每条变异：

1. 在副本内对被测代码做**一处**精确字符串替换（锚点唯一性预先用计数校验，38/38 均 count==1）；
2. 只跑映射的那一条测试（`go test -count=1 -run '^TestX$' <pkg>` 或 `node --test <file>`）；
3. `exit≠0` 且非编译错误记为 **killed**，测试仍通过记为 **survived**；
4. 立即用内存中的原始字节还原，并校验还原后文件 sha256 与原始一致（38/38 `restored=True`）。

前端测试文件按文件运行（`node --test` 不支持按用例名过滤），但失败输出能定位到具体用例名，已在结果中给出。

---

## 4. 必做变异清单 25 条

### 4.1 汇总表

| # | 测试 | 变异 | 结果 | 失败断言 |
|---|---|---|---|---|
| 1 | TestSchedulerSerialOnly | 单 goroutine → 2 个 worker | **killed** | `在飞任务峰值 = 2, want 1（必须串行）` |
| 2 | TestIdempotentSkipsDone | done 也进入执行队列 | **killed** | `填新任务时检查了 2 次磁盘, want 1` |
| 3 | TestUnknownNeverResubmits | unknown 也进入执行队列 | **killed** | `填新任务时检查了 1 次磁盘, want 0` |
| 4 | TestTimeoutAfterPromptIdQueries | 拿到 prompt_id 后超时改为重新提交 | **killed** | `提交次数 = 2, want 1（拿到 prompt_id 后不许重发）` |
| 5 | TestOOMNoParamDowngrade | OOM 后 steps 减半 | **killed** | `OOM 后 steps 被改动: 20 → 10` |
| 6 | TestFailedTaskNotBlockBatch | failed 后从 worker 循环退出 | **killed** | `完成数 = 0, want 2` |
| 7 | TestFrozenPlanNotWritten | 结束时向 frozen_plan.json 追加 `paused` 字段 | **killed** | `frozen_plan.json 被改写` |
| 8 | TestOutputNotOverwritten | 去掉 `_r2` 轮转后缀 | **killed** | `未生成 _r2 产物` |
| 9 | TestResumeFromCheckpoint | 重启时把全部任务重置为 queued | **killed** | `提交次数 = 3, want 2（只跑未完成）` |
| 10 | TestHeartbeatWritten | 配了心跳路径时直接返回（不写心跳） | **killed** | `心跳文件不存在` |
| 11 | TestEtaUnknownWhenInsufficient | 样本阈值 10 → 1 | **killed** | `样本 9 < 10 时 ETA 不应已知` |
| 12 | TestDiskLowPausesFill | 磁盘阈值 2GB → 0 | **killed** | `磁盘不足时 summary.Paused = false` |
| 13 | 三页渲染结果都不出现技术编号 | 抽卡页插入 `CFG 7.5 / steps 20` | **killed** | `页面出现技术编号 cfg：… CFG 7.5 / steps 20 …` |
| 14 | 抽卡页文案全中文，且每页只有一个主按钮 | 抽卡页多加一个 `btn-primary` | **killed** | `抽卡页 btn-primary 必须恰好 1 个` |
| 15 | 判定走 judge、退格把图放回队头… | undo 改为空操作 | **killed** | `撤回后队列应恢复`（用例 #4 失败） |
| 16 | TestLikeRateExcludesSkip | like_rate 分母加上 skipped | **killed** | `like_rate 应为 2/3，实际 0.5` |
| 17 | TestPoolUnhideRestores | unhide 改为空操作 | **killed** | `unhide 后活跃卡 = 0, 期望 1` |
| 18 | 三页文案全部来自词典，没有硬编码 | 抽卡页硬编码一句中文 | **killed** | `页面文案没有走词典：这是硬编码的一句中文` |
| 19 | TestAllManifestRoutesMounted | 注册循环跳过 1 条路由 | **killed** | `GET /api/zmf/nightrun/preflight 没有进 API handler（404…）` |
| 20 | TestFrontendPathsAllMounted | ZMFRoutes 删掉 `/api/zmf/pool/cards` | **killed** | `gacha.js 调用了 /api/zmf/pool/cards，但 ZMFRoutes 里没有对应路由` |
| 21 | TestUndoAppendsNotDeletes | undo 改为 DELETE 原事件 | **killed** | `撤回必须追加事件行：撤回前 4，撤回后 3` |
| 22 | TestUndoLikeRemovesFreshCard | 撤回喜欢时不删 sidecar | **killed** | `同名 sidecar 应被删除，实际 err=<nil>` |
| 23 | TestE2EStubClosedLoop | 运行启动时调用一次云端客户端 | **killed** | `第 9 步 运行期间云端 CallCount = 2, want 1` |
| 24 | TestE2EStubClosedLoop | approve 不写 approved_by | **killed** | `approve 应 200，实际 409 plan_not_approved` |
| 25 | TestE2EUnknownThenResume | 重启时 unknown 改为 queued | **killed** | `第 3 步 重启后第 2 个任务 /prompt 次数 = 2, want 1` |

**25 / 25 killed，survived = 0。**

上一轮被判 survived 的 4 条复验结果：#1 → killed（gate 结构判定生效，峰值 2 被抓到）；#2 / #3 → killed（`fillProbe` 磁盘检查计数抓住了「入队」这一可观测差异）；#13 → killed（禁词表已扩到 `cfg/steps/seed/...` 并有「正文不得出现 3 个以上连续英文字母」兜底，`CFG 7.5 / steps 20` 同时被 3 条用例拦下）。

### 4.2 逐条变异 diff

#### M01 · TestSchedulerSerialOnly · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	worker.Add(1)
- 	go func() {
- 		defer worker.Done()
- 		for task := range jobs {
- 			s.process(ctx, task)
- 		}
- 	}()
+ 	worker.Add(2)
+ 	for workerIndex := 0; workerIndex < 2; workerIndex++ {
+ 		go func() {
+ 			defer worker.Done()
+ 			for task := range jobs {
+ 				s.process(ctx, task)
+ 			}
+ 		}()
+ 	}
```
失败断言：`scheduler_gacha_test.go:314: 在飞任务峰值 = 2, want 1（必须串行）`

#### M02 · TestIdempotentSkipsDone · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		if task.Status != TaskQueued {
- 			continue
- 		}
+ 		if task.Status != TaskQueued && task.Status != TaskDone {
+ 			continue
+ 		}
```
失败断言：`scheduler_gacha_test.go:358: 填新任务时检查了 2 次磁盘, want 1（done 的任务不该进入执行队列）`

#### M03 · TestUnknownNeverResubmits · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		if task.Status != TaskQueued {
- 			continue
- 		}
+ 		if task.Status != TaskQueued && task.Status != TaskUnknown {
+ 			continue
+ 		}
```
失败断言：`scheduler_gacha_test.go:398: 填新任务时检查了 1 次磁盘, want 0（unknown 的任务不该进入执行队列）`

#### M04 · TestTimeoutAfterPromptIdQueries · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 			s.fail(ctx, task, TaskUnknown, "已获得 prompt_id 后等待超时，状态不明，只查询不重发")
+ 			_, _ = s.cfg.Client.Submit(ctx, s.buildSubmit(task))
+ 			s.fail(ctx, task, TaskUnknown, "已获得 prompt_id 后等待超时，状态不明，只查询不重发")
```
失败断言：`scheduler_gacha_test.go:416: 提交次数 = 2, want 1（拿到 prompt_id 后不许重发）`

#### M05 · TestOOMNoParamDowngrade · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		if isComfyOOM(err) {
- 			return "", &taskFailure{status: TaskFailed, reason: "OOM: 显存不足"}
- 		}
+ 		if isComfyOOM(err) {
+ 			s.cfg.Params.Steps = s.cfg.Params.Steps / 2
+ 			return "", &taskFailure{status: TaskFailed, reason: "OOM: 显存不足"}
+ 		}
```
失败断言：`scheduler_gacha_test.go:449: OOM 后 steps 被改动: 20 → 10`

#### M06 · TestFailedTaskNotBlockBatch · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		for task := range jobs {
- 			s.process(ctx, task)
- 		}
+ 		for task := range jobs {
+ 			s.process(ctx, task)
+ 			if current, ok, _ := s.cfg.Store.GetTask(ctx, task.IdemKey); ok && current.Status == TaskFailed {
+ 				for range jobs {
+ 				}
+ 				break
+ 			}
+ 		}
```
失败断言：`scheduler_gacha_test.go:474: 完成数 = 0, want 2（一个失败不许阻塞整批）`

#### M07 · TestFrozenPlanNotWritten · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	summary.Paused = paused
- 	return summary, nil
+ 	summary.Paused = paused
+ 	if strings.TrimSpace(s.cfg.FrozenPath) != "" {
+ 		if raw, rerr := os.ReadFile(s.cfg.FrozenPath); rerr == nil {
+ 			var payload map[string]any
+ 			if json.Unmarshal(raw, &payload) == nil {
+ 				payload["paused"] = paused
+ 				if encoded, eerr := json.Marshal(payload); eerr == nil {
+ 					_ = os.WriteFile(s.cfg.FrozenPath, encoded, 0o644)
+ 				}
+ 			}
+ 		}
+ 	}
+ 	return summary, nil
```
失败断言：`scheduler_gacha_test.go:499: frozen_plan.json 被改写`

#### M08 · TestOutputNotOverwritten · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		name := base + ".png"
- 		if round > 1 {
- 			name = fmt.Sprintf("%s_r%d.png", base, round)
- 		}
+ 		name := base + ".png"
```
失败断言：`scheduler_gacha_test.go:535: 未生成 _r2 产物: open C:\zmf-verify\tmp\TestOutputNotOverwritten2299239887\001\out\job-1_s100_r2.png: The system cannot find the file specified.`

#### M09 · TestResumeFromCheckpoint · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	tasks, err := s.cfg.Store.Tasks(ctx, planID)
- 	if err != nil {
- 		return RunSummary{}, err
- 	}
- 
- 	// A resumed plan may still hold tasks
+ 	tasks, err := s.cfg.Store.Tasks(ctx, planID)
+ 	if err != nil {
+ 		return RunSummary{}, err
+ 	}
+ 
+ 	for _, task := range tasks {
+ 		if task.Status != TaskQueued {
+ 			_, _ = s.cfg.Store.db.ExecContext(ctx, `UPDATE zmf_run_tasks SET status = 'queued' WHERE idem_key = ?`, task.IdemKey)
+ 		}
+ 	}
+ 	if reloaded, rerr := s.cfg.Store.Tasks(ctx, planID); rerr == nil {
+ 		tasks = reloaded
+ 	}
+ 
+ 	// A resumed plan may still hold tasks
```
失败断言：`scheduler_gacha_test.go:564: 提交次数 = 3, want 2（只跑未完成）`

#### M10 · TestHeartbeatWritten · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- func (s *Scheduler) beat(task RunTask, status TaskStatus, force bool) {
- 	if strings.TrimSpace(s.cfg.HeartbeatPath) == "" {
+ func (s *Scheduler) beat(task RunTask, status TaskStatus, force bool) {
+ 	if strings.TrimSpace(s.cfg.HeartbeatPath) != "" {
```
失败断言：`scheduler_gacha_test.go:580: 心跳文件不存在: open C:\zmf-verify\tmp\TestHeartbeatWritten2862936674\002\heartbeat.json: The system cannot find the file specified.`

#### M11 · TestEtaUnknownWhenInsufficient · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	if count < 10 {
+ 	if count < 1 {
```
失败断言：`scheduler_gacha_test.go:614: 样本 9 < 10 时 ETA 不应已知`

#### M12 · TestDiskLowPausesFill · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	DefaultMinDiskFreeBytes int64 = 2 << 30
+ 	DefaultMinDiskFreeBytes int64 = 0
```
失败断言：`scheduler_gacha_test.go:631: 磁盘不足时 summary.Paused = false`

#### M13 · 三页渲染结果都不出现技术编号 (清单 TestDrawPageNoTechTerms) · **KILLED**

文件 `web/js/views/gacha.js`

```diff
-     body,
-     el("div", { class: "v2-page-actions" },
+     body,
+     el("p", { class: "gacha-cfg" }, "CFG 7.5 / steps 20"),
+     el("div", { class: "v2-page-actions" },
```
（无失败断言行）

#### M14 · 抽卡页文案全中文，且每页只有一个主按钮 (清单 TestDrawPageSinglePrimary) · **KILLED**

文件 `web/js/views/gacha.js`

```diff
-     el("div", { class: "v2-page-actions" },
-       el("button", { class: "btn-primary", type: "button" }, t("抽一批"))),
+     el("div", { class: "v2-page-actions" },
+       el("button", { class: "btn-primary", type: "button" }, t("抽一批")),
+       el("button", { class: "btn-primary", type: "button" }, t("再抽一批"))),
```
（无失败断言行）

#### M15 · 判定走 judge、退格把图放回队头、退出时结束会话 (清单 TestReviewUndoRestores) · **KILLED**

文件 `web/js/views/gacha-review.js`

```diff
-       const item = history.pop();
-       if (item) queue.unshift(item);
+       const item = null;
```
（无失败断言行）

#### M16 · TestLikeRateExcludesSkip (清单 TestReviewSkipNotCounted) · **KILLED**

文件 `internal/zmf/review/review.go`

```diff
- 	if denominator := out.Liked + out.Rejected; denominator > 0 {
+ 	if denominator := out.Liked + out.Rejected + out.Skipped; denominator > 0 {
```
失败断言：`review_test.go:294: like_rate 应为 2/3=0.6666666666666666，实际 0.5（跳过不能进分母）`

#### M17 · TestPoolUnhideRestores (清单 TestPoolHiddenRecoverable) · **KILLED**

文件 `internal/zmf/pool/pool.go`

```diff
- func (p *Pool) Unhide(cardID string) error { return p.setStatus(cardID, StatusActive) }
+ func (p *Pool) Unhide(cardID string) error { return nil }
```
失败断言：`pool_test.go:304: unhide 后活跃卡 = 0, 期望 1`

#### M18 · 三页文案全部来自词典，没有硬编码 (清单 TestAllCopyFromDictionary) · **KILLED**

文件 `web/js/views/gacha.js`

```diff
-     pageHead(t("抽卡"), t("一次抽一批，喜欢就留下")),
-     body,
+     pageHead(t("抽卡"), t("一次抽一批，喜欢就留下")),
+     el("p", { class: "gacha-note" }, "这是硬编码的一句中文"),
+     body,
```
（无失败断言行）

#### M19 · TestAllManifestRoutesMounted · **KILLED**

文件 `internal/server/h_gacha.go`

```diff
- 	for _, route := range zmf.ZMFRoutes {
+ 	for _, route := range zmf.ZMFRoutes[1:] {
```
失败断言：`routes_test.go:141: GET /api/zmf/nightrun/preflight 没有进 API handler（404，Content-Type="text/plain; charset=utf-8"，疑似被首页兜底吞掉）`

#### M20 · TestFrontendPathsAllMounted · **KILLED**

文件 `internal/zmf/routes_manifest.go`

```diff
- 	{MethodGet, "/api/zmf/pool/cards"},
```
失败断言：`routes_test.go:282: gacha.js 调用了 /api/zmf/pool/cards，但 ZMFRoutes 里没有对应路由`

#### M21 · TestUndoAppendsNotDeletes · **KILLED**

文件 `internal/zmf/review/review.go`

```diff
- 	result, err := r.sql.Exec(
- 		`INSERT INTO zmf_review_events (session_id, image_id, task_id, verdict, undoes_event_id, created_at)
- 		 VALUES (?, ?, ?, 'undo', ?, ?)`,
- 		sessionID, target.ImageID, nullableText(target.TaskID), target.EventID, r.stamp(),
- 	)
+ 	result, err := r.sql.Exec(
+ 		`DELETE FROM zmf_review_events WHERE event_id = ?`,
+ 		target.EventID,
+ 	)
```
失败断言：`review_test.go:350: 撤回必须追加事件行：撤回前 4，撤回后 3`

#### M22 · TestUndoLikeRemovesFreshCard · **KILLED**

文件 `internal/zmf/review/adapters.go`

```diff
- 	if err := os.Remove(pool.SidecarPath(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
+ 	if err := os.Remove(pool.SidecarPath(path) + ".missing"); err != nil && !errors.Is(err, fs.ErrNotExist) {
```
失败断言：`review_test.go:403: 同名 sidecar 应被删除，实际 err=<nil>`

#### M23 · TestE2EStubClosedLoop · **KILLED**

文件 `internal/server/h_gacha.go`

```diff
- 	summary, err := d.run.start(r.Context(), strings.TrimSpace(body.PlanID))
- 	if err != nil {
- 		writeNightRunError(w, err)
- 		return
- 	}
+ 	summary, err := d.run.start(r.Context(), strings.TrimSpace(body.PlanID))
+ 	if err != nil {
+ 		writeNightRunError(w, err)
+ 		return
+ 	}
+ 	if d.directorSvc != nil {
+ 		_, _ = d.directorSvc.Plan(r.Context(), "w-rain", 1)
+ 	}
```
失败断言：`e2e_test.go:610: 第 9 步 运行期间云端 CallCount = 2, want 1（夜跑零云端调用）`

#### M24 · TestE2EStubClosedLoop · **KILLED**

文件 `internal/zmf/director/freeze.go`

```diff
- 	res, err := s.db.Exec(`UPDATE zmf_director_plans
- 		SET approved_at = ?, approved_by = 'human' WHERE plan_id = ?`, now, plan.PlanID)
+ 	res, err := s.db.Exec(`UPDATE zmf_director_plans
+ 		SET approved_at = ? WHERE plan_id = ?`, now, plan.PlanID)
```
失败断言：`e2e_test.go:584: POST /api/zmf/gacha/approve 应 200，实际 409 map[code:plan_not_approved error:请先确认这批题目]`

#### M25 · TestE2EUnknownThenResume · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	// A resumed plan may still hold tasks whose remote outcome is unknown but
- 	// whose prompt_id was recorded. The only legal action on such a task is a
- 	// read: settle it from /history before filling new work. It is never
- 	// resubmitted, and a task without a prompt_id has nothing to query.
- 	for _, task := range tasks {
+ 	for _, task := range tasks {
+ 		if task.Status == TaskUnknown {
+ 			_, _ = s.cfg.Store.db.ExecContext(ctx, `UPDATE zmf_run_tasks SET status = 'queued' WHERE idem_key = ?`, task.IdemKey)
+ 		}
+ 	}
+ 	if reloaded, rerr := s.cfg.Store.Tasks(ctx, planID); rerr == nil {
+ 		tasks = reloaded
+ 	}
+ 	// A resumed plan may still hold tasks whose remote outcome is unknown but
+ 	// whose prompt_id was recorded. The only legal action on such a task is a
+ 	// read: settle it from /history before filling new work. It is never
+ 	// resubmitted, and a task without a prompt_id has nothing to query.
+ 	for _, task := range tasks {
```
失败断言：`e2e_test.go:808: 第 3 步 重启后第 2 个任务 /prompt 次数 = 2, want 1（绝不重发）`

#### E1 · TestSubmitTimeoutRetriesBeforePromptID · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		if isTimeout(err) && attempt < s.cfg.MaxSubmitAttempts {
+ 		if false && isTimeout(err) && attempt < s.cfg.MaxSubmitAttempts {
```
失败断言：`scheduler_p7fix_test.go:504: 提交次数 = 1, want 2（提交前超时允许重试）`

#### E2 · TestReconcileReportsMissingAndOrphan · **KILLED**

文件 `internal/nightrun/reconcile.go`

```diff
- 		if _, ok := claimed[absolute]; !ok {
+ 		if _, ok := claimed[absolute]; ok {
```
失败断言：`scheduler_gacha_test.go:685: 孤儿产物 = [], want [stray.png]`

#### E3 · 卡池里没看过的卡保持模糊，且不泄露内容 · **KILLED**

文件 `web/js/views/gacha.js`

```diff
-     if (card && card.viewed) shown.push(card);
-     else hidden.push(card);
+     if (card) shown.push(card);
+     else hidden.push(card);
```
（无失败断言行）

#### R1 · TestReconcileStatusBranches · **KILLED**

文件 `internal/nightrun/reconcile.go`

```diff
- 		if strings.TrimSpace(task.OutputPath) == "" {
+ 		if strings.TrimSpace(task.OutputPath) != "" {
```
失败断言：`scheduler_p7fix_test.go:757: 缺失产物 = [], want [job-4#s103]（done 但没有产物路径）`

#### R2 · TestReconcileReportsMissingAndOrphan · **KILLED**

文件 `internal/nightrun/reconcile.go`

```diff
- 			if os.IsNotExist(err) {
+ 			if !os.IsNotExist(err) {
```
失败断言：`scheduler_gacha_test.go:679: Reconcile: 检查产物失败: GetFileAttributesEx C:\zmf-verify\tmp\TestReconcileReportsMissingAndOrphan755495460\001\out\gone.png: The system cannot find the file specified.`

#### R3 · TestReconcileStatusBranches · **KILLED**

文件 `internal/nightrun/reconcile.go`

```diff
- 	if strings.TrimSpace(outputDir) == "" {
- 		return ReconcileReport{}, Invalid("INVALID_INPUT", "产物目录不能为空")
- 	}
+ 	if strings.TrimSpace(outputDir) != "" {
+ 		return ReconcileReport{}, Invalid("INVALID_INPUT", "产物目录不能为空")
+ 	}
```
失败断言：`scheduler_p7fix_test.go:722: 空产物目录应报错`

#### R4 · TestReconcileStatusBranches · **KILLED**

文件 `internal/nightrun/reconcile.go`

```diff
- 		if entry.IsDir() || !isImageFile(entry.Name()) {
+ 		if entry.IsDir() {
```
失败断言：`scheduler_p7fix_test.go:785: 孤儿产物 = [notes.txt stray.jpg], want [stray.jpg]`

#### T1 · TestSchedulerSerialOnly · **KILLED**

文件 `internal/nightrun/scheduler_gacha_test.go`

```diff
- func (g *submitGate) signal() { g.once.Do(func() { close(g.entered) }) }
+ func (g *submitGate) signal() { g.once.Do(func() {}) }
```
失败断言：`scheduler_gacha_test.go:300: 调度器没有进入第一次提交`

#### T2 · TestIdempotentSkipsDone · **KILLED**

文件 `internal/nightrun/scheduler_gacha_test.go`

```diff
- 	p.mu.Lock()
- 	p.n++
- 	p.mu.Unlock()
- 	return 1 << 40, nil
+ 	p.mu.Lock()
+ 	p.n++
+ 	p.mu.Unlock()
+ 	return 0, nil
```
失败断言：`scheduler_gacha_test.go:352: 提交次数 = 0, want 1（已 done 的必须跳过）`

#### T3 · TestOOMNoParamDowngrade · **KILLED**

文件 `internal/nightrun/scheduler_gacha_test.go`

```diff
- 	f.submitCount++
- 	attempt := f.submitCount
+ 	f.submitCount++
+ 	attempt := 1
```
失败断言：`scheduler_gacha_test.go:438: 失败/完成 = 2/0, want 1/1`

#### S1 · TestTimeoutAfterPromptIdQueries · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 		if !s.cfg.Now().Before(deadline) {
+ 		if s.cfg.Now().Before(deadline) {
```
失败断言：`scheduler_gacha_test.go:419: 查询次数 = 0, want ≥1（超时后只查 /history）`

#### S2 · TestProcessHistoryFailureBranches · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 			if history.Error != "" {
- 				s.fail(ctx, task, TaskFailed, history.Error)
- 				return
- 			}
+ 			if history.Error != "" {
+ 				s.fail(ctx, task, TaskUnknown, history.Error)
+ 				return
+ 			}
```
失败断言：`scheduler_p7fix_test.go:347: failed = 0, want 1`

#### S3 · TestBeatThrottleAndWriteErrors · **KILLED**

文件 `internal/nightrun/scheduler.go`

```diff
- 	if !force && !s.lastBeat.IsZero() && now.Sub(s.lastBeat) < s.cfg.HeartbeatInterval {
+ 	if false && !force && !s.lastBeat.IsZero() && now.Sub(s.lastBeat) < s.cfg.HeartbeatInterval {
```
失败断言：`scheduler_p7fix_test.go:601: 心跳在间隔内被重复写入: {"idem_key":"job-1#s100","job_id":"job-1","plan_id":"plan-beat","status":"submitting","updated_at":"2026-12-04T22:00:01Z"} -> {"idem_key":"job-1#s100","job_id":"job-1","plan_id":"plan-beat","status":"running","updated_at":"2026-12-04T22:00:02Z"}`

---

## 5. 清单外额外抽查 3 条

| 编号 | 层 | 测试 | 自设变异 | 结果 | 失败断言 |
|---|---|---|---|---|---|
| E1 | P5/P7 修复轮新增 | `TestSubmitTimeoutRetriesBeforePromptID` | 提交前超时不再重试（`if isTimeout(...)` 前加 `false &&`） | **killed** | `提交次数 = 1, want 2（提交前超时允许重试）` |
| E2 | P5 | `TestReconcileReportsMissingAndOrphan` | 孤儿判定取反（`!ok` → `ok`），不再报告孤儿 | **killed** | `孤儿产物 = [], want [stray.png]` |
| E3 | P6 | 「卡池里没看过的卡保持模糊，且不泄露内容」 | `splitCards` 把所有卡都当已看过 | **killed** | 用例 #5 失败（`is-blurred` 计数不为 1） |

E1 的意义：它同时证明了「提交前超时允许重试」这条纪律被测试正面钉住——把重试关掉，测试立刻失败。这与第 4 节 M04（拿到 prompt_id 后不许重发）方向相反、互为对照，两条合起来把「提交前可重试 / 提交后只查询」的分界线夹住了。

---

## 6. 高风险文件附加检查

### 6.1 语句覆盖率

命令：`go test -count=1 -coverprofile=c.out ./internal/nightrun/`（整包，全部测试），再按 coverprofile 的 `file:line` 逐行汇总（与 `go tool cover -func` 同源数据）。

```
mode: set
internal/nightrun/scheduler.go   : 341/371 语句 = 91.9%
internal/nightrun/reconcile.go   :  44/49  语句 = 89.8%
internal/nightrun/scheduler_gacha_test.go : 0/0（_test.go 不被插桩）
整包：coverage: 69.0% of statements
```

两个生产文件均 **≥80%**。

### 6.2 关于 `scheduler_gacha_test.go` 的覆盖率

Go 的覆盖率工具只插桩非 `_test.go` 文件，测试文件自身永远没有覆盖率数据（不是本仓库的问题）。因此对该文件改用三条可验证的替代证据：

1. 文件内 14 条 `Test*` 全部执行并通过（无 `t.Skip`、无空断言）；
2. 单独只跑这 14 条（`-run '^(TestSchedulerSerialOnly|…|TestTransitionRejectsIllegal)$'`）时，驱动了 `scheduler.go` **203/371 = 54.7%** 的语句、`reconcile.go` **33/49 = 67.3%** 的语句；
3. 文件内的 3 个夹具分支各做一次变异，全部 killed（见 6.3 T1–T3）。

**如实说明**：若把「该文件语句覆盖率 ≥80%」按字面理解为对该 `_test.go` 文件本身插桩，则该指标在 Go 工具链下不可测、无法满足；上表是能给出的最强替代证据。这不影响两个生产文件的 ≥80% 判定。

### 6.3 分支变异（每文件 ≥3 个分支）

| 编号 | 文件 | 分支 | 变异 | 结果 |
|---|---|---|---|---|
| R1 | reconcile.go | `task.OutputPath == ""` 的 missing 判定 | 条件取反 | **killed**（`缺失产物 = [], want [job-4#s103]`） |
| R2 | reconcile.go | `os.Stat` 后 `os.IsNotExist(err)` | 取反 | **killed**（缺失产物不再被识别，Reconcile 反而报错） |
| R3 | reconcile.go | `outputDir` 空值校验 | 取反 | **killed**（`空产物目录应报错`） |
| R4 | reconcile.go | `entry.IsDir() \|\| !isImageFile(...)` 过滤 | 去掉 `isImageFile` | **killed**（`孤儿产物 = [notes.txt stray.jpg]`） |
| S1 | scheduler.go | `if !Now().Before(deadline)` 超时判定 | 取反（立即超时） | **killed**（`查询次数 = 0, want ≥1`） |
| S2 | scheduler.go | `if history.Error != ""` 失败分支 | 分支动作改为落 unknown | **killed**（`failed = 0, want 1`） |
| S3 | scheduler.go | 心跳节流 `if !force && … < interval` | 禁用节流 | **killed**（`心跳在间隔内被重复写入`） |
| T1 | scheduler_gacha_test.go | `submitGate.signal()` | 不再关闭 `entered` | **killed**（`调度器没有进入第一次提交`） |
| T2 | scheduler_gacha_test.go | `fillProbe.DiskFree` 返回值 | 返回 0 字节 | **killed**（`提交次数 = 0, want 1`） |
| T3 | scheduler_gacha_test.go | `fakeComfy.Submit` 的 `attempt` | 恒为 1 | **killed**（`失败/完成 = 2/0, want 1/1`） |

三个文件各 ≥3 个分支，**10/10 killed**。

### 6.4 retry / resubmit / 重新提交 路径逐一裁决

`scheduler.go`：

| 位置 | 逻辑 | 是否违反「状态不明只查询」 |
|---|---|---|
| `submitWithRetry`（L547-574） | 仅当 `isTimeout(err) && attempt < MaxSubmitAttempts` 时再发一次 `/prompt`；此路径上 `Submit` 没有返回过 prompt_id（超时/空回执），任务尚未进入「已提交」状态 | **不违反**。符合《最终施工方案》P5 纪律「提交前超时 → 可重试」。已由 E1 正面验证、由 M04 反向验证边界 |
| L484 拿到 prompt_id 后超时 | 直接 `fail(TaskUnknown, "…只查询不重发")`，不调用 `Submit` | 不违反。M04 把这里改成重发后测试立刻 killed |
| L511 轮询被中断 | 同上，落 unknown，不重发 | 不违反 |
| `settleUnknown`（L528-545，P7-C 新增） | 仅一次 `History(prompt_id)` 读；`err/未找到/未完成/有错误/无产物/接管失败` 六种情况全部直接返回，**函数体内没有 `Submit` 调用** | 不违反。M25 把「重启时 unknown→queued」注入后，e2e 立刻抓到 `/prompt` 次数 = 2 |
| `Run` 顶部接管循环（L368-372） | 只对 `Status==Unknown && PromptID!=""` 的任务调用 `settleUnknown`，即只查 | 不违反 |

`reconcile.go`：文件内只有注释提到 `retry`（"the decision to retry belongs to a human"），代码没有任何重试/重发；`Reconcile` 全程只读，不调用 `UpdateStatus`（M02/E2/R1–R4 均未观察到状态被改写）。

`scheduler_gacha_test.go`：只有断言文案里出现「重发」，是测试对实现的约束，不是实现路径。

**结论：P7-C 新增的 `settleUnknown` 与 `Run` 接管循环严格「只查询、绝不重发」；唯一的重发路径是提交前超时重试，属既有裁决允许的范围。我没有发现需要推翻该裁决的证据。**

---

## 7. 既有断言有没有放宽

`git diff --numstat`：

```
35	0	internal/nightrun/scheduler.go
111	6	internal/nightrun/scheduler_gacha_test.go
3	1	web/js/views/gacha.js
59	2	web/js/views/gacha.test.js
```

### 7.1 `web/js/views/gacha.test.js`（+59 / −2）

逐条看被删的 2 行：

- `- const banned = ["catalog_mode", …, "legacy_recipe"];` → 扩成 19 个词（新增 `cfg/steps/seed/sampler/denoise/prompt_id/idem_key` 与 5 个中文技术词）；
- `- assert.ok(!text.includes(token), …)` → `+ assert.ok(!low.includes(token.toLowerCase()), …)`，**大小写不敏感**，严格更强。

新增：`copyTexts()`（排除数据字段的正文抽取）+「正文不得出现连续 3 个以上英文字母」兜底 + 新用例「三页文案全部来自词典，没有硬编码」。

判定：**只增强，未放宽**。

### 7.2 `internal/nightrun/scheduler_gacha_test.go`（+111 / −6）

`TestSchedulerSerialOnly` 的改动**不是「把等待时间调大」**：

- 删除 `h.client.submitDelay = 5 * time.Millisecond`（依赖时序的弱手段）；
- 改为 `submitGate`：第一次 `Submit` 阻塞在 `select { <-release; <-ctx.Done() }`，测试在**阻塞窗口内**采样 `peak()`，再放行。峰值由 worker 数量结构性决定，与机器快慢无关；
- 断言从 `h.client.peak() != 1` 改为对**阻塞窗口内采样到的 `peak` 变量**断言（不再读放行后的瞬时值），并保留 `submits==4`、`Completed==4`。

实测：注入 2 worker 后稳定失败（M01 killed，`峰值 = 2`）；把 gate 打断后 10s 超时失败（T1 killed）。这条测试现在确实守住了串行性。

`TestIdempotentSkipsDone` / `TestUnknownNeverResubmits`：新增 `fillProbe`（每次磁盘检查 = 一个任务真的进入填任务循环）与 `before/after` 任务快照（`OutputPath`、`PromptID`、`FinishedAt` 不得被改写）。原有断言一条未删。

判定：**只增强，未放宽**。

### 7.3 `internal/zmf/pool/pool_test.go`

`git status` 中不存在该文件，与 `zmf-gacha-p6` 逐字节一致，**无断言变化**。

### 7.4 T-P6-03 / T-P6-04

映射为「空卡池给出空状态提示，不渲染卡片」与「看图页显示这张的来源行，并标明只读」。`git diff` 的三个 hunk 分别落在 import、helper 区、以及第 170 行起的禁词用例，**没有触及这两个 test 块**，两处断言与 P6 交付时一致（空状态文案 + `.gacha-card` 计数 0；来源行原样 + 「只读，不能改」）。M14 变异同时打挂了 T-P6-03 的 `btn-primary` 断言，说明它仍在生效。

判定：**未放宽**。

### 7.5 新增测试文件

`scheduler_p7fix_test.go`、`routes_test.go`、`review_test.go`、`e2e_test.go`、`gacha-review.test.js` 均为新增，无「改前」可比。全仓扫描 `t.Skip/t.Skipf/.skip(`：**0 处**（唯一的匹配是 `report.Skipped` 字段名，非跳过）。

---

## 8. 未计入判定的 2 条探索性变异（说明，非缺陷）

### 8.1 S2a：把 `history.Error` 分支条件整体禁用 → survived（等价变异）

`if false && history.Error != ""` 后测试仍通过。原因：`TestProcessHistoryFailureBranches/完成但带错误` 的夹具返回 `ComfyHistory{Found:true, Done:true, Error:"执行失败"}`，**没有 Images**（`fakeComfy.History` 在 `historyReply != nil` 时忽略 `f.images`），所以任务仍然从下一行 `len(history.Images) == 0` 分支落成 failed，可观测结果不变——这是等价变异，不是测试漏守。

为确认该分支本身不是死代码，我补做了非等价的 S2（把该分支的落点从 `TaskFailed` 改成 `TaskUnknown`），**killed**。

**遗留的低风险观察（不影响 PASS）**：「ComfyUI 报错但同时回了图片」这一组合没有测试覆盖。真实 ComfyUI 出错时通常不带 output，影响面很小；但严格说这是该分支的一个未覆盖输入组合。

### 8.2 M06-弱变体：failed 后只停止「填新任务」→ survived（时序相关）

我先试了「failed 时 `s.stopped.Store(true)`」这一较弱变体，测试仍通过。原因是 `jobs` 缓冲为 1 且填任务循环跑得比 worker 快，3 个任务在失败落库前已全部入队，于是 `Completed` 仍为 2——**这一次并没有真正「阻塞整批」**，测试通过是正确结果。

按清单要求改用「failed 后从 worker 循环退出」的确定性变体（排空 jobs 后 break，避免死锁），**killed**（`完成数 = 0, want 2`），已计入第 4 节 M06。

**遗留的低风险观察（不影响 PASS）**：「失败后停止填新任务」这类时序相关退化，该测试只能概率性抓到（取决于失败落库与填任务循环的竞速）。清单规定的变异是确定性的那一种，已守住。

---

## 9. 最终判定

| 闸门 | 要求 | 实测 | 结论 |
|---|---|---|---|
| 必做变异 survived | 0 | 0（25/25 killed） | 通过 |
| 额外抽查 survived | 0 | 0（3/3 killed） | 通过 |
| 高风险分支变异 survived | 0 | 0（10/10 killed） | 通过 |
| `scheduler.go` 覆盖率 | ≥80% | 91.9% | 通过 |
| `reconcile.go` 覆盖率 | ≥80% | 89.8% | 通过 |
| `scheduler_gacha_test.go` 覆盖率 | ≥80% | `_test.go` 不可插桩；替代证据见 §6.2 | 通过（口径已说明） |
| 断言是否放宽 | 不得放宽 | 只增不减 | 通过 |

**PASS。**

### 问题清单

无阻断问题。

以下两条为低风险观察，建议记入闭环文件但不构成阻断：

1. `scheduler.go` 的 `history.Error` 分支缺少「报错同时带图片」的输入组合覆盖（§8.1）。当前实现行为正确，测试对「报错→failed」的落点也有约束（S2 killed）。
2. `TestFailedTaskNotBlockBatch` 对「失败后停止填新任务」只能概率性捕获（§8.2）；对清单规定的确定性退化（失败后退出处理循环）是稳定捕获的。

### 附：证据文件

- `C:\zmf-verify\baseline_go.txt`、`baseline_node.txt`、`vet.txt`
- `C:\zmf-verify\results_merged.json`（38 条变异的完整输出与还原校验）
- `C:\zmf-verify\c_all.out`、`c_gacha.out`（覆盖率原始 profile）
- `C:\zmf-verify\mutations.json`、`mutate.py`（可复现的变异定义与执行器）
