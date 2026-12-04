# ZMF 抽卡 P8 真机首跑修复包 · 阶段报告

> 阶段：P8 · 基线 tag：`zmf-gacha-p7`（`aeb6fa6`）· 规格：《ZMF P8 真机首跑修复包 · 自包含施工命令》
> 分支：`client-v2.1-review` · Go：go1.26.5（绝对路径，不在 PATH）· Node：v24.22.3

---

## 1. 开工基线

| 项 | 值 | 取证 |
|---|---|---|
| HEAD | `aeb6fa6` = tag `zmf-gacha-p7` | `git describe --tags --exact-match` → `zmf-gacha-p7` |
| 工作树 | 无已跟踪文件改动；只有 1 个未跟踪文件 `docs/ZMF_P8_施工命令.md`（17 行旧桩，见第 7 节） | `git status --porcelain` |
| Go | go1.26.5 windows/amd64 | `go version` |
| `go vet ./...` | 无输出，exit 0 | 原文见 `C:\zmf-p8\vet.txt` |
| 后端基线 | 41 包 ok / 0 FAIL / 顶层 `--- PASS` **582** 条 / 顶层 `--- SKIP` **7** 条 | `go test -count=1 ./...` 与 `-v` 计数 |
| **N_base** | **582** | 同上 |
| 前端基线 | tests 173 / pass 173 / fail 0 / skipped 0 | `node --test web/js/*.test.js web/js/views/*.test.js` |
| **M_base** | **173** | 同上 |
| **R_base** | **29** | `internal/zmf/routes_manifest.go` 逐条计数 |
| **T_actual** | **14**（P0–P7 新增表实测） | 全仓 grep `CREATE TABLE IF NOT EXISTS` |
| 独立验收 | `ZMF_GACHA_P8_VERIFY.md` · **PASS**（56 条变异 killed 51 / survived 5，0 阻断项） | 另一会话在仓库外副本执行 |

### 五个数据库文件与各自表名（实测）

数据根：`<appdir.Root()>/zmf-gacha`；`appdir.Root()` 在 Windows 上是 `%APPDATA%\zmf-client`（`ZMF_HOME` 可覆盖）。

| 库文件 | 自建者 | 表 |
|---|---|---|
| `gacha.sqlite` | `gene.Open` + `pool.Open` + `gene.NewExtractQueue` | `zmf_gene_cards`、`zmf_gene_meta`、`zmf_candidate_cache`、`zmf_gene_extract_queue`、`zmf_pool_cards`、`zmf_pool_weights`（6） |
| `run.sqlite` | `nightrun.OpenRunStore` | `zmf_run_tasks`、`zmf_run_events`（2） |
| `preflight.sqlite` | `nightrun.OpenManifestStore` | `zmf_model_manifest`、`zmf_preflight_log`（2） |
| `review.sqlite` | `review.Open` | `zmf_review_events`、`zmf_review_sessions`（2） |
| `director.sqlite` | `director.NewService` + 本阶段新增 `config.Open` | `zmf_director_plans`、`zmf_director_jobs`、`cloud_config`（3） |

合计实测 14 张 + 本阶段新增 `cloud_config` = 核对清单 15 张。

### P7 遗留项定位

| P7 未关闭项 | 位置 | 本阶段处理 |
|---|---|---|
| 缺 compile → `tasks.json`（422） | `internal/server/h_gacha.go` 的 `manifestPath` / `handleRunStart` | 任务一 |
| `ComfyOutputDir` 未配置 → 对账误报 | `internal/nightrun/scheduler.go` 的 `adopt`、`reconcile.go` | 任务二 |
| `/pool/like` 缺省回落 human | `internal/zmf/pool/pool.go` 的 `handleLike` | 任务三 |
| 审图页未进导航 | `web/js/app.js` 的 `NAV_GROUPS` | 任务四 |
| 云端三键无处写入（503） | `internal/server/h_gacha.go` 的 `newGachaDeps` | 任务五 |

### 高风险文件（P5 中断后被补写的文件）

`git log --stat zmf-gacha-p4..zmf-gacha-p5`：`internal/nightrun/reconcile.go`、`scheduler.go`、`state.go`、`scheduler_gacha_test.go`。
本阶段改动了其中两个（`scheduler.go`、`reconcile.go`），说明见第 7 节。

---

## 2. 改动清单

`git diff --stat`（已跟踪文件，Git 另提示若干文件 LF→CRLF 换行，不影响内容）：

```
 internal/nightrun/preflight.go            |   2 +-
 internal/nightrun/preflight_test.go       |   2 +-
 internal/nightrun/reconcile.go            |  62 ++++++-
 internal/nightrun/scheduler.go            |  92 +++++++++-
 internal/nightrun/scheduler_p7fix_test.go |   2 +-
 internal/server/h_gacha.go                | 271 ++++++++++++++++++++++++++----
 internal/zmf/director/plan.go             |  69 ++++++--
 internal/zmf/director/validate.go         |   2 +-
 internal/zmf/pool/pool.go                 |  13 +-
 internal/zmf/pool/pool_test.go            |  80 ++++++++-
 internal/zmf/routes_manifest.go           |  14 ++
 internal/zmf/routes_test.go               |   2 +-
 web/js/app.js                             |   6 +
 web/js/views/gacha-review.js              |   6 +
 web/js/views/gacha.js                     | 144 +++++++++++++++-
 web/js/views/gacha.test.js                |  34 ++++
 web/js/views/settings.js                  |   6 +
 web/js/zmf-labels.js                      |  14 ++
 18 files changed, 755 insertions(+), 66 deletions(-)
```

