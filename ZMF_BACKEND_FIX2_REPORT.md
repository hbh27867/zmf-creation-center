# ZMF 后端修复报告（第二轮 · FIX2）

- 仓库：`zmf-main`，分支 `client-v2.1-review`，开工 HEAD `648041a`。
- 范围：修好两条既有失败测试；补三个只读/配额后端接口（各 2 条测试）；并入追加的 active-version 启用接口核对与补齐。
- 纪律：未 push、未开 issue、未加 `t.Skip`、未装依赖；用户开发服务（3415 端口，pid 10544）未碰、未占端口、未往其库写；既有 worktree `zmf-wt-w1..w4` 未碰。

## 一、基线定案：两条失败在 `6cb1f51^` 上的原样结果

独立临时 worktree `zmf-wt-fx2-base`，`git worktree add --detach` 检出 `6cb1f51^`（= 父提交 `4646bc` `zmf: client v2.1 review snapshot`，detached HEAD `4646bbc`）。在该 worktree 执行：

```
go test -count=1 ./internal/server/ ./internal/zmf/catalog/
```

退出码 1，两条失败在父提交上即已存在（非 `6cb1f51` 引入）：

| 包 | 测试 | 基线失败输出（原样） |
|---|---|---|
| `internal/server` | `TestV2SeriesH3AndNightRunIntegration` | `v2_integration_test.go: create mock clip failed: 422 {"code":"h3_primary_required","error":"H3 只接受人工主选图片"}`；包 `34.816s FAIL` |
| `internal/zmf/catalog` | `TestSlotAndReasonAssetsMatchContracts` | `assets_test.go:150: reason map has 16 entries`；包 `3.279s FAIL` |

临时 worktree 已 `git worktree remove --force` 摘除并删除；`git worktree list` 复核仅剩 `zmf-wt-w1..w4`（未碰）。

## 二、两条失败各自怎么修（file:line）

### 2.1 `TestV2SeriesH3AndNightRunIntegration`（internal/server）

服务端 `h3_primary_required` 规则一行未动（判定仍在 `internal/zmfseries/review.go:374`）。仅改测试 `internal/server/v2_integration_test.go`：

- `:145` 新增 `passDimensions(keys)` 助手，把一组检查键渲染成全 `pass` 的维度结果。
- `:211` 起：为第二张图补 `InsertRun`，并为两张图分别写 `PutZMFSpecV2` + `PutZMFEvidenceV2`，满足候选/证据外键前置。
- `:230` 起：`register` 闭包经 `POST /api/zmf/series/{id}/slots/{slot}/candidates` 注册候选；`:249` 注册候选 1。
- `:251`：`POST /api/zmf/series/{id}/review` 人工主选候选 1（`triage_pass=true`，5 项 consistency + 5 项 motion 全 pass，`verdict=selected`）。
- `:259`：`POST /api/zmf/series/{id}/assemble` action=select，把候选 1 设为主图。
- `:266`–`:275`：反向断言——候选 2 未人工主选，直接 `POST /api/zmf/h3/clips` 必须 422 且含 `h3_primary_required`。
- `:283`：成功片段请求体补 `confirm: true`。

### 2.2 `TestSlotAndReasonAssetsMatchContracts`（internal/zmf/catalog）

`internal/zmf/catalog/assets_test.go`：

- `:148` 期望词表由 15 词改为 16 词，末尾追加第 16 词 `平台安全风险`。
- `:149` 计数断言由 `15` 改为 `16`（`reason map has %d entries`）。

## 三、淘汰原因词表对照与定案

### 3.1 三份词表并排

| # | 词 | Go 人工表 `spec.HumanRejectionReasons()`（spec.go:798-799） | 测试期望 `assets_test.go:148`（改后） | 前端 `REVIEW_ANNOTATION_REASONS`（v2-review.js:6-9，只读） |
|---:|---|:--:|:--:|:--:|
| 1 | 重复 | ✓ | ✓ | ✓ |
| 2 | 无效风景 | ✓ | ✓ | ✓ |
| 3 | 背景抢主体 | ✓ | ✓ | ✓ |
| 4 | 主体太小 | ✓ | ✓ | ✓ |
| 5 | 主体错误 | ✓ | ✓ | ✓ |
| 6 | 动作错误 | ✓ | ✓ | ✓ |
| 7 | 构图普通 | ✓ | ✓ | ✓ |
| 8 | 色彩失败 | ✓ | ✓ | ✓ |
| 9 | 国风不足 | ✓ | ✓ | ✓ |
| 10 | 风格漂移 | ✓ | ✓ | ✓ |
| 11 | 人物异常 | ✓ | ✓ | ✓ |
| 12 | 材质廉价 | ✓ | ✓ | ✓ |
| 13 | 缺视觉钩子 | ✓ | ✓ | ✓ |
| 14 | 留白不合格 | ✓ | ✓ | ✓ |
| 15 | 分辨率或画质不足 | ✓ | ✓ | ✓ |
| 16 | 平台安全风险 | ✓（spec.go:793,799 追加） | ✓（本轮追加） | ✓ |

