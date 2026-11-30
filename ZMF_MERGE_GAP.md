# ZMF_MERGE_GAP — W1 合并盘点（只读盘点，不改代码）

- 日期：2026-12-01
- 本树 worktree：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-wt-w1`，分支 `night/w1-merge`，BASE `632d964201ac451a702d8b7f4295fc55a95822ae`
- 源树：`C:\tmp_zmf\zmf_clean_review_20261129`，分支 `fix/zmf-v21-candidate`，SRC `65c3263ac67b6f6417db1d507bf427b4bbf647f0`（工作树干净），基线 `d9598636b8da5475879c98b3a0cb7bfa28e406f7`
- 源树布局带 `client/` 前缀，本树布局无前缀（`client/` 内容即本树根）。

## a. merge-base 关系

- `git merge-base --is-ancestor d9598636 HEAD`（fetch 前）：`fatal: Not a valid object name d9598636`，exit 128 —— 本树对象库没有源树基线对象。
- `git fetch zmfsrc`（只取对象）后重跑：**exit 1 = false**，符合预期（两树无共同祖先关系，不是 fast-forward，必须逐补丁 am）。

## b. go.mod

| 项 | 本树 | 源树 |
|---|---|---|
| module | `github.com/hbh27867/zmf-creation-center/client` | `github.com/yang0/handraw-client` |
| go | `1.26.5` | `1.26.5` |

模块名不一致：打入文件的 import 需按本树模块路径改写（`github.com/yang0/handraw-client/internal/...` → `github.com/hbh27867/zmf-creation-center/client/internal/...`）。go 版本一致，无需升级依赖。

## c. 源树提交（`d9598636..65c3263`，7 个）

```
65c3263 zmf: template hash, style clean v3-2, paired subjects, status audit
cdef942 zmf: report A-arm alignment, style review, CRLF hash audit
efe264b zmf: align A arm to ZM-R2-C and add style review override
2338e2b zmf: catalog engineering report and human checklist
39acd96 zmf: dual catalog mode and control experiment plan
24ec355 zmf: catalog v3 derived from legacy with id map
ebb20f5 zmf: catalog legacy lossless import
```

## d. diff --stat 分组（`d9598636..65c3263`）

### client/ 之外（4 个文件，5214 行新增，必须留档而非 am）

```
ZMF_AB_DRYRUN.json                     | 3989 +++++++++++++++++++
ZMF_CATALOG_GAP.md                     |  991 +++++
ZMF_CATALOG_REPORT.md                  |  234 ++
```
（`handraw-skill/gallery/zmf-data.js`、`evidence/...` 属基线既有资产，不在本次 diff 内；`zmf-data.js` 校验见 g。）

### client/ 之内（30 个文件，去掉前缀后逐一对照本树）

**A. 本树不存在 → 纯新增（12 个，无冲突）**

```
cmd/zmf-ab-dryrun/main.go
cmd/zmf-catalog-import/main.go
cmd/zmf-catalog-transform/main.go
internal/resources/builtin/references/reference_library.json
internal/server/h_zmf_control.go
internal/server/h_zmf_legacy.go
internal/store/catalog_legacy.go
internal/store/catalog_v3.go
internal/zmf/catalog/control.go
internal/zmf/catalog/legacy.go
internal/zmf/catalog/v3.go
internal/zmf/profile/template.go
```

**A2. 本树不存在，但为测试文件（6 个）**

```
internal/server/control_plan_test.go
internal/server/legacy_catalog_test.go
internal/zmf/catalog/control_test.go
internal/zmf/catalog/legacy_test.go
internal/zmf/catalog/v3_test.go
internal/zmf/profile/template_test.go
```
（`internal/zmf/catalog/` 在本树已存在：`catalog.go`、`migration.go`、`assets_test.go`、`migration_test.go`；新增 legacy/v3/control 三文件与之同包，需检查符号重名。）

**B. 冲突候选（12 个：本树已有，源树也改；与本树现有内容差异很大）**

| 文件 | 源树改动 | 与本树基线(源 d9598636)差异行 | 冲突风险 |
|---|---|---|---|
| `internal/server/routes.go` | +6 行（legacy/control-plan/attribution/styles 路由） | 724 | 中：上下文行不匹配；且 `/api/zmf/attribution` 本树已注册（见 f） |
| `internal/server/server.go` | +18 行（legacy 只读 405 前置 + `isLegacyCatalogPath`） | 1291 | 中：`Handler()` 中间件链本树已重写 |
| `internal/store/store.go` | +187/-…（`migrateCatalogVersions`、legacy/v3 表 DDL） | 1793 | 高：建表序列与 `migrateZMFV2` 顺序 |
| `internal/store/zmf.go` | +96（catalog_mode 读写） | 574 | 高：spec 写路径本树已改 |
| `internal/server/h_zmf.go` | +5 | 575 | 低 |
| `internal/server/h_resources.go` | +15/-1（`productionPack()` 守卫） | 1079 | 中 |
| `internal/server/h_galleries.go` | +28（画廊 403 守卫） | 1457 | 中 |
| `internal/server/h_settings.go` | +6 | 2171 | 低 |
| `internal/resources/resources.go` | +21（`not_for_production`） | 1189 | 低 |
| `internal/jobs/zmf.go` | +5（`WorkflowTemplateSHA256`） | 406 | 中 |
| `internal/zmf/profile/profile.go` | +6/-…（CRLF→LF 归一化） | 164 | 中：与冻结 profile hash 直接相关 |
| `internal/zmf/spec/spec.go` | +13（`catalog_mode` 校验） | 1823 | 高：spec 结构体本树已扩 |

处理原则：以本树为准，源树改动追加并入；任何无法自动判定的冲突写 `handoff/HALT_W1.md` 停止。

## e. 迁移文件与编号

- 源树 `client/` 与 `d9598636..SRC` diff 中**没有**编号 SQL 迁移文件（`git diff --stat` 无 `*.sql`；`find client -name '*.sql'` 为空）。
- 迁移以 Go 内联函数实现：`client/internal/store/store.go` 里 `migrateZMFV2` 之后新增 `migrateCatalogVersions(d *sql.DB)`（源码行 210 附近），新表 `zmf_catalog_legacy` / `zmf_catalog_v3` / `zmf_catalog_map` 的内联 DDL 在 `catalog_legacy.go`、`catalog_v3.go`。
- 本树同样**没有迁移目录**与编号体系（`internal/store/` 下只有 `store.go`、`v2_schema.go`、`v2_nightrun_schema.go` 等内联 schema）。→ 无编号冲突，也无需重编号。
- 参考：`zmf-source-repo/migrations/` 只有 `legacy/*.py`、`backups/` 与 `stage*.md`，无编号；本次不涉及。

## f. HTTP 路由对照

| 路由 | 本树现状 | 源树新增 | 处理 |
|---|---|---|---|
| `GET/HEAD /api/zmf/legacy/{track}` | 无 | 新增 | 并入 |
| `GET/HEAD /api/zmf/legacy/{track}/{card_id}` | 无 | 新增 | 并入 |
| `POST /api/zmf/control-plan` | 无 | 新增 | 并入 |
| `GET /api/zmf/styles/review` | 无 | 新增 | 并入 |
| `POST /api/zmf/styles/{id}/status` | 无 | 新增 | 并入 |
| `GET /api/zmf/attribution` | **已注册**：`h_zmf_attribution.go` `ZMFAttributionAPI.Register`，由 `v2_integration.go:81` 挂载 | 源树在 `routes.go` 再注册一次 | **重复：保留本树实现，删掉源树的注册行，记录签名差异** |
| `POST /api/zmf/catalog`、`/compile`、`GET /reject-reasons`、`POST|GET /tasks`、`/tasks/{id}`、`/tasks/{id}/verdict` | 已有 | 未改 | 不动 |
| `GET /api/zmf/workflow`、`POST /api/zmf/workflow/import`、`POST /api/zmf/generate` | 本树独有 | 源树无 | 保留 |

`/api/zmf/attribution` 签名差异（**重复保留本树**）：

- 本树 `ZMFAttributionAPI`：`{"segments": [AttributionSegment...]}`（`internal/zmfseries` 结构体数组，空为 `[]` 不是 `null`），数据来自 `DB.ZMFAttribution`。
- 源树 `s.zmfAttribution`：`{"segments": {"<mode>|<template>": {"verdicts": {...}, "reject_reasons": {...}}}, "merged": false}`（map），数据来自 `ZMFVerdictsByCatalogModeAndTemplate`。

两者注册同一 pattern 会 panic（`http.ServeMux` 重复 pattern），必须只留一个。

## g. zmf-data.js

- 路径：源树 `C:\tmp_zmf\zmf_clean_review_20261129\handraw-skill\gallery\zmf-data.js`（`client/` 之外，1,707,747 字节，`VERSION=ZMF-R4-candidate`）
- `sha256sum` = `04b90f96c0f2a8396fcfef4f0df2b3ce65de49afc236b0c9a20a1a678f2212a7` —— **与任务书要求一致，不 HALT**，原样复制到 `docs/zmf-ported/zmf-data.js`。

## h. 2026-11-29 ledger（只记录，不改）

- 路径：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-source-repo\evidence\acceptance-samples-20261129\samples-public.csv`
  - sha256 `ac3cf3c78666e0d9ad9862147d4e0f3364abc3df926447c3a283338d9b39e357`，406 行，21 列，与 `internal/importbatch/import_test.go` 内硬编码值一致。
  - 同目录 `manifest-public.json`（selected 43 / backup 23 / rejected 337 / null 3）与 `contact_sheets/`。
- **是否保存完整 graph：否。** `graph` 列实测只有图 ID 字符串（如 `X1_S01_STEP0`，406 行 406 个不同值，最长 17 字符），不含节点/连线/workflow JSON；运行目录也无工作流 JSON。完整 graph 另存于只读证据目录 `zmf-source-repo\evidence\v2_candidate\experiment_graphs\<graph-id>.json`，ledger 只按 ID 引用。
- 源树 `ZMF_CATALOG_REPORT.md` 第 149 行同样记录：「ledger 的 `graph` 字段实测只是记录 ID 字符串，不是完整 graph」。本轮全程只读，未写入。

## 盘点结论

1. 无共同祖先，逐补丁 `am --3way`。
2. 模块名不同，只改打入文件的 import。
3. 30 个 client/ 内文件：12+6 个新增、12 个冲突候选。
4. 无编号迁移，无编号冲突。
5. 唯一路由重复：`GET /api/zmf/attribution`（保留本树）。
6. `zmf-data.js` 哈希通过。
