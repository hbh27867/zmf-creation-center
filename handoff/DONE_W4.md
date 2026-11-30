# DONE_W4 — 审片前端（night/w4-review）

- 环境：工作目录确认为 `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-wt-w4`（分支 `night/w4-review`，BASE `008d7ed`），**未 ENV_BLOCKED**。
- 最终 HEAD：`7c5cbad`。未 push，未启动服务，未出图，未启动夜跑，未提交 H3，不新装依赖。
- 新增测试全部为 `node --test` 纯函数/控制器级，未加 `t.Skip`，未改既有期望。

## 提交

| sha | 提交 | 内容 |
|---|---|---|
| `890ab76` | `w4: ui gap review` | `ZMF_UI_GAP.md` W4 节：四视图接口/路由、预标注剥离确认、可绕过接口清单 |
| `eec8303` | `w4: control plan panel` | `v2-nightrun.js` 对照模式面板 + `v2-nightrun.test.js` |
| `433526c` | `w4: ab summary and today` | 新建 `v2-ab-summary.js` + 测试；`v2-today.js` 批次待审/未审提示/小结入口 |
| `7c5cbad` | `w4: blind review reveal` | `v2-review.js` 盲审遮挡与保存后揭晓 + 测试 |

（`ab summary` 先于 `blind review` 提交，只是为了让 `v2-review.js` 的 `v2-ab-summary` import 在每一笔提交里都能解析；四项提交内容与任务书一一对应。）

## 改动文件

- `web/js/views/v2-review.js`（叠加：盲审文本/揭晓模型、控制器 reveal 集合、详情面板、时间线文本遮挡、对照小结入口）
- `web/js/views/v2-nightrun.js`（**选定视图**：对照模式面板 + 控制器 + 本地草稿簿）
- `web/js/views/v2-today.js`（按批次待审表、`上一批还有 N 张未审`、对照小结入口；「开始夜跑」始终可点）
- `web/js/views/v2-ab-summary.js`（新建：`renderAbSummary` + `openAbSummaryModal` + 纯模型）
- 测试：`web/js/views/v2-review.test.js`（+3）、`v2-nightrun.test.js`（新建 4）、`v2-ab-summary.test.js`（新建 3）
- 根 `ZMF_UI_GAP.md`（新建 W4 节）
- 主目录 `handoff/heartbeat/W4.log`、`handoff/DONE_W4.md`、`handoff/test-output/W4_7c5cbad.txt`

未触碰：`v2-atlas*`、`v2-world.js`、`app.js`、`v2-api.js`、`v2.css`、`canvas.js`、`palette.js`、`web/index.html`、后端全部、`v2-quota.js`。

## 选了 nightrun 还是 quota

**nightrun**。`v2-nightrun.js` 已有显式计划生成入口「＋ 新建夜跑计划」（`openCreate` → `POST /api/zmf/nightrun/plans`）；`v2-quota.js` 只有冻结动作，未改。

## 能绕过取到臂别/派生字段的接口清单

预标注确认：`GET /api/zmf/tasks`（`h_zmf_control.go:188 blindZMFSpec`）删除顶层 camelCase+snake_case 六个键，并删除 `spec.data` 下 `catalog_mode/recipe_id/template_id`；`GET /api/zmf/tasks/{id}` 复用同一函数。晨审页不调用下列任一接口：

1. `POST /api/zmf/compile`、`POST /api/zmf/tasks` — 响应 `compiled` 含 `catalog_mode/recipe_id`
2. `POST /api/zmf/control-plan` — `drafts[].catalog_mode`、`drafts[].spec.recipe_id`（仅夜跑台账面板用，允许显示臂别）
3. `GET /api/zmf/attribution/segments` — 分段键 `<mode>|<template_hash>`（仅对照小结页用）
4. `GET /api/zmf/attribution` — `dimensions.byrecipe` 等
5. `GET /api/zmf/legacy/{track}`、`/{track}/{card_id}` — 旧配方 `cardId` 与 payload（夜跑台账只取 cardId 作多选源）
6. `GET /api/zmf/series/{id}/slots/{slotId}/spec` — 不含三字段，但自由 `constraints` 可被人工写入禁用键；晨审页保存前不渲染 constraints

## 测试

- 命令：`node --test web/js/*.test.js web/js/views/*.test.js`
- **99 条，99 通过，0 失败**（基线 89 + 新增 10）
- 覆盖：a 保存前盲审文本不含 `catalog_mode/legacy_recipe/ZR2-/ST-SG-`；b 淘汰不填原因且未勾暂不归因 → 0 个 POST；d `control_recipe_ids` 为空 → 原样显示后端 422 文案；ab-summary 两臂哈希不同 → `is-conflict` class；另测分组 A3/B3、adopted=false 过滤、生成后零计划请求。
- 说明：node 测试无 DOM 依赖（不新装依赖），(a) 断言的是 DOM 渲染实际使用的纯文本模型 `reviewDetailModel`/`blindText`，并由 `details()` 直接消费。

## 未完成 / 偏差

1. `app.js` 路由表在禁改清单内，`ab-summary` 无视图路由；小结页入口与今日页入口都走 `openAbSummaryModal()` 模态，`renderAbSummary` 留给后续路由挂载。
2. 后端无 `adopted` 字段、也无草稿写入端点：「写入夜跑计划」只把 `adopted=false` 草稿写入浏览器本地草稿簿（key `zmf-control-plan-drafts-<series>`），不创建/冻结/启动任何计划；`adopted=true` 一律跳过。
3. review 队列响应不含 `compiled_prompt`：保存后揭晓区如无该字段，显示“队列响应未包含编译后提示词；此处留空，不伪造提示词”，其余系列/槽位/约束为只读 `<pre>`，页面无任何可编辑提示词输入框。
4. `blindZMFSpec` 只清理 `spec.data` 的 snake_case 键；若未来 data 出现 camelCase 派生键会残留（当前编译产物为 snake_case，无实际泄漏）。
5. 未做真机/浏览器交互验证（本轮不启动服务、不出图）；Windows 布局未核。
