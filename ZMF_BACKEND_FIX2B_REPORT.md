# ZMF 后端 FIX2B 核对与最小修正报告

- 仓库：`zmf-main`，分支 `client-v2.1-review`
- 基线 HEAD：tag `zmf-ui-wired`（`737e04b`），工作树干净
- 改动范围红线：仅 `internal/` 与 `*_test.go`；未改 `web/`、`zmf-data.js`、ledger；未出图；未 push；未触碰 3415 端口开发服务
- 接口契约权威：`ZMF_BACKEND_FIX2_REPORT.md`

---

## 一、reviewer_type 实际值

### 核对结果

写入侧（POST `/api/zmf/series/{id}/review` 落 `zmf_review_history`）实际字面值为 **`human_request`**：

- `internal/zmfseries/review.go:163` —— 保存判定历史：`ReviewerType: "human_request"`
- `internal/zmfseries/review.go:228` —— 撤销判定历史：`ReviewerType: "human_request"`

读取侧（PlanSummary 人工判定 EXISTS 过滤）：

- `internal/store/v2_nightrun_repository.go:1405`
  ```sql
  EXISTS(SELECT 1 FROM zmf_review_history h WHERE h.candidate_id=c.candidate_id AND h.reviewer_type='human_request') AS human
  ```

两边字面值一致（`human_request`）。

补充说明：`internal/store/v2_integrity.go:38` 另有常量 `ZMFReviewerTypeHuman = "human"`，但它写入的是 run/image 元数据口径，**不写** `zmf_review_history`；PlanSummary 的 `human` 子查询只查 `zmf_review_history`，因此不影响本项核对。

### 是否改动

**未改动。** 读取侧过滤值与写入侧一致，无需以写入侧为准回改。

### 新测试

- `TestNightRunPlanSummaryReviewViaRealEndpointSelectedCounts`（`internal/server/h_zmf_v2_endpoints_test.go`）
  - 走真实审图接口 `POST /api/zmf/series/{id}/review` 写入一条 `selected` 判定，再调 `GET /api/zmf/nightrun/plans/{id}/summary`，断言 `reviewed=1`、`selected=1`、`backup=0`、`rejected=0`；未直接插 review_history fixture。

---

## 二、generated 口径

### generated SQL（改动前 → 改动后）

改动前（两档都数，初稿 `moss_base` 与精修 `krea2_refine` 各计一张）：

```sql
SELECT COUNT(DISTINCT im.image_id)
FROM zmf_v2_night_image im JOIN zmf_v2_night_item i ON i.item_id=im.item_id WHERE i.plan_id=?
```

改动后（只数精修 `krea2_refine`，每组初稿+精修算 1 组）：

- `internal/store/v2_nightrun_repository.go:1398-1400`
  ```sql
  SELECT COUNT(DISTINCT im.image_id)
  FROM zmf_v2_night_image im JOIN zmf_v2_night_item i ON i.item_id=im.item_id
  WHERE i.plan_id=? AND im.pass_name='krea2_refine'
  ```

### 是否改动

**已改动。** 口径：`generated` 等于计划组数（每组初稿+精修算 1），等价于只数 `pass_name='krea2_refine'` 的图片；原实现两档都数，已收敛为只数 `krea2_refine`。

### 新测试

- `TestNightRunPlanSummaryGeneratedCountsRefineOnly`（`internal/store/v2_nightrun_repository_test.go`）
  - 一个计划 3 组、6 张图（每组 1 张 `moss_base` + 1 张 `krea2_refine`），断言 `generated=3`。

### reviewed 口径核对（仅取证，未改动）

reviewed SQL（`internal/store/v2_nightrun_repository.go:1404-1410`）：

```sql
SELECT c.verdict, c.reject_reasons_json,
     EXISTS(SELECT 1 FROM zmf_review_history h WHERE h.candidate_id=c.candidate_id AND h.reviewer_type='human_request') AS human,
     EXISTS(SELECT 1 FROM zmf_evidence e WHERE e.image_id=c.image_id AND e.pass='krea2_refine') AS refine
FROM zmf_slot_candidate c
JOIN zmf_shot_slot k ON k.slot_id=c.slot_id
JOIN zmf_v2_night_item i ON i.series_id=k.series_id AND i.slot_id=k.slot_id
WHERE i.plan_id=?
```

计数逻辑（`internal/store/v2_nightrun_repository.go:1422-1433`）：

1. `human=0` 或 `refine=0` 的候选直接跳过，不计入任何口径；
2. 通过过滤后先 `out.Reviewed++`（`:1425`），再按 verdict 分桶；
3. `switch verdict` 只对 `selected` / `backup` / `rejected` 递增对应桶（`:1427-1432`）；`null`（暂不归类）落入 default 分支，**不进任何判定桶**。

结论：**`reviewed = selected + backup + rejected + 暂不归类(null)`；暂不归类计入 `reviewed`，但不计入 selected/backup/rejected 任一桶。**

