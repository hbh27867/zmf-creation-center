# ZMF UI 接线完成报告（FIX2 四组接口前端接入）

- 基线 HEAD：`46c727c`（message 含 `catalog readonly tracks, plan summary, slot quota patch`，开工已核对，工作树干净）
- 分支：`client-v2.1-review`
- 接口契约唯一依据：`ZMF_BACKEND_FIX2_REPORT.md` 第四、五节；未猜字段。

## 一、提交序列（短哈希 + message + 改动点）

### 1. `7c8185d` — `zmf-ui: wire fix2 endpoints in adapters`
文件：
- `web/js/v2-api.js`
- `web/js/v2-api.test.js`

改动点：
- 适配器 facade 新增五个方法，真实 / mock 双链路签名一致：
  - `catalogTrack(track)` → `GET /api/zmf/catalog/{track}`
  - `planSummary(planId)` → `GET /api/zmf/nightrun/plans/{id}/summary`
  - `patchSlotQuota(seriesId, slotNo, { need, reason })` → `PATCH /api/zmf/quota/{series_id}/slots/{slot_no}`；HTTP 409 统一映射为 `code="frozen"`（422 等其他错误按仓库既有错误抛法透传）
  - `catalogActiveVersion()` → `GET /api/zmf/catalog/active-version`
  - `setCatalogActiveVersion({ version, reason })` → `POST /api/zmf/catalog/active-version`
- mock：四轨（lamp/layout/scene_family/subject）各 3 张示例卡，字段与 style 轨一致，编号沿用 ZM-* 惯例；planSummary 返回固定合理数字；冻结计划改配额抛 `frozen`；active-version 默认 `version=null`，启用后变为所设值。
- 真实侧路由显式转发；`/api/zmf/quota/{series}/slots/{slot}` 的 409 在真实链路同样归一到 `frozen`。

### 2. `5582cff` — `zmf-ui: atlas active version and four tracks`
文件：
- `web/js/views/v2-atlas.js`
- `web/js/views/v2-atlas-catalog.test.js`
- `web/js/zmf-labels.js`
- `web/js/zmf-labels.test.js`
- `web/css/v2.css`

改动点：
- 页头上方版本横幅：`version=null` 显示黄色提醒横幅 + 版本下拉（含各版本卡片数）+ 理由输入（≥4 字）+ 启用按钮（该状态下本页唯一主按钮）；`version` 非空只显示灰色小字「当前启用：v3-3（65 张）」，不显示按钮。
- 精选素材页签光色 / 构图 / 场景 / 主体四类改走目录只读接口；卡片与画风卡共用同一渲染函数；正面只留图、名字、入选 / 跑过数字、状态标签；无图用名字首字占位块，不显示 ID。
- 四轨「详情」弹窗只读，不放状态翻转按钮（后端只开放画风翻转）。
- 单轨接口失败只显示「该类素材暂时读不到，稍后再试」空状态，不影响其他轨；「只看不用」页签仍 0 按钮。
- 词典补 8 个键，键清单断言同步追加（只加不改）。

### 3. `1317ea3` — `zmf-ui: nightrun plan summary`
文件：
- `web/js/views/v2-nightrun.js`
- `web/js/views/v2-nightrun.test.js`

改动点：
- 历史表每行加载 `planSummary(planId)`，填「审了几张 / 入选 / 备选 / 淘汰 / 主要淘汰原因」五列；淘汰原因取前 3 个，格式「原因 ×次数」。
- 未审完（reviewed < generated）的审数列显示「审了 N / M」，不显示百分比。
- 404 或读取失败该五列回落「—」，不报错、不阻塞其他行。
- 展开行「详情」保留工作流哈希与素材版本，既有实现未删。

### 4. `6c0eac1` — `zmf-ui: quota slot patch`
文件：
- `web/js/views/v2-quota.js`
- `web/js/views/v2-quota.test.js`
- `web/css/v2.css`

改动点：
- 每格「要补几张」数字可点，弹小弹层：数字输入、理由输入（≥4 字）、「改为这个数」按钮（弹层按钮一律普通 btn，不是 btn-primary），调 `patchSlotQuota`。
- 成功后该卡数字更新、底部「明晚共跑 N 张」重算、卡片角标「已手动改」。
- 冻结（`code="frozen"`）弹层显示「计划已冻结，先去夜跑页取消冻结」+ 跳夜跑页按钮，不重试。
- 主按钮仍只有「采纳明晚计划」。

## 二、新增词典键清单（键名 → zh）

| 键名 | zh |
| --- | --- |
| 素材库未启用版本 | 素材库还没有启用版本，启用后才能出图 |
| 当前启用版本 | 当前启用 |
| 该类素材暂时读不到 | 该类素材暂时读不到，稍后再试 |
| 启用这个版本 | 启用这个版本 |
| 已手动改 | 已手动改 |
| 改为这个数 | 改为这个数 |
| 计划已冻结 | 计划已冻结，先去夜跑页取消冻结 |
| 去夜跑页 | 去夜跑页 |