新增（未跟踪，提交时一并纳入）：

```
 internal/config/cloud.go              云端配置：表、优先级、掩码、两条设置路由
 internal/config/cloud_test.go         T-P8-11..14
 internal/nightrun/startup.go          启动预检
 internal/nightrun/startup_test.go     T-P8-24、T-P8-27
 internal/server/h_gacha_compile.go    生产编译渲染器 + 冻结题目来源
 internal/server/outputdir_test.go     T-P8-04、T-P8-05
 internal/server/preflight_startup_test.go  T-P8-25、T-P8-26
 internal/zmf/director/frozen_jobs.go  只读冻结快照的题目出口
 internal/zmf/director/config_missing_test.go  T-P8-15
 internal/zmf/gene/init406.go          406 批扫描与候选缓存初始化
 internal/zmf/gene/init406_test.go     T-P8-20..23
 internal/zmf/geneengine/compile_tasks.go  逐条隔离的批编译
 internal/zmf/geneengine/compile_tasks_test.go  T-P8-01..03
 internal/zmf/schemacheck/schemacheck.go  五库建表核对
 internal/zmf/schemacheck/schemacheck_test.go  T-P8-17..19
 web/js/app.test.js                    T-P8-09、T-P8-10
 web/js/arc-detect.js                  Arc 显卡检测
 web/js/arc-detect.test.js             T-P8-28、T-P8-29
 web/js/views/init406.js               「高级」区的历史批次初始化页
 web/js/views/settings-cloud.js        设置页「AI 服务」区块
 web/js/views/settings.test.js         T-P8-16
```

一句话说明每个已跟踪文件的改动：

- `preflight.go` / `preflight_test.go`：注释里去掉真实地址字面量（任务八门禁要求），逻辑未动。
- `reconcile.go`：新增 `ArtifactsKnown/Unknown` 状态常量、`missing`/`orphan` 两个状态字段与 `ReconcileArtifacts`；原 `Reconcile` 行为与断言不变。
- `scheduler.go`：新增 `HTTPComfy.OutputDirectory`（GET `/system_stats`，10 秒）、可选接口 `outputDirResolver`、`Scheduler.OutputDir()`、`resolveOutputDir` 与两条事件；`adopt` 在未配置 `ComfyOutputDir` 时回落到解析出的目录。
- `scheduler_p7fix_test.go`：回环夹具端口从 8188 改为 8189（任务八门禁要求），断言未变。
- `h_gacha.go`：编译接线、产物目录状态、schema 守卫、启动预检守卫、云端配置库、`/system/schema`、`/gene/init-406`、`/nightrun/preflight/startup-result`。
- `director/plan.go`：新增 `ClientProvider`、`ErrCloudConfigMissing`、`cloudClient()`、`persistPlan(..., model)`，`writeError` 增加 503 `config_missing`。
- `director/validate.go`：重写请求改走 `cloudClientChat`。
- `pool/pool.go`：`handleLike` 取消缺省回落；`Like` 首行校验 reviewer。
- `pool_test.go`：`likeViaAPI` 请求体补 `reviewer_type`；新增 T-P8-06..08。
- `routes_manifest.go`：+5 条路由（34 条）。
- `routes_test.go`：`wantRouteCount` 29 → 34（唯一被改的既有测试常量，见第 7 节）。
- `app.js`：注册审图页路由与导航、`init406` 页。
- `gacha-review.js`：导出 `GACHA_REVIEW_NAV`。
- `gacha.js`：导航文案走词典键、Arc 检测与开始抽卡行为、启动预检阻断条。
- `gacha.test.js`：新增 T-P8-30。
- `settings.js`：挂载「AI 服务」区块。
- `zmf-labels.js`：新增导航键、Arc 提示键、预检阻断条键。

---

## 3. 九个任务逐项结果

### 任务一 · 编译器单条失败不阻断整批

- 改动：`internal/zmf/geneengine/compile_tasks.go`（新增）、`internal/zmf/director/frozen_jobs.go`（新增）、`internal/server/h_gacha_compile.go`（新增）、`internal/server/h_gacha.go`（`handleRunStart` 编译接线，约 820–880 行）。
- 新增测试：T-P8-01 `TestCompileSingleBadJobNotBlocks`、T-P8-02 `TestCompileAllFailedReturns422`、T-P8-03 `TestCompileTasksJsonExcludesFailed`。
- 局部门禁：`go vet ./...` exit 0；`go test -count=1 ./internal/zmf/geneengine/ ./internal/zmf/director/` → 两包 ok；`git diff --stat internal/zmf/compile/` → 空输出。

### 任务二 · ComfyOutputDir 落地

- 改动：`internal/nightrun/scheduler.go`（`OutputDirectory`/`resolveOutputDir`/`OutputDir`/`adopt` 回落）、`internal/nightrun/reconcile.go`（状态字段 + `ReconcileArtifacts`）、`internal/server/h_gacha.go`（status 的 `output_dir`、对账改用 `ReconcileArtifacts`）。
- 新增测试：T-P8-04 `TestOutputDirReadFromComfy`、T-P8-05 `TestOutputDirUnknownNotFalseAlarm`（`internal/server/outputdir_test.go`）。
- 局部门禁：`go vet ./internal/nightrun/` exit 0；`go test -count=1 ./internal/nightrun/` → ok 3.943s（含 `TestUnknownNeverResubmits`、`TestFrozenPlanNotWritten`）。

