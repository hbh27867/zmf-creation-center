# DONE_W3 — 图鉴前端（night/w3-atlas）

状态：完成（未 push，无 ENV_BLOCKED；环境 `zmf-wt-w3` 存在且可写）
最终 sha：`95c4d5f`；起点 `008d7ed`
心跳：`handoff/heartbeat/W3.log`；测试输出：`handoff/test-output/W3-js-tests.txt`

## 提交

| sha | 提交 | 内容 |
|---|---|---|
| `89e1864` | `w3: ui gap atlas` | `ZMF_UI_GAP.md` 的 W3 节：三视图接口盘点、路由注册位置、测试运行方式 |
| `f220eba` | `w3: atlas three tabs` | 目录三分页（legacy / v3 / 参考库）+ 纯函数目录层 + 3 条测试 |
| `6dda0e7` | `w3: style review view` | v3 风格轨下的复核视图 + 4 条测试 |
| `95c4d5f` | `w3: world catalog dropdowns` | 世界观创建下拉（style_id / lamp_id / scene_family）+ ST-SG-01 模板 + 5 条测试 |

## 改动文件（全部在授权范围内）

- `web/js/views/v2-atlas-core.js`：新增纯函数目录层（`LEGACY_TRACKS`/`V3_TRACKS`/`legacyGroups`/`v3Groups`/`catalogMapRows`/`payloadRows`/`reasonValid`/`styleStatusRequest`/`submitStyleStatus`/`loadStyleReview`/`reviewCard`/`isReferenceItem`/`referenceItems`/`worldStyleOptions`/`worldLampOptions`/`worldSceneFamilyOptions`/`applyWorldTemplate`/`WORLD_TEMPLATE_ST_SG_01`/`V3_SCENE_FAMILIES`）。既有 300 行一行未改。
- `web/js/views/v2-atlas.js`：在图鉴页 `stage` 之后新增独立「目录」区（`data-role=atlas-catalog`），三个子页渲染器 `renderLegacyTab` / `renderV3Tab` / `renderReferenceTab` 与复核视图 `renderReviewPanel`；五库画册、骰子、锁入逻辑未改。
- `web/js/views/v2-world.js`：`openCreate` 的 style/light/scene_family 改为下拉（新增 `worldCreateOptions` 供测试直取），加 `套用模板 ST-SG-01`；字段锁、草稿与 POST 体键名保持原样。
- 新增测试：`web/js/views/v2-atlas-catalog.test.js`（3 条）、`web/js/views/v2-style-review.test.js`（4 条）、`web/js/views/v2-world-catalog.test.js`（5 条）。
- `ZMF_UI_GAP.md`（仅 W3 节）。

未改：`app.js`、`v2-api.js`、`v2-ui.js`、`v2.css`（及其它 CSS）、`canvas.js`、`palette.js`（两处）、`index.html`、后端任意文件、任何既有测试。

## 参考库实际用的接口

**`GET /api/resources/{styles,layouts,colors,tones}`**（经 `web/js/api.js` 的 `api()`，只读），前端按 `source ∈ {reference, reference_library, reference-library, handraw}`、`not_for_production === true`、`kind === "reference_library"` 过滤，取到的行渲染为只读卡片，每张带角标「参考，不可用于生产」，DOM 内零 `button`。

找不到干净路径的原因：`internal/resources/resources.go:172` 的 `ReferenceLibrary` 只随 pack 加载；`internal/server/h_resources.go:120` 的 `productionPack()` 在参考库充当当前 pack 时整体返回 403 `E_CATALOG_NOT_PRODUCTION`（`/api/galleries*` 同样被拦），没有任何路由列出参考库条目。前端把 403/失败按原样显示在一条 `badge-warn` 里，不伪造条目。

## 落地取舍（与任务书的偏差，如实记录）

1. **v3 只有风格轨有真实数据**：`internal/server/routes.go:111` 仅有 `GET /api/zmf/styles/review`；`ListV3Cards`（六轨）与 `zmf_catalog_map` 没有 HTTP 只读接口。因此 v3 子页六轨全渲染，风格轨显示真实卡片，其余五轨显示「后端暂无该轨只读接口」，不补假数据。卡片详情里的 `zmf_catalog_map` 来源行按 `item.catalog_map` 读取，服务端未下发时显示「服务端未下发映射行」。
2. **v3 场景族名单**取自后端常量 `internal/zmf/catalog/v3.go:134`（`SF-SG-01..05`），不是前端自造；`scene_family` 下拉即这 5 项。
3. **legacy 字段名是 camelCase**：`internal/server/h_zmf_legacy.go:49` 返回 `cardId/sourceVersion`，前端同时兼容 snake_case。
4. **风格接口不可用时世界观创建不锁死**：`GET /api/zmf/styles/review` 失败（MOCK 模式即如此）时，`style` 退回自由输入并标注「v3 风格接口不可用（MOCK / 未连接）」，不伪造风格卡；灯锁与场景族始终是受限下拉。
5. **复核成功后刷新整块 v3 目录**（重新 GET `/styles/review`），不是局部替换单张卡——服务端没有单卡 GET，重拉列表最省；视觉上该卡按新模式重绘。
6. **ST-SG-01 只填一个场景族字段**：创建表单只有单个 `scene_family` 值，模板把 `scene_family_ids` 的 5 个 id 写在模板提示行里，并选中第一个；不新增表单字段、不新增 POST 键。

## 测试

- 命令：`node --test web/js/*.test.js web/js/views/*.test.js`
- 结果：**101 条，101 通过，0 失败**（基线 89 条全绿 + 新增 12 条）；无 `skip`/`todo`；未新增依赖（无 JSDOM，DOM 断言用测试内自建 `Node`/`document` 桩，被测函数是页面实际使用的那份）。
- 覆盖：参考库渲染后 DOM `button` 数为 0 且只发 GET；不填 reason 点按钮写请求 0、填满 4 字后 POST 体含 `reason` 且 `confirmed===true`；加载零写请求；422 原样回显；世界观 style 下拉无 `FA-`/`CR-` 且仅 production/review_pending；lamp 恰为 C-37–C-42；场景族仅 SF-SG-*；模板填充。
- 额外：`renderV2Atlas` 在桩 DOM 中整页渲染通过（目录区与 3 个标签按钮就位），三个子页在 MOCK 下均不崩、错误原样显示。

## 未完成 / 未能验证

- 未在真实 WebView 里目视检查排版（本 worker 不启动服务、不出图；`v2.css`/`v2-workbench.css` 不可改，新 UI 全部复用既有类名，`v2-atlas-masonry`/`v2-section`/`v2-two-col` 等）。需要用 REAL 模式连后端看一次目录区与复核卡的实际排版。
- v3 其余五轨与 `zmf_catalog_map` 的列表视图等后端补只读接口后才能填满（建议 W2/后续：`GET /api/zmf/catalog/v3?track=` 与 `GET /api/zmf/catalog/map`）。
- 参考库若由后端以「参考库充当当前 pack」的方式加载，`/api/resources/*` 会整体 403，前端只能显示该错误文本，无法列条目——这需要后端提供专用只读路由。
- 未在 macOS 上验证（本机只有 Windows）。