与写入侧契约一致性：审图接口允许 `verdict=null` 并要求 `null_note`（`internal/zmfseries/service.go` 中 null 判定分支），`null` 是显式人工判定结果；`reviewed` 语义为“已人工判定过的候选数”，把 `null` 计入分母与写入侧一致。**本项不改动。**

---

## 三、配额覆盖是否被读取

### 「明晚跑什么」GET 接口与配额计算函数

- 路由：`GET /api/zmf/series/{id}/quota` —— `internal/server/h_zmfseries.go:36`
- 处理器：`(*SeriesAPI).seriesQuota` —— `internal/server/h_zmfseries.go:272-278`
- 配额计算函数：`(*Service).ComputeQuotaPlan` —— `internal/zmfseries/quota.go:285`

写入侧（PATCH `/api/zmf/quota/{series_id}/slots/{slot_no}`）：

- `internal/server/h_zmf_quota.go:74` —— kv key 现复用共享构造器 `zmfseries.SlotQuotaOverrideKey(seriesID, slotNo)`
- key 拼法：`zmf_slot_quota:{series_id}:{slot_no}` —— `internal/zmfseries/quota.go:125-127`

### 核对结果与改动

改动前：`ComputeQuotaPlan` 只按 S1–S6 决策计算每格 `requested_quota`，**不读** kv 覆盖值；PATCH 写入的 `zmf_slot_quota:{series}:{slot}` 在 GET 配额计划里被忽略。

改动后（读取侧补齐，写入侧不变）：

- 共享 key 构造器：`internal/zmfseries/quota.go:122-127`
- 可选持久化边界 `QuotaOverrideSource`：`internal/zmfseries/quota.go:130-134`
- 覆盖读取与落标：`internal/zmfseries/quota.go:364-373` —— 读到覆盖值后，该格 `requested_quota` 用覆盖值，`override=true`、`override_reason` 取写入原因，`need` 带覆盖值；后续 70/30 预算封顶循环按新 `requested_quota` 重算 `quota` 与 `total_quota`
- 仓储实现：`(*SeriesRepository).SlotQuotaOverride` —— `internal/store/v2_review_repository.go:18-34`，经 `r.db.GetKV` 读同一 key；key 不存在按 `found=false` 处理，不报错
- 响应字段：`QuotaItem` 新增 `override` / `override_reason` / `need` —— `internal/zmfseries/quota.go:146-150`
- PATCH 写入侧改用同一 key 构造器，保证两边拼法一致：`internal/server/h_zmf_quota.go:74`

未实现该可选接口的仓储（如内存测试仓储）自动回退到 S1–S6 计算，行为不变。

### 新测试

- `TestQuotaSlotPatchOverrideIsReadByQuotaPlan`（`internal/server/h_zmf_v2_endpoints_test.go`）
  - `PATCH need=4`（带 reason）后 `GET /api/zmf/series/{id}/quota`：slot 1 `need=4`、`override=true`、`override_reason` 非空、`quota=4`；slot 2 `override=false`、`need=0`、`quota=5`（基准不变）；总数重算为 `total_quota=74`（14 格 × 5 + 覆盖格 4）。

---

## 四、门禁结果

- `go vet ./...`：通过，无告警
- `go test -count=1 ./...`：**34 个包全部 ok**（含 `internal/server`、`internal/store`、`internal/zmfseries`）
- `node --test web/js/*.test.js web/js/views/*.test.js`：**154 pass / 0 fail**（前端未改动）
- 未使用 `test.skip`，未新增依赖

### 本次改动文件

- `internal/store/v2_nightrun_repository.go`（generated 口径）
- `internal/zmfseries/quota.go`（覆盖读取、key 构造器、响应字段）
- `internal/store/v2_review_repository.go`（覆盖读取仓储实现）
- `internal/server/h_zmf_quota.go`（PATCH 复用共享 key）
- `internal/store/v2_nightrun_repository_test.go`（generated 测试）
- `internal/server/h_zmf_v2_endpoints_test.go`（review 真实接口测试、配额覆盖读取测试）

---

## 五、用当前 HEAD 重启 3415 开发服务（PowerShell，仅命令，未执行）

> 仓库目录：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main`
> go 绝对路径：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe`

```powershell
Set-Location "C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main"

# 1. 找出占用 3415 端口的进程 PID（只查，不杀）
$pid3415 = (Get-NetTCPConnection -LocalPort 3415 -State Listen -ErrorAction SilentlyContinue).OwningProcess

# 2. 停止旧开发服务进程（确认 PID 属于本仓库 go run 进程后再执行）
if ($pid3415) { Stop-Process -Id $pid3415 -Force }

# 3. 用当前 HEAD 重新启动 3415 开发服务（后台运行）
& "C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe" run ./cmd/zmf web -port 3415
```