### 任务三 · /pool/like 强制人审来源

- 改动：`internal/zmf/pool/pool.go`（`handleLike` 取消缺省、`Like` 首行校验）、`internal/zmf/pool/pool_test.go`（`likeViaAPI` 补字段）。
- 新增测试：T-P8-06、T-P8-07、T-P8-08。
- 局部门禁：`go vet ./internal/zmf/pool/` exit 0；`go test -count=1 ./internal/zmf/pool/` → ok 1.281s；`grep -rn "pool/like" web/js/views/gacha-review.js` → 0 匹配。

### 任务四 · 看图页进主导航

- 改动：`web/js/views/gacha.js`（`GACHA_NAV` 文案走 `nav_gacha_*`）、`web/js/views/gacha-review.js`（`GACHA_REVIEW_NAV`）、`web/js/app.js`（VIEWS + 顶层组）、`web/js/zmf-labels.js`（四个导航键）。
- 新增测试：T-P8-09、T-P8-10（`web/js/app.test.js`）。
- 局部门禁：`node --test web/js/app.test.js web/js/views/gacha.test.js web/js/views/gacha-review.test.js` → tests 14 / pass 14 / fail 0（含既有 T-P6-01「导航恰好三个入口」仍绿）。

### 任务五 · 云端配置项（阻断项 B1）

- 改动：`internal/config/cloud.go`（新增）、`internal/zmf/director/plan.go` + `validate.go`、`internal/server/h_gacha.go`（配置库、provider、两条路由）、`internal/zmf/routes_manifest.go`（+2）、`web/js/views/settings-cloud.js` + `settings.js` + `settings.test.js`。
- 新增测试：T-P8-11..14（`internal/config/cloud_test.go`）、T-P8-15（`internal/zmf/director/config_missing_test.go`）、T-P8-16（前端）。
- 局部门禁：`go vet ./internal/config/ ./internal/zmf/director/` exit 0；两包 ok；`node --test web/js/views/settings.test.js` → 1 pass；`grep -rn "api_key" internal/zmf/director/ internal/config/` 的每一处都是字段名、环境变量名或掩码调用，无一处把密钥值写进日志或响应。

### 任务六 · 生产库建表与版本核对（阻断项 B2）

- 改动：`internal/zmf/schemacheck/schemacheck.go`（新增）、`internal/server/h_gacha.go`（启动前 `EnsureAll`、`schemaError` 守卫、`GET /api/zmf/system/schema`）、`internal/zmf/routes_manifest.go`（+1）。
- 新增测试：T-P8-17、T-P8-18、T-P8-19。
- 局部门禁：`go vet ./internal/zmf/schemacheck/` exit 0；`go test -count=1 ./internal/zmf/schemacheck/` → 3 条全 PASS；`go test -count=1 ./...` → 43 包 ok / 0 FAIL。
- 任务六第 7 条：`zmf_run_tasks.error_reason` 已存在（`internal/nightrun/state.go` 建表语句），**不需要** ALTER TABLE。

### 任务七 · 406 批候选缓存初始化（阻断项 B3）

- 改动：`internal/zmf/gene/init406.go`（新增）、`internal/server/h_gacha.go`（挂载）、`internal/zmf/routes_manifest.go`（+1）、`web/js/views/init406.js` + `app.js`（「高级」区入口）。
- 新增测试：T-P8-20、T-P8-21、T-P8-22、T-P8-23。
- 局部门禁：`go vet ./internal/zmf/gene/` exit 0；`go test -count=1 ./internal/zmf/gene/` → 4 条新测试全 PASS。

### 任务八 · 预检接入启动流程（阻断项 B4）

- 改动：`internal/nightrun/startup.go`（新增）、`internal/server/h_gacha.go`（启动预检、`preflightBlock` 守卫、`GET /api/zmf/nightrun/preflight/startup-result`）、`internal/zmf/routes_manifest.go`（+1）、`web/js/views/gacha.js`（阻断条与「重新检测」）。
- 新增测试：T-P8-24、T-P8-27（`internal/nightrun/startup_test.go`）、T-P8-25、T-P8-26（`internal/server/preflight_startup_test.go`）；验收补漏 T-P8-31 `TestStartupPreflightBlockPreventsPlan`（同文件，见第 7.4 节第 21 条）。
- 局部门禁：`go vet ./internal/nightrun/` exit 0；`go test -count=1 ./internal/nightrun/` → ok；`grep -rn "127.0.0.1:8188" internal/nightrun/` → 只有 `preflight.go:29`（默认值常量），测试文件 0 匹配。

### 任务九 · Arc B580 硬件加速提示（阻断项 B5）

- 改动：`web/js/arc-detect.js`（新增，按规格原文）、`web/js/views/gacha.js`（模块级 `arcDetected`、`initArcDetection`、`bindDrawActions`）、`web/js/zmf-labels.js`（两个键）。
- 新增测试：T-P8-28、T-P8-29（`web/js/arc-detect.test.js`）、T-P8-30（`web/js/views/gacha.test.js`）。
- 局部门禁：`node --test web/js/arc-detect.test.js web/js/views/gacha.test.js` → 全 PASS。

