# ZMF_UI_GAP — 前端接口盘点

本文件由夜间施工各前端波次分别维护；W3 写 W3 节，W4 只写 W4 节。

## W4 · 审片前端（night/w4-review）

基线 `008d7ed`（W1 合并后）。前端入口 `web/js/app.js` 的 `VIEWS` / `CORE_NAV` 本轮不可改，路由登记位置只做盘点。

### a. 四个视图调用的接口

| 视图 | 调用 | 路由注册 |
|---|---|---|
| `v2-review.js` 晨审台 | `GET /api/zmf/review/queue` | `internal/server/h_zmfseries.go:46` |
| | `GET /api/zmf/review/summary` | `h_zmfseries.go:47` |
| | `GET /api/zmf/review/rerun-draft` | `h_zmfseries.go:48` |
| | `POST /api/zmf/series/{id}/review` | `h_zmfseries.go:41` |
| | `GET /api/zmf/review/timeline` | `internal/server/h_zmf_compare.go:42` |
| | `GET/PUT /api/zmf/review/annotations` | `h_zmf_compare.go:43`（同 handler 按 method 分流） |
| | `GET /api/zmf/series/{id}` | `h_zmfseries.go:30` 起的系列路由组 |
| | `GET /api/zmf/review/sample`、`POST /api/zmf/review/sample` | `h_zmfseries.go:49`、`:50` |
| | `POST /api/zmf/review/export` | `h_zmfseries.go:51` |
| `v2-nightrun.js` 夜跑台账（本轮选定视图） | `GET/POST /api/zmf/nightrun/plans`、`/{id}`、`/{id}/events`、`/{id}/freeze`、`/{id}/start`、`POST /api/zmf/nightrun/stop` | `internal/server/h_nightrun.go:30–41` |
| | `POST /api/zmf/nightrun/items/{id}/reconcile`、`/retry` | `h_nightrun.go:37–38` |
| | `GET /api/zmf/nightrun/controller`、`GET /api/zmf/queue`、`POST /api/zmf/queue/tasks/{id}/refresh`、`/fallback` | `h_nightrun.go:39`、`:42`、`:44`、`:45` |
| | `GET /api/zmf/series`、`GET /api/zmf/series/{id}/quota` | `h_zmfseries.go:29` 起的系列路由组 |
| | 本轮新增：`POST /api/zmf/control-plan` | `internal/server/routes.go:107` |
| | 本轮新增：`GET /api/zmf/legacy/recipe`（card_id 列表） | `routes.go:101` |
| `v2-quota.js` 配额单（未改） | `GET /api/zmf/series`、`GET /api/zmf/series/{id}`、`GET /api/zmf/review/summary`、`POST /api/zmf/nightrun/plans`、`POST /api/zmf/nightrun/plans/{id}/freeze` | 同上 |
| `v2-today.js` 今日 | `GET /api/zmf/series`、`GET /api/zmf/publish`、`GET /api/zmf/today`、`GET /api/zmf/series/{id}`、`GET /api/zmf/nightrun/plans/{id}` | `h_zmfseries.go:53`、`:45`、`:30` 组、`h_nightrun.go:34` |
| | 本轮新增：`GET /api/zmf/review/queue?cohort=…`（按批次统计待审） | `h_zmfseries.go:46` |
| `v2-ab-summary.js` 对照小结（新建） | `GET /api/zmf/attribution/segments` | `routes.go:110` |

`app.js` 无法新增 `ab-summary` 路由，故 `v2-ab-summary.js` 同时导出 `renderAbSummary`（留给后续路由）与 `openAbSummaryModal`；晨审台与今日页的入口都用模态打开同一份小结内容。

### b. 预标注响应确认

`GET /api/zmf/tasks` 的每个 item 走 `blindZMFSpec`（`internal/server/h_zmf_control.go:188`）：

- 删除顶层 `catalogMode / catalog_mode / recipeId / recipe_id / templateId / template_id`（`h_zmf_control.go:194`）；
- 若 `spec.data` 是对象，再删除 `data.catalog_mode / data.recipe_id / data.template_id`（`:197–201`）；
- `GET /api/zmf/tasks/{id}` 复用同一函数（`internal/server/h_zmf.go:280`），同样剥离；
- 后端测试 `TestPreLabelResponseOmitsCatalogMode`（`internal/server/control_plan_test.go:39`）断言响应正文不含 camelCase 与 snake_case 六种写法。
- 保留项：`spec.prompt` / `spec.negativePrompt` 与 `evidence.workflowTemplateSha256` 不在剥离列表；它们不含三个派生字段，但属于保存后才可展示的信息，本页保存前不渲染。

### c. 前端仍能取到三个字段的接口（晨审页一律不调用）

| 接口 | 暴露形态 |
|---|---|
| `POST /api/zmf/compile`、`POST /api/zmf/tasks` | 响应 `compiled`（含 `catalog_mode`、`recipe_id`），`internal/server/h_zmf.go` 编译/建任务 handler |
| `POST /api/zmf/control-plan` | `drafts[].catalog_mode`、`drafts[].spec.recipe_id`（`internal/zmf/catalog/control.go:23`），仅夜跑台账对照面板使用，允许显示臂别 |
| `GET /api/zmf/attribution/segments` | 分段键 `<mode>|<template_hash>`（`routes.go:110`），即 catalog_mode 与模板哈希，仅对照小结页使用 |
| `GET /api/zmf/attribution`（main 实现） | `dimensions.byrecipe` 等按 recipe 的维度 |
| `GET /api/zmf/legacy/{track}`、`/legacy/{track}/{card_id}` | 旧配方 `cardId` 与 payload（recipe 清单本身），夜跑台账只取 `cardId` 作为多选来源 |
| `GET /api/zmf/series/{id}/slots/{slotId}/spec` | 槽位 Spec 含 style/color/lamp 与自由 `constraints`；当前实现不含 `recipe_id`，但 `constraints` 是自由 JSON，理论上可被人工写入禁用键 |