同源关系：

- `store.ZMFHumanRejectReasons()`（`internal/store/v2_integrity.go:403-404`）直接返回 `spec.HumanRejectionReasons()`，16 词；`ZMF_REASON_MAP.json` 实测 `reasons` 计数 16，顺序与上表一致。
- 遗留编译器枚举层保持 **15 词**不动：`spec.RejectionReasons()`（`spec.go:796`）与 `store.ZMFRejectReasons()`（`internal/store/zmf.go:331-333`）均不含 `平台安全风险`；`平台安全风险` 是唯一面向人工的第 16 类（spec.go:790-792 注释）。store 测试 `TestZ5SixteenReasonsMatchReasonMap` 继续钉死 JSON=16 且顺序匹配人工表。

### 3.2 ledger 证据（只读对照）

- 载体：源仓 `evidence/acceptance-samples-20261129/`（`README.md`、`manifest-public.json`、`samples-public.csv`）。
- `README.md:16` 明示：「`null` 是最终人工结论，不是淘汰，不得强行归类。ledger 没有结构化 `rejectReason`，不得虚构具体淘汰原因。」
- `samples-public.csv` 表头列为 `plan,id,graph,run_id,pair_id,variant,verdict,verdict_zh,title,seed,width,height,contact_sheet,contact_sheet_url,source_ref,image_filename,image_sha256,completed_at,source_image,source_asset_id,prompt_sha256`——**没有任何 reason / reject_reason 列**；CSV 内 15 个中文原因词、`rejectReason`、`reject_reason`、`reason` 出现次数均为 0。`manifest-public.json` 中「重复」等字样是 prompt 散文子串，不是结构化淘汰标注。
- 结论：ledger 不含结构化淘汰原因，无法按出现频次裁决词表。

### 3.3 以哪份为准、改了什么

- 仓库内部四份契约（Go 人工表、store 人工表、`ZMF_REASON_MAP.json`、前端 `REVIEW_ANNOTATION_REASONS`）一致为 **16 词**；唯一陈旧项是 catalog 测试仍写 15 的期望。按内部一致契约把测试期望对齐为 16。
- 本轮改动：仅 `assets_test.go:148` 期望切片 15→16（追加 `平台安全风险`）、`:149` 计数断言 15→16。未删任何 Go 编译器枚举词，未改 `web/`，未动 `zmf-data.js` 与 ledger 载体。

## 四、新增/核对接口

### 4.1 `GET /api/zmf/catalog/{track}`（只读目录轨）

- 路由：`internal/server/routes.go:115`；处理器：`internal/server/h_zmf_catalog.go:68-107`。
- 口径：复用既有 `ListV3CardsLatest`（`internal/store/catalog_v3.go:216-225`），经 `CatalogActiveVersion()` 单一事实源取当前启用版本；未知轨 404 `unknown_v3_track`（h:70-72）。只读，不写任何状态。
- 有效轨：`subject, style, lamp, layout, scene_family, series_template`。

请求：

```
GET /api/zmf/catalog/subject
```

响应示例：

```json
{
  "items": [
    {
      "card_id": "SUBJ-001", "track": "subject", "status": "production", "origin": "derived",
      "selected_n": 1, "total_n": 3, "payload": {},
      "catalog_map": [], "transform_version": "v3-test"
    }
  ],
  "track": "subject", "total": 1
}
```

测试（`internal/server/h_zmf_v2_endpoints_test.go`）：

- `TestZMFCatalogCardsListSubjectTrackActiveVersion`：启用 `v3-test` 后返回 2 张 subject 卡片，字段齐全、版本精确。
- `TestZMFCatalogCardsUnknownTrack404`：非法轨 `not-a-track` 返回 404 `unknown_v3_track`。

### 4.2 `GET /api/zmf/nightrun/plans/{id}/summary`（计划汇总）