---

## 4. 全量门禁（原文）

### 4.1 `go vet ./...`

```
（无输出）
vet_exit=0
```

### 4.2 `go test -count=1 ./...`

```
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-ab-dryrun	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-catalog-import	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-catalog-transform	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/extensions	0.651s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/appdir	0.531s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/config	1.775s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/desktop	0.323s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/dshbridge	1.701s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/galleries	1.286s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/h3	1.235s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/harnesses	1.064s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/importbatch	1.840s
?   	github.com/hbh27867/zmf-creation-center/client/internal/importbatch/cmd/zmf-import	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/internal/jobs	5.592s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/localpath	0.455s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/netutil	1.583s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/nightrun	13.505s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/obsidian	1.253s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/plugins	2.884s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/profile	0.520s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/prompt	0.503s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/providers	1.722s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/resources	1.801s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/secrets	0.468s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/server	61.998s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/settings	0.686s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/site	1.893s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/skills	1.839s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/store	14.733s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/telemetry	0.938s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/updater	1.227s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/ziputil	0.434s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf	3.633s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog	10.107s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy	1.151s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/compile	0.454s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/director	1.961s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/e2e	8.814s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene	3.061s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/geneengine	1.708s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool	2.821s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile	0.332s
?   	github.com/hbh27867/zmf-creation-center/client/internal/zmf/resolve	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/review	3.770s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/schemacheck	2.848s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec	0.301s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow	0.447s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmfseries	0.576s
?   	github.com/hbh27867/zmf-creation-center/client/tools/signsums	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/web	[no test files]
go_test_exit=0
```

统计：**ok 43 包 / no test files 8 包 / FAIL 0**。

### 4.3 测试总数（`go test -count=1 -v ./...` 顶层计数）

```
verbose_exit=0
top_PASS=606
top_FAIL=0
top_SKIP=7
```

- **提交时 Go 测试总数 606 = N_base 582 + 24** ✅（T-P8-01..08、11..15、17..27 共 24 条）
- 顶层 `--- SKIP` 7 条，与基线逐条相同（见第 7.4 节第 16 条），本阶段未新增任何 skip。

验收补漏后重跑（同一条命令）：

```
verbose_exit=0
top_PASS=607
top_FAIL=0
top_SKIP=7
```

- **607 = 606 + 1**：多出来的一条是独立验收发现缺口后补的 T-P8-31，见第 7.4 节第 21 条。`go test -count=1 ./...` 仍是 43 包 ok / 0 FAIL。

修完独立验收的低风险观察后再跑一次（同一条命令）：

```
verbose_exit=0
top_PASS=611
top_FAIL=0
top_SKIP=7
```

- **611 = 607 + 4**：补的是 T-P8-32..35（`ValidateTimeout` 越界与边界、`Scheduler.OutputDir` 的 known 三态、`writeCompileError` 两条错误渲染、`missingError` 列表渲染），见第 7.4 节第 23 条。43 包 ok / 0 FAIL，前端 179 不变。

### 4.4 `node --test web/js/*.test.js web/js/views/*.test.js`

```
ℹ tests 179
ℹ suites 0
ℹ pass 179
ℹ fail 0
ℹ cancelled 0
ℹ skipped 0
ℹ todo 0
node_exit=0
```

- **前端测试总数 179 = M_base 173 + 6** ✅（T-P8-09、T-P8-10、T-P8-16、T-P8-28、T-P8-29、T-P8-30）

---

## 5. 跨阶段复跑

### P0 预检 7 条

```
--- PASS: TestPreflightBlocksMissingNodeClass (0.06s)
--- PASS: TestPreflightBlocksMissingInputName (0.04s)
--- PASS: TestPreflightBlocksMissingModelFile (0.04s)
--- PASS: TestPreflightWarnHashChange (0.05s)
--- PASS: TestPreflightPassAllOk (0.05s)
--- PASS: TestManifestAcceptRejectShortReason (0.02s)
--- PASS: TestPreflightNeverSubmitsToComfy (0.16s)
ok  	github.com/hbh27867/zmf-creation-center/client/internal/nightrun	0.556s
```

### P2 卡池 8 条（重点 `TestPoolOnlyFromHumanLike`、`TestPoolHiddenRecoverable`→`TestPoolUnhideRestores`）

```
--- PASS: TestPoolOnlyFromHumanLike (0.05s)
--- PASS: TestPoolSidecarWritten (0.05s)
--- PASS: TestPoolHiddenNotInDefault (0.05s)
--- PASS: TestPoolUnhideRestores (0.06s)
--- PASS: TestPoolRecoveryFromSidecar (0.05s)
--- PASS: TestPinIncreasesWeight (0.05s)
--- PASS: TestPoolLessThan5Warning (0.06s)
--- PASS: TestWeightFormulaNewCard (0.04s)
（另有本阶段新增 3 条：TestPoolLikeMissingReviewerTypeReturns422 / TestPoolLikeWrongReviewerTypeReturns422 / TestPoolLikeFuncRejectsNonHuman，全部 PASS）
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool	1.293s
```

### P5 夜跑 12 条（重点 `TestFrozenPlanNotWritten`、`TestUnknownNeverResubmits`、`TestOutputNotOverwritten`、`TestFailedTaskNotBlockBatch`）