## 三、测试数字

- Node：`node --test web/js/*.test.js web/js/views/*.test.js`
  - 基线 143 条；本轮新增 11 条；**总数 154，pass 154，fail 0**。
  - 新增用例分布：
    - `v2-api.test.js` +3：真实适配器 URL/method/请求体；409→`frozen`；mock 汇总数字 / 冻结抛 frozen / 版本启用链路闭环。
    - `v2-atlas-catalog.test.js` +2：版本横幅与启用按钮 / 已启用灰小字无按钮；四轨各出卡、失败轨空状态。
    - `v2-nightrun.test.js` +2：五列有值与未审完「审了 N / M」；summary 失败五列回落「—」。
    - `v2-quota.test.js` +3：`applySlotPatch` 副本与总数重算；改数成功总数 / 角标 / 主按钮仍 1；冻结提示 + 跳夜跑。
    - `zmf-labels.test.js` +1：FIX2 补键在册且中文一致。
- Go：`go test -count=1 ./...` —— **34 包 ok，0 FAIL**（前端改动不涉及后端）。

## 四、人工验收清单 a–e

| 项 | 状态 | 证据 |
| --- | --- | --- |
| a. 素材库启用版本后横幅变灰、四类有卡 | **部分实测 / 真实模式端到端未目视验证** | 已实测（mock 桩截图 `handoff/ui-wired-shots/atlas.png`）：未启用态黄色横幅、版本下拉 `v3-a（4 张）`、理由框、唯一主按钮「启用这个版本」在位；四轨各出卡由 `v2-atlas-catalog.test.js` 断言；启用后灰小字分支由 `buildVersionBanner` current 分支单测断言。未连真实后端目视「启用后横幅变灰」的完整画面。 |
| b. 夜跑历史五列有值 | **已实测** | 截图 `handoff/ui-wired-shots/nightrun.png` 历史表：跑了 46、审了 8 / 46、入选 3、备选 1、淘汰 2、原因「主体太小 ×2、构图普通 ×1」；`historySummaryCells` 单测覆盖正常 / 未审完 / 失败回落。 |
| c. 配额改数总数变化、冻结提示 | **部分实测 / 弹层交互未目视验证** | 截图 `handoff/ui-wired-shots/quota.png`：格卡与总数「明晚共跑 26 张」在位；改数后总数重算 +「已手动改」角标、冻结提示 + 跳夜跑由 `v2-quota.test.js` 三条断言覆盖。无头桩未驱动弹层内点击，弹层改数 / 冻结画面未目视截图。 |
| d. 审图初筛无编号 | **已实测（既有断言回归）** | 全套 154 条 node 测试含既有盲审 token 断言（`v2-review.test.js` BLIND_TOKENS：catalog_mode / recipe_id / template_id / legacy_recipe / ZR2- / ST-SG-）与 plain-all / plain-prepare 禁词扫描，全绿；本轮未改审图页。 |
| e. 动态化台 / 自由画布 / 调色板三文件零改动 | **已实测** | `git diff 46c727c..HEAD --name-only -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js` 输出为空。 |

## 五、截图清单（`handoff/ui-wired-shots/`）

- `atlas.png` — 素材库：未启用版本横幅、版本下拉、理由框、启用主按钮；主体轨占位卡。
- `nightrun.png` — 夜跑：历史表五列（审了 8 / 46、入选 3、备选 1、淘汰 2、淘汰原因前 3）。
- `quota.png` — 明晚跑什么：格卡、补图数字、总数「共 26 张」。

截图方案：仓库外临时 node 静态服务器（仅服务 `web/`，桩 `/api/boot`、`/api/settings` 跳过同意门槛，其余 `/api/*` 回空 JSON）+ Edge `--headless=new --disable-gpu --window-size=1440,900/2400 --virtual-time-budget=8000`，独立临时 user-data-dir；截完已自行 Read 复核。

## 六、与报告契约的偏差 / 说明（以代码为准）

1. 视图层历史沿用注入的 `request(method, path, body)` 调用；适配器 facade 五方法在 `v2-api.js` 统一封装，真实 / mock 两条链路的路径、方法、请求体与 `ZMF_BACKEND_FIX2_REPORT.md` 第四、五节一致。
2. 历史表在原有汇总位基础上补出「淘汰」列，表体共 7 列，展开行 `colspan` 同步为 7。
3. 淘汰原因词直接走 `t()` 回退中文，未把 16 类原因逐个写入词典（沿用既有词典口径）。
4. mock 四轨示例卡编号：lamp `ZM-C-37/38/39`、layout `ZM-U-L-001/002/003`、scene_family `ZM-SF-01/02/03`、subject `ZM-SBJ-01/02/03`。
5. 本轮未改后端、未改 `zmf-data.js`、未出图、未 push、未装依赖；既有测试业务断言未改、无 `test.skip`。