- 路由：`internal/server/h_nightrun.go:37`（`NightRunAPI.Register`）；处理器：`h_nightrun.go:151-166`；聚合：`internal/store/v2_nightrun_repository.go:1396-1469`。
- 口径：`generated` 按该计划去重图片数统计；`reviewed/selected/backup/rejected` 只统计同时满足 `reviewer_type='human_request'`（:1404 EXISTS）与证据 `pass='krea2_refine'`（:1405 EXISTS）的候选，两条过滤在 :1421 判定；`top_reject_reasons` 取前 3 个原因及计数（:1456-1467，按计数降序、词名升序）。计划不存在 404（:152-155 `writeNightRunError`）。

请求：

```
GET /api/zmf/nightrun/plans/plan-xxx/summary
```

响应示例：

```json
{
  "generated": 4,
  "reviewed": 2, "selected": 1, "backup": 0, "rejected": 1,
  "top_reject_reasons": [
    {"reason": "主体太小", "count": 2},
    {"reason": "构图普通", "count": 1}
  ]
}
```

测试：

- `TestNightRunPlanSummaryAggregatesHumanRefineOnly`：fixture 混入无人工历史候选（cand-c）与 `moss_base` 档位候选（cand-d），期望 `reviewed=2, selected=1, backup=0, rejected=1`，首位原因 `主体太小:2`。
- `TestNightRunPlanSummaryMissingPlan404`：计划不存在返回 404。

### 4.3 `PATCH /api/zmf/quota/{series_id}/slots/{slot_no}`（槽位配额覆盖）

- 路由：`internal/server/routes.go:116`；处理器：`internal/server/h_zmf_quota.go:23-97`。
- 请求体：`{need:int, reason:string}`。校验：
  - `reason` 去空白后 <4 字 → 422 `status_reason_required`（:35-37）；
  - `need < 1` → 422 `invalid_quota_need`（:38-40）；槽位序号非 1-15 → 422 `invalid_slot_no`（:26-29）；
  - 系列/槽位不存在 → 404（:43-62）；
  - 该系列计划已冻结 → 409 `plan_frozen`（:64-72；冻结状态判定 `v2_nightrun_repository.go:1473-1484`，仅 `planned` 视为未冻结）。
- 成功：写 kv 覆盖，key 格式 `zmf_slot_quota:{series_id}:{slot_no}`（:74, :89）；并向既有审计表 `zmf_catalog_status_log` 写一行，复用 `AppendCatalogStatusLog`（:92-95，`track="quota"`，actor=`human`），不新建表。

请求：

```
PATCH /api/zmf/quota/series-xxx/slots/1
Content-Type: application/json

{ "need": 3, "reason": "补足首镜候选数量" }
```

响应示例：

```json
{ "series_id": "series-xxx", "slot_no": 1, "need": 3, "reason": "补足首镜候选数量" }
```

测试：

- `TestQuotaSlotPatchWritesOverrideAndAudit`：写入后 kv 读到 `need=3`，审计行 `to_status="3"`、actor=`human`。
- `TestQuotaSlotPatchRejectsFrozenAndShortReason`：冻结计划下 409 `plan_frozen`；`reason="短"` 422 `status_reason_required`。

### 4.4 追加项：active-version 启用接口

**新建/已有核对结论**：`POST /api/zmf/catalog/active-version` 为**既有接口**——处理器 `zmfCatalogActiveVersion`（`h_zmf_catalog.go:36-65`）与路由（`routes.go:114`）在基线上已存在；本轮逐项核对口径（reason 长度、版本存在性、写 kv + status_log）后未改动其规则。`GET /api/zmf/catalog/active-version` 为**本次新建**——处理器 `zmfCatalogActiveVersionGet`（`h_zmf_catalog.go:17-31`）、路由（`routes.go:113`）。

**`GET /api/zmf/catalog/active-version`**

响应：`{version: string|null, available: [{version, cards}]}`。

- `version`：读 kv `CatalogActiveVersion()`（`store/catalog_v3.go:268-277`，key `zmf_catalog_active_version`，:264）；未启用时输出 JSON `null`（h:26-29），绝不猜最新版本。
- `available`：`ListV3Versions()`（`store/catalog_v3.go:235-250`），`SELECT transform_version, COUNT(*) FROM zmf_catalog_v3 GROUP BY transform_version ORDER BY transform_version`；元素结构 `V3VersionSummary{version, cards}`（:227-231）。只读聚合，不产生启用副作用。