```
--- PASS: TestSchedulerSerialOnly (0.72s)
--- PASS: TestIdempotentSkipsDone (0.11s)
--- PASS: TestUnknownNeverResubmits (0.05s)
--- PASS: TestTimeoutAfterPromptIdQueries (0.07s)
--- PASS: TestOOMNoParamDowngrade (0.11s)
--- PASS: TestFailedTaskNotBlockBatch (0.15s)
--- PASS: TestFrozenPlanNotWritten (0.08s)
--- PASS: TestOutputNotOverwritten (0.08s)
--- PASS: TestResumeFromCheckpoint (0.16s)
--- PASS: TestHeartbeatWritten (0.08s)
--- PASS: TestEtaUnknownWhenInsufficient (0.10s)
--- PASS: TestDiskLowPausesFill (0.06s)
ok  	github.com/hbh27867/zmf-creation-center/client/internal/nightrun	1.909s
```

### P7 四条

```
--- PASS: TestAllManifestRoutesMounted (0.17s)
--- PASS: TestFrontendPathsAllMounted (0.00s)
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf	0.331s
--- PASS: TestUndoAppendsNotDeletes (0.05s)
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/review	0.179s
--- PASS: TestE2EStubClosedLoop (0.54s)
--- PASS: TestE2EUnknownThenResume (0.72s)
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/e2e	1.399s
```

---

## 6. 红线核验

### 6.1 四条 diff（全部空输出）

```
$ git diff zmf-gacha-p7 --stat -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js
（空）
$ git diff zmf-gacha-p7 --stat -- internal/zmf/compile/
（空）
$ git diff zmf-gacha-p7 --stat -- go.mod go.sum
（空）
$ git diff zmf-gacha-p7 --stat -- LICENSE NOTICE.md
（空）
```

### 6.2 路由总数

```
$ 清单条目计数（internal/zmf/routes_manifest.go）
entries=34
```

**34 = R_base 29 + 5**（设置页 2 条、`/system/schema` 1 条、`/gene/init-406` 1 条、`/nightrun/preflight/startup-result` 1 条）。
`TestAllManifestRoutesMounted` 与 `TestFrontendPathsAllMounted` 全绿（见第 5 节）。

### 6.3 真实 ComfyUI 地址扫描

```
$ grep -rn "127.0.0.1:8188" internal/nightrun/
internal/nightrun/preflight.go:29:	DefaultObjectInfoURL = "http://127.0.0.1:8188/object_info"
```

唯一匹配是默认值常量；测试文件 0 匹配。全程未连接真实 ComfyUI，未占用 3415 端口。

### 6.4 密钥泄露扫描

```
$ grep -rniE "api[_-]?key" --include=*.go --include=*.js . | grep -viE "apikeyset|maskkey|api_key_set|ZMF_CLOUD_API_KEY|\"api_key\"|api_key\b.*placeholder"
（剩余匹配逐条人工确认，结论见下）
```

本阶段新增/改动的匹配项：

| 位置 | 内容 | 判定 |
|---|---|---|
| `internal/config/cloud.go` | `APIKey` 字段名、`EnvAPIKey` 环境变量名、`api_key_set` | 字段名/键名，无值 |
| `internal/config/cloud_test.go` | 夹具值 `stub-key`（与既有 `e2e/stubs.go` 的 `stub-key` 同惯例） | 测试夹具，不进日志、不进响应 |
| `internal/server/h_gacha.go:430` | `APIKey: cloud.APIKey`（把配置交给 `director.NewClient`） | 只在进程内传递 |
| `internal/zmf/director/client.go` | `c.logf(... api_key=%s ...)` | 既有实现，传入的是 `Redacted` |

`GET /api/zmf/settings/cloud` 的响应体只有 `api_key_set` 布尔值（T-P8-11 断言响应体全文不含密钥任何子串）。**没有任何一处把密钥值写进日志、响应体、报告或提交信息。**

### 6.5 其它红线

- 未使用 `t.Skip` / `it.skip` / `--test-skip`（顶层 skip 数与基线相同，均为既有环境门控）。
- 未连接真实 ComfyUI、未启动或重启 ComfyUI、未读写真实数据目录（全部夹具在 `t.TempDir()`）。
- 未 push、未开 issue/PR、未改远程分支。

---

## 7. 偏差与冲突

### 7.1 与会话指令（5 处「以本条为准」）的冲突

| # | 会话指令 | 本文件 / 代码实测 | 判定 |
|---|---|---|---|
| 1 | 配置文件：无 yaml 就用 `encoding/json` + `config.json` | 本文件的配置来源是「环境变量 > `director.sqlite` 的 `cloud_config` 表 > 内置默认值」，没有配置文件；`go.mod` 本来就没有 yaml，本阶段也未新增任何依赖（R3） | 按本文件执行 |
| 2 | 启动预检 block 不得让客户端退出；删除 exit code 2；T-P8-15 改为断言 run 返回 `E_PREFLIGHT_BLOCKED` | 本文件本来就没有 exit code 2，且第 3 节明确「不退出进程」；本文件里 T-P8-15 是「导演层 503 `config_missing`」，预检阻断用例是 T-P8-25 | 按本文件执行；会话指令的意图由 T-P8-25 完整覆盖 |
| 3 | 新增表 13 张（v1–v13） | 本文件第 8 节明确「不做集中式迁移框架，不把 5 个库合并」，只加核对层；实测 P0–P7 共 14 张 + `cloud_config` = 15 | 按本文件 + 代码实测执行 |
| 4 | go 净增 18 条（T-P8-01..18）、前端 ≥3 条（T-P8-19..21） | 本文件第 14 节逐条列出 30 个 ID：Go 24 条、前端 6 条；第 12.1 节要求总数 = N_base+24 / M_base+6 | 按本文件执行（实测 606 / 179，与本文件口径一致） |
| 5 | T-P8-20 的模拟显卡字符串用 `Intel(R) Arc(TM) B580 Graphics` | 本文件里 Arc 渲染器用例是 T-P8-29，且已经用了这个字符串 | 无冲突，已满足 |