晨审页（`v2-review.js`）只调用 a 表中的 review / series / annotation / sample / export 接口，以上 c 表接口均未调用；保存前的元数据面板统一走 `reviewDetailModel(..., {revealed:false})`，只输出盲审提示，不输出系列、槽位、约束或提示词。

## W3（图鉴前端）

### 盘点（2026-12-01，基线 `008d7ed`）

**路由注册位置**

- `web/js/app.js:28` 视图表 `VIEWS`：`atlas: renderAtlas`（`views/atlas.js`）、`world: renderWorld`（`views/v2-world.js`）。分发点 `web/js/app.js:411`。
- `web/js/views/atlas.js:91` 把 `atlas` 路由交给 `renderV2Atlas(root, ctx, params)`（`views/v2-atlas.js`）。`web/index.html` 不登记视图，无 script 标签需要改。
- `web/js/views/v2-atlas-core.js` 是不碰 DOM 的纯函数层，被 `v2-atlas.js`、`v2-world.js`、`v2-ui.js` 与测试共同引用。

**三个视图现调用的接口**

| 视图 | 方法 + 路径 | 用途 |
|---|---|---|
| `v2-atlas.js` | `GET /api/resources/{styles,layouts,colors,tones,assets}` | 五库画册官方条目 |
| | `GET /api/mine/{styles,layouts,assets}` | 我的条目 |
| | `GET /api/zmf/attribution` | 卡片入选率分段（缺失时不可见，不编造） |
| | `GET /api/zmf/series` | 解析「锁入当前世界观」目标 |
| | `PATCH /api/zmf/series/{id}` | 锁入画风 / 主题色（点击触发） |
| | `POST /api/zmf/series` | 世界观骰子保存草稿（点击触发） |
| `v2-world.js` | `GET /api/resources/{styles,layouts,colors}`、`GET /api/mine/{styles,layouts}` | 配方卡缩略图目录 |
| | `GET /api/zmf/series`、`GET /api/zmf/series/{id}` | 世界观列表与 15 槽位详情 |
| | `POST /api/zmf/series` | 创建 15 槽位（点击触发） |
| | `PATCH /api/zmf/series/{id}`、`PATCH /api/zmf/series/{id}/slots/{slotId}` | 未锁字段 / 参考图（点击触发） |
| `v2-atlas-core.js` | 无 | 纯函数 |

**v3 目录可读接口现状（重要差距）**

- `internal/server/routes.go:111` 只有 `GET /api/zmf/styles/review`（**仅 style 一轨**）。
- `internal/store/catalog_v3.go:14` 的六轨 `subject/style/lamp/layout/scene_family/series_template` 与 `zmf_catalog_map`（`catalog_v3.go:229`）**没有 HTTP 只读接口**；`ListV3Cards`/`ListCatalogMap` 只被 style 复核与导入使用。
- 因此 v3 子页只对 style 轨渲染真实卡片；其余五轨显示「后端暂无只读接口」，不补假数据。`zmf_catalog_map` 来源行按 `item.catalog_map`（兼容 `map`）读取，服务端未下发时显示「未下发」。
- 场景族名单取自后端常量 `internal/zmf/catalog/v3.go:134`（`SF-SG-01..05`），不是前端自造。

**legacy 接口形状（与文件名不同，注意大小写）**

- `GET /api/zmf/legacy/{track}`，`internal/server/h_zmf_legacy.go:49` 返回 `{items:[{cardId,track,payload,sourceSha256,sourceVersion,importedAt}],total}`，是 **camelCase**；非 GET 返回 405（`Allow: GET, HEAD`）。七轨：`style/color/layout/scene/recipe/lamp/compguide`（`internal/store/catalog_legacy.go:22`）。

**参考库数据路径**

- `internal/resources/resources.go:172` 的 `ReferenceLibrary{id,kind,not_for_production}` 只随 pack 加载，`internal/server/h_resources.go:120` 的 `productionPack()` 在 `NotForProduction` 时整体返回 403 `E_CATALOG_NOT_PRODUCTION`（`data.referenceLibraryId`），`/api/galleries*` 同样被拦（`internal/server/legacy_catalog_test.go:32`）。
- 结论：没有干净的「列出参考库条目」只读路由。W3 实际做法是只读 `GET /api/resources/{styles,layouts,colors,tones}` 并用 `source`/`not_for_production` 元数据过滤（见下方「参考库」）。这一条会写进 `handoff/DONE_W3.md`。

**测试运行方式**

- 全部 JS：`node --test web/js/*.test.js web/js/views/*.test.js`，本树基线 **89 条全绿**（`008d7ed`）。
- 无 `package.json`、无 `node_modules`、无 JSDOM；测试是 ESM 直引模块 + `node:test` + `node:assert/strict`。视图模块（`v2-atlas.js`、`v2-world.js`）在 Node 里可正常 import（不触 DOM 顶层副作用），因此 DOM 断言用测试内自建的极简 `document`/`Node` 桩，不新增依赖。