响应示例（未启用）：

```json
{ "version": null, "available": [ { "version": "v3-a", "cards": 1 } ] }
```

**`POST /api/zmf/catalog/active-version`**

请求体：`{version: string, reason: string}`。

- `reason` 去空白后 <4 字 → 422 `status_reason_required`（h:49-52）；
- `version` 必须已存在于目录：`ListV3CardsVersion` 结果为空 → 422 `active_version_not_found`（h:53-60）；
- 写入复用既有 `SetCatalogActiveVersion`（h:61 → `store/catalog_v3.go:281-318`），未另写写入路径。

请求示例：

```
POST /api/zmf/catalog/active-version
Content-Type: application/json

{ "version": "v3-test", "reason": "夜间评审后启用当前清洗版本" }
```

响应示例：

```json
{ "ok": true, "active_version": "v3-test" }
```

**status_log 写入证据**：`store/catalog_v3.go:312-314`，`card_id='active_version'`，`track=''`，`from_status`=旧版本（空串表示未启用），`to_status`=新版本，actor=`human`，与既有 `SetCatalogActiveVersion` 先例同口径；kv upsert 在 :308-309，事务提交 :317。

**不自动启用 / 无默认值**：GET 与版本聚合均只读；迁移与 schema 未为 `zmf_catalog_active_version` 写任何默认值；未启用时 `ResolveV3` 报 `ErrCatalogNoActiveVersion`（`internal/zmf/catalog/v3.go:802-804`，错误定义 :30-32），`ListV3CardsLatest` 返回空表（`store/catalog_v3.go:221-223`）。版本必须由人工 POST 启用。

**POST 后立即生效链路（file:line）**：

1. POST 提交事务后写 kv：`store/catalog_v3.go:308-309`（upsert）→ `:317`（commit）。
2. `ResolveV3` 每次解析都重新调 `db.CatalogActiveVersion()`：`internal/zmf/catalog/v3.go:798`。
3. `CatalogActiveVersion()` 每次 `GetKV` 直读 kv 表：`store/catalog_v3.go:268-277`，无内存缓存、无进程内快照。
4. 故下一次读路径（`ResolveV3` / `ListV3CardsLatest`）立即按新版本生效，无需重启或刷新缓存。

测试：

- `TestZMFCatalogActiveVersionGetNullWhenUnset`：未启用时 GET 含 `"version":null`，available 含 `v3-a`、`cards:1`。
- `TestZMFCatalogActiveVersionPostRejectsUnknownVersion`：POST 不存在版本 `v3-missing` 返回 422 `active_version_not_found`。

## 五、门禁数字与提交

- `go vet ./...`：退出码 0，无新增告警。
- `go test -count=1 ./...`：34 个包 `ok`，0 个 `FAIL`，8 个包无测试文件。
- `node --test web/js/*.test.js web/js/views/*.test.js`：143 pass / 0 fail / 0 cancelled / 0 skipped（未改 `web/`，门禁无回归）。
- 单提交：`zmf: fix h3 test, reason contract, catalog readonly tracks, plan summary, slot quota patch`（唯一提交，哈希以 `git log -1` 为准；报告随该提交一并入库，故不在正文内自引用哈希）。

### 改动文件清单

- `internal/server/h_nightrun.go`（summary 处理器 + 路由注册）
- `internal/server/h_zmf_catalog.go`（catalog 轨只读处理器；active-version GET）
- `internal/server/routes.go`（GET active-version、GET catalog/{track}、PATCH quota 路由）
- `internal/server/v2_integration_test.go`（H3 人工判定前置 + 反向断言）
- `internal/store/catalog_v3.go`（`V3VersionSummary`、`ListV3Versions`、`AppendCatalogStatusLog`）
- `internal/store/v2_nightrun_repository.go`（`PlanSummaryResult`、`PlanSummary`、`NightPlanStatusForSeries`）
- `internal/zmf/catalog/assets_test.go`（词表期望 15→16）
- `internal/server/h_zmf_quota.go`（新增，配额 PATCH）
- `internal/server/h_zmf_v2_endpoints_test.go`（新增，8 个新接口测试：4.1×2、4.2×2、4.3×2、active-version×2）

红线复核：改动全部落在 `internal/` 与 `*_test.go`（外加本报告）；未改 `web/`、`docs/zmf-ported/zmf-data.js`、2026-11-29 ledger 任何载体；未 push、未开 issue。