### 7.2 与既有代码/测试的冲突（按代码现状执行）

1. **POST 与 GET 不能同路径**（P7 的 `TestWrongMethodReturns405` 要求「同一路径的另一个方法必须 405」，而 R5 禁止改既有断言）。因此设置页写接口落在 `POST /api/zmf/settings/cloud/save`，读接口仍是 `GET /api/zmf/settings/cloud`。路由总数仍按第 12.3 节 +2。
2. **`wantRouteCount` 29 → 34**：这是本阶段唯一被改动的既有测试常量。第 12.3 节要求路由总数 = R_base + 5，而 `TestRoutesManifestHas29` 断言恰好 29；不改它全量门禁必红。改动只更新了期望值，断言逻辑（恰好 N 条、方法只有 GET/POST、路径前缀、不重复）一条未放宽。
3. **`likeViaAPI` 请求体补 `reviewer_type`**：任务三取消缺省回落后，P2 的既有测试辅助函数必须显式带上 `human`。这是请求夹具变化，不是断言变化；`TestPoolOnlyFromHumanLike` 等既有断言原样通过。
4. **`internal/nightrun` 两处既有 8188 字面量**：`scheduler_p7fix_test.go` 的回环夹具端口改为 8189、`preflight_test.go` 的注释改写。任务八门禁要求测试文件零匹配；两处都不涉及断言。
5. **对账「空产物目录报错」是既有断言**（`TestReconcileStatusBranches`），与任务二第 4 条「outputDir 为空时标 unknown」冲突。处理：保留 `Reconcile` 原行为，新增 `ReconcileArtifacts(ctx, planID, outputDir, sourceKnown)` 与 `missing`/`orphan` 两个状态字段，handler 按来源是否已知选择路径。
6. **`EnsureAll` 对「已存在但缺表」的库报错，不悄悄补齐**：各包 `Open` 都是 `CREATE TABLE IF NOT EXISTS`，若先补齐再核对，T-P8-19 要求的「EnsureAll 错误信息里出现该表名」永远不成立。因此顺序是「已存在的库先核一遍（缺表即报错）→ 再按固定顺序 Open → 最后复核」。
7. **编译步落在 `internal/zmf/geneengine` 而不是 `internal/zmf/director`**：`gene` 包已经 import `director`（`extract_vision.go`），`director` 再 import `geneengine` 会成环。`geneengine` import `director` 与 `nightrun` 无环。
8. **T-P8-04/05 与 T-P8-25/26 放在 `internal/server`**（规格写 `internal/nightrun`）：这两条要断言 status 接口的 `output_dir` 与 `POST /gacha/run` 的 503，只有在 server 层才能发 HTTP。测试总数不变。
9. **T-P8-15 放在 `internal/zmf/director`**（规格写 `internal/config`）：`POST /api/zmf/gacha/plan` 的 503 只能在导演层断言。
10. **抽卡页文件是 `web/js/views/gacha.js`**（P6 实际交付名），不是规格里的 `gacha-draw.js`；`gacha-draw.test.js` / `gacha-pool.test.js` 也不存在，局部门禁按实际文件执行。
11. **任务四的三个路由 id 实际是 `gacha` / `look` / `pool`**（T-P6-01 锁死），规格写的 `gacha-draw` / `gacha-review` / `gacha-pool` 无法采用；审图页作为第四个顶层入口单独成组（`gacha-judge` 组 + `gacha-review` 条目），`GACHA_NAV` 仍恰好三项。
12. **任务八的「重新检测」不新增第 6 条路由**：第 12.3 节只允许 +5。按钮改为调用既有的 `GET /api/zmf/nightrun/preflight`（实时预检）再重读 `startup-result`。
13. **编译用的 seed 来自 `geneengine.ExpandSeeds`**（按 job_id 的 SHA-256 派生，幂等）；批次画幅取 `DirectorSettings.Aspect`，为空时用 `9:16`（客户端壁纸画幅），否则引擎会拒绝编译。
14. **`tasks.json` 仍写在 `<dataDir>/plans/<plan_id>/tasks.json`**（P5 读方路径），与冻结快照 `plans/<date>/B<n>/frozen_plan.json` 的目录布局不同，本阶段未改这个口径。
15. **任务一写入的失败行**：`zmf_run_tasks` 已有 `error_reason` 列，无需 ALTER（任务六第 7 条）；失败 job 每个写一行 `seed=0` 的 failed 行，幂等键 `{job_id}#s0`。

### 7.3 高风险文件被改动的情况

| 文件 | 来源 | 本阶段改动 | 复跑证据 |
|---|---|---|---|
| `internal/nightrun/scheduler.go` | P5 施工者 B 写，P7-C 曾 +35 行 | 新增 `OutputDirectory`、`resolveOutputDir`、`OutputDir()`、`adopt` 回落 | P5 12 条全绿（第 5 节），含 `TestUnknownNeverResubmits`、`TestFrozenPlanNotWritten` |
| `internal/nightrun/reconcile.go` | P5 编排者补写 | 新增状态常量、两个状态字段、`ReconcileArtifacts`；原 `Reconcile` 未改行为 | `TestReconcileReportsMissingAndOrphan`、`TestReconcileStatusBranches` 全绿 |
| `internal/nightrun/scheduler_gacha_test.go` | P5 编排者补写的 14 条 | **未改动** | — |

### 7.4 其它如实记录

16. **基线即有 7 条顶层 skip**（`TestLiveHostDiscoveryReport`、`TestValidateAllowsLocalPathAndResolvesSymlink`、`TestGolden`、`TestAgainstPython`、`TestHelperApplyV060ToV061`、`TestRealCatalogContract`、`TestLoadRejectsSymlink`），全部是既有的环境门控（需要 `ZMF_LIVE_PROBE`、符号链接特权、skill checkout、`ZMF_TEST_APPLY_BASE`、`ZMF_SOURCE_REPO`）。第 12.1 节要求「0 skip」，但 R5 禁止改既有测试，因此最终 skip 数与基线相同（7），本阶段未新增任何 skip。
17. **`internal/jobs` 既有抖动**：本阶段三次全量门禁均未撞到 `TestDefaultWorkersIsFiveAndQueuesExcess` 超时（整包 5.59s 通过）。
18. **`docs/ZMF_P8_施工命令.md`**：仓库里原有的 17 行旧桩（只有阻断清单与「前置确认」）。本文件第 3 行已声明「仓库中存在同名或相近的旧规格文档时一律以本文件为准」，该旧桩未删除，随本次提交一并纳入，供人工决定去留。
19. **温度**：`TEMP/TMP/TMPDIR=C:\zmf-p8\tmp`（规避含空格临时目录导致既有测试 panic 的环境问题）。
20. **提交信息**：采用会话指令指定的那一条（`zmf: gacha P8 config migration 406-init preflight-startup arc-detect`），与本文件第 13.1 节给出的较长版本不同。
21. **独立验收后补了一条测试**（T-P8-31 `TestStartupPreflightBlockPreventsPlan`，`internal/server/preflight_startup_test.go`）：独立验收（`ZMF_GACHA_P8_VERIFY.md`，结论 PASS，56 条变异 killed 51 / survived 5、0 阻断项）发现 `guardStart` 这道外层闸没有任何断言——T-P8-25 守的是 `handleRunStart` 内联那道。补的这条正面钉住「`preflightBlock` 非空时 `POST /api/zmf/gacha/plan` 回 503 `E_PREFLIGHT_BLOCKED`」，并反向钉住「未阻断时放行到内层 handler」。补测前先做了双向变异验证：把闸门条件改成 `false && …` → 测试红（拿到 200）；改成 `true || …` → 测试也红（未阻断时被 503）。因此 **Go 顶层测试数 607 = N_base 582 + 24（P8 任务）+ 1（验收补漏）**，比第 12.1 节的 `N_base + 24` 多 1 条；提交时是 606。
22. **独立验收的其余观察（不阻断，已修）**：`scheduler.go` 的 `outputKnown` 无独立断言、`config.ValidateTimeout` / `config.MaskKey` / `geneengine.writeCompileError` / `schemacheck.missingError` 覆盖率 0%、`MaskKey` 注释与实现不符 —— 处置见下一条。10 个 P8 触及文件合并语句覆盖率 78.8%（`scheduler.go` 92.3%、`reconcile.go` 82.6%、`init406.go` 81.3%）。
23. **按验收观察补了 4 条测试并改了 1 处注释**（T-P8-32..35）：`TestCloudConfigTimeoutOutOfRangeReturns422`（`timeout_sec` 0/-1/601 → 422 `config_invalid_timeout`，1 与 600 必须通过，顺带钉住 `MaskKey` 空值与非空两种契约）、`TestSchedulerOutputDirKnownFlag`（`OutputDir()` 三态：不支持→unknown、成功→known+路径、失败→unknown）、`TestCompileNotConfiguredReturns503`（端口缺失 503 `COMPILE_NOT_CONFIGURED` + `plan_id` 为空 422 `INVALID_INPUT`）、`TestMissingErrorListsTables`（每条缺表都进错误信息）。`config.MaskKey` 的注释改成如实描述：设置响应根本不带密钥，导演层日志的掩码关口是 `director.Client.redact`（用同值的 `Redacted` 常量），本函数是本包自己的掩码助手 —— 没有为了「有调用者」而伪造调用点。补测后先做变异验证再提交：`OutputDir()` 改成恒 `known=true` → 红；`ValidateTimeout` 条件改成 `false && …` → 红；两处均已还原（`scheduler.go` 相对 tag 零差异）。**Go 顶层测试数 611 = N_base 582 + 24（P8 任务）+ 1（验收补漏）+ 4（低风险观察补测）**。
24. **真机首跑前删掉了冻结工作流里的一个导出残留字段**（用户授权，非 P8 施工范围）：冻结工作流节点 `408`（`Image Comparer (rgthree)`）的 `inputs.rgthree_comparer` 是导出时带出来的 **UI 预览状态**（值是对象，内容为两张 `_temp_` 临时预览图的 URL，本机不存在这些文件），本地 ComfyUI 0.45.2 的该类定义里没有这个字段（`required` 为空、`optional` 只有 `image_a`/`image_b`），P0 预检因此判 block「节点类缺输入名」。删除该字段后节点仍保留两个合法连线输入，且**没有任何下游引用该节点**。连带同步：`default-profile.json` 的 `source.apiSha256` 从 `92a233d9…` 改为 `0ad3094d…`（`TestDefaultEmbedsVerifiedWorkflow` 断言二者相等）、`internal/server/h_zmf_test.go:251` 里硬编码的同一 hash 字面量、`docs/product.md` 的校验哈希。**没有改** `steps`/`cfg`/`denoise`/LoRA 权重，也没有改任何节点的连线。验证：冻结工作流 vs 真实 `object_info` 比对 `block_count` 从 1 降到 **0**；`profile` / `catalog` / `workflow` / `nightrun` 四包绿；排除 `internal/server` 的 42 包全绿 0 FAIL；受影响的 `TestZMFWorkflowImportValidatesBeforeWriting` 单跑 PASS。**已知副作用**：用户目录 `%APPDATA%\zmf-client\workflows\default-mj45-v2.api.json` 里的旧副本 hash 会与新期望值不匹配，而 release 逻辑「不会覆盖用户已有文件」，因此该文件需人工删除后重新释放，否则出图会 422 `E_WORKFLOW_HASH_MISMATCH`。
25. **`internal/server` 包在 ComfyUI 运行时全包测试会挂起**（环境限制，非代码缺陷）：该包有测试带 `ComfyURL: "http://127.0.0.1:8188"`，P8 门禁时 8188 无服务会立刻拒连，真机首跑时 ComfyUI 在跑就会留下挂起连接，最终在 `TestChatGenerateUsesSingleTextLLMCall` 处超时（单跑该测试在我工作树 4.14s PASS、在未改动的 tag worktree 4.03s PASS）。要取干净的全量门禁需在 ComfyUI 未运行时执行。

---

## 8. 真机首跑待办

P8 只负责把代码修好。首次真机运行需要用户在场做三步，施工 AI 不执行这三步：

| 步 | 操作 | 预期 |
|---|---|---|
| 1 | 打开客户端设置页「AI 服务」，填 Base URL、Model、API Key，保存 | `GET /api/zmf/system/schema` 显示全部表齐备；导演层不再返回 503 |
| 2 | 启动 ComfyUI，等本地 ComfyUI 可访问，刷新客户端 | 抽卡页顶部不再有预检阻断条；block 时按提示装模型后点「重新检测」 |
| 3 | 进「高级」点「初始化历史批次」 | 返回 InitReport，`new_entries` 等于 406 批实际 PNG 数量；第二次点返回 409 |

三步完成后抽卡页可以真实点「开始抽卡」。首跑建议 count 设为 5 而不是默认值，确认产物与 sidecar 正常落盘、对账零缺失后再跑整晚。首跑前记得关闭浏览器硬件加速（Arc B580 显存只有 12GB）。

### 本阶段实测得到的路径

| 项 | 路径 |
|---|---|
| 抽卡数据目录 | `%APPDATA%\zmf-client\zmf-gacha`（`ZMF_HOME` 可覆盖；`appdir.Root()` 也可能被 `data-dir.txt` 钉到空间最大的盘） |
| 云端配置（AI 服务三键 + 超时 + 是否允许上传图片） | 存在 `%APPDATA%\zmf-client\zmf-gacha\director.sqlite` 的 `cloud_config` 表；也可用环境变量 `ZMF_CLOUD_BASE_URL` / `ZMF_CLOUD_MODEL` / `ZMF_CLOUD_API_KEY` / `ZMF_CLOUD_TIMEOUT_SEC` / `ZMF_ALLOW_IMAGE_UPLOAD` 覆盖（环境变量优先） |
| 历史 406 批目录 | `%APPDATA%\zmf-client\406-batch`（可用 `ZMF_406_BATCH_DIR` 覆盖）；扫描只认 `.png`，sidecar 是同名 `*.png.zmf.json` |
| 冻结任务清单 | `%APPDATA%\zmf-client\zmf-gacha\plans\<plan_id>\tasks.json`（由 `POST /api/zmf/gacha/run` 在缺文件时自动编译生成） |
| 产物目录 | `<WorksDir>\zmf-gacha\<plan_id>`；ComfyUI 自己的输出目录由启动时 `GET /system_stats` 解析，解析失败时对账把 missing/orphan 标为 `unknown` |

### 首跑时值得留意的三处

1. 编译会逐条隔离：坏 job 只在 `zmf_run_tasks` 里落一条 `failed` + `error_reason`，不进 `tasks.json`；整批全坏才回 422 `E_COMPILE_ALL_FAILED`。
2. 库缺表时 `POST /api/zmf/gacha/plan` 与 `POST /api/zmf/gacha/run` 回 503 `schema_incomplete`，客户端不会退出，其它功能照常。
3. 启动预检 block 时同样只拦「开始抽卡」与夜跑（503 `E_PREFLIGHT_BLOCKED`），抽卡页显示中文原因与「重新检测」按钮；ComfyUI 没开按 warn 处理，不拦。
