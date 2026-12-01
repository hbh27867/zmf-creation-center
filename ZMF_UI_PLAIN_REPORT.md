# ZMF 前端白话重排 · 段3 合流与验收报告

- 合流目标分支：`client-v2.1-review`
- 起点基线：`3d4439e`（段1 六个提交之上）；纯后端参照提交：`6cb1f51`
- 本地 tag：`zmf-ui-plain`
- 报告日期：2026-12-01
- 范围：只改 `web/js`、`web/css`、`web/index.html` 的显示文案与排版；后端、接口路径、请求/响应字段名、人工判定写入路径均未改。

---

## 1. 提交序列

### 1.1 段1（词典 / 导航 / 页壳 / CSS / 参考页，6 个）

| 短哈希 | 提交信息 |
|---|---|
| `082ca54` | zmf-ui: label dictionary |
| `bc6e8d4` | zmf-ui: grouped navigation |
| `f644718` | zmf-ui: page shell with howto and details |
| `a6a37a2` | zmf-ui: styles |
| `ff96950` | zmf-ui: v2-today |
| `3d4439e` | zmf-ui: pattern spec |

### 1.2 段2 三路（A 每天组 4 + B 准备组 3 + C 成品与高级组 6 = 13 个）

**A 每天组（分支 `plain/a`）**

| 短哈希 | 提交信息 |
|---|---|
| `fbe01e0` | zmf-ui: v2-quota |
| `9b42c75` | zmf-ui: v2-nightrun |
| `34c93ef` | zmf-ui: v2-review |
| `1585869` | zmf-ui: v2-nightrun advanced blocks |

**B 准备组（分支 `plain/b`）**

| 短哈希 | 提交信息 |
|---|---|
| `db7220d` | zmf-ui: v2-world |
| `553fc45` | zmf-ui: v2-workbench |
| `8baf69b` | zmf-ui: v2-atlas |

**C 成品与高级组（分支 `plain/c`）**

| 短哈希 | 提交信息 |
|---|---|
| `be2357c` | zmf-ui: v2-assemble |
| `226252d` | zmf-ui: v2-library |
| `85b1de8` | zmf-ui: v2-publish |
| `4ab5c07` | zmf-ui: v2-compare |
| `4200619` | zmf-ui: v2-nodes |
| `872b1ba` | zmf-ui: plain-final tests |

### 1.3 合流（3 个 merge，均 `--no-ff`，无冲突）

| 短哈希 | 提交信息 |
|---|---|
| `6ad5340` | zmf-ui: merge A 每天组 |
| `42bb9c4` | zmf-ui: merge B 准备组 |
| `0086c7f` | zmf-ui: merge C 成品与高级组 |

### 1.4 段3 整合与回归（2 个）

| 短哈希 | 提交信息 |
|---|---|
| `06ce513` | zmf-ui: integration fixes |
| `2522897` | zmf-ui: plain-all regression tests and compare howto |

> 说明：任务书预估段2 为 12 个提交，实际三路合计 13 个（A 4 / B 3 / C 6），上表按 git 实际记录列出。

---

## 2. 每页改动清单

### 2.1 已改造的 12 个页面

| 视图 id | 实现文件 | 页头标题 | 副标题 | 主要改动点 |
|---|---|---|---|---|
| today | `web/js/views/v2-today.js` | 今天 | 早上先看这页 | 三张大数字卡（待审 / 状态不明 / 明晚计划）改 `v2-bigcard`；主按钮「开始审图」；howto 四条；演示数据页脚。 |
| review | `web/js/views/v2-review.js` | 审图 | 看昨晚的图，标入选、备选、淘汰 | 步骤标签「① 初筛 / ② 细审」（`data-step-tab`）；四态按钮中文 + 快捷键；淘汰原因按钮组；盲审保存前不外露旧配方/新素材 token；howto 五条。 |
| quota | `web/js/views/v2-quota.js` | 明晚跑什么 | 根据审图结果算出每格还要补几张 | 15 格横向网格按决定着色；S1–S6 显示词典中文、原码留 `data-decision`；主按钮「采纳明晚计划」；howto 五条。 |
| nightrun | `web/js/views/v2-nightrun.js` | 夜跑 | 今晚计划、进度和历史 | 三块纵排；「新旧对比实验（高级）」默认折叠，A/B 显示旧配方组/新素材组、`data-arm` 保留；未知项只查询不重发；高级折叠四块；howto 五条。 |
| world | `web/js/views/v2-world.js` | 系列设定 | 定一个系列的画风、光色、场景和 15 格题目 | 下拉旁显缩略图；「锁定」改「固定」并带 hint；五轨勾选网格；主按钮「新建系列」；howto 四条。 |
| create | `web/js/views/v2-workbench.js` | 单张试跑 | 填一格的内容，先出一张看看 | Token 占比改「提示词各部分占比」；警告文案改「主体描述太少，模型容易画成风景」；主按钮「出一张」；howto 五条。 |
| atlas | `web/js/views/v2-atlas.js` | 素材库 | 看图挑画风、光色、构图、场景 | 三页签改名、默认「精选素材」；卡片正面只留图 / 名字 / 入选跑过数字 / 状态标签，其余进详情；复核理由与标可用/试验进详情面板；「锁入当前世界观」改「用到当前系列」；参考库无 button；howto 五条。 |
| assemble | `web/js/views/v2-assemble.js` | 排 15 格 | 把入选图排成一套，定主图和备用 | 15 格卡片网格、主图/备用下拉；技术编号进 `detailsBox`；主按钮「保存排序」；howto 接入页壳。 |
| works | `web/js/views/v2-library.js` | 成品库 | 所有入选和备选的图 | 成品卡片字段白话化；空状态带下一步按钮；操作按钮文案中文；howto 接入页壳。 |
| publish | `web/js/views/v2-publish.js` | 发布登记 | 只记录你已经发过的，这里不会帮你发 | 系列汇总卡 + 登记表单 + 历史表；主按钮「保存登记」；howto 两条。 |
| compare | `web/js/views/v2-compare.js` | 同题换画风 | 同一格内容换 2 到 4 种画风，只看提示词差别，不出图 | 画风多选改为素材库目录生成的复选框网格（`.v2-check-grid` / `.v2-check`），不再手输编号；目录为空时生成对比按钮禁用；howto 两条（段3 补齐）。 |
| nodes | `web/js/views/v2-nodes.js` | 批量编排 | 用流程图批量生成出图单，写入明晚计划草稿 | 五个节点类型中文 + 每句说明；按钮「预览数量」「写入草稿（不开跑）」；howto 接入页壳。 |

### 2.2 明确未改的页面（机械证据见第 7 节）

| 文件 | 页面 | 状态 |
|---|---|---|
| `web/js/views/v2-motion.js` | 动态化台 | 一行未动，仅导航归入「成品」组。 |
| `web/js/views/canvas.js` | 自由画布 | 一行未动，仅导航归入「高级」组。 |
| `web/js/views/palette.js`（及 `web/js/palette.js`） | palette | 一行未动。 |

---

## 3. 改过的既有测试断言清单

**无。**

本次改造未改写任何既有测试的业务断言或显示文字断言；所有新增断言均位于新建测试文件（`plain-daily.test.js` / `plain-prepare.test.js` / `plain-final.test.js` / `plain-all.test.js`）与段1 新建的 `zmf-labels.test.js`。`git diff --name-only 6cb1f51..HEAD -- "web/**/*.test.js"` 列出的文件中，没有任何一个是在既有测试文件上做删除/修改式断言替换。

---

## 4. 词典键总数

- `LABELS` 键总数：**98**（`Object.keys(LABELS).length`，node 实测）。
- 段3 整合补入的 7 个键：

| 键 | 统一中文 | 悬停说明 |
|---|---|---|
| `composition` | 构图 | 主体放哪、占多大 |
| `light` | 光色 | 光从哪来、什么颜色 |
| `environment` | 场景 | 在什么地方 |
| `background` | 场景 / 背景 | 画面铺底的地方与底色 |
| `封面` | 封面 | 第 1 格是封面，上下留白要比中间多 |
| `收尾` | 收尾 | 第 15 格是收尾，和封面呼应，上下留白要比中间多 |
| `方图` | 方图 | 正方形构图 |

补键同步在 `web/js/zmf-labels.test.js` 增加 `INTEGRATION_KEYS` 断言（只加不改原有断言）。

---

## 5. 未完成项与原因

1. **夜跑历史表的 per-plan 汇总字段**：历史表「审了几张 / 入选 / 备选 / 主要淘汰原因」一列，后端响应体目前没有按计划（per-plan）返回这些汇总值，前端暂以占位呈现，未伪造数字；待后端补字段后再接。
2. **配额逐格改数无接口**：明晚跑什么页逐格调整张数缺少对应写接口，前端未提供改数入口。
3. **素材库第二层五类未做独立二级页签**：素材库当前只有「全部旧素材 / 精选素材 / 只看不用」三页签；五类素材（画风 / 光色 / 构图 / 场景 / 主体）的独立二级页签未做。
4. **画风复核写操作保留在列表内联面板**：因既有测试锁定了现有交互口径，复核理由填写与「标为可用 / 试验」未迁入独立弹窗，仍在详情面板内联完成。
5. **光色 / 构图 / 场景 / 主体轨无只读接口**：这些素材轨缺少只读目录接口，前端按口径诚实提示「该类还没有素材」，不补假数据。
6. **服饰规则无素材轨**：服饰规则目前没有对应素材轨道，未在素材库中单列。
7. **compare 画风多选依赖素材库目录**：目录为空时「生成对比」按钮禁用，不允许手输编号凑数。
8. **段2 漏补的 compare howto**：`v2-compare.js` 段2 未传 howto 步骤，段3 已按方案 5.11 补齐两条（见提交 `2522897`）。

---

## 6. 测试与后端结论

### 6.1 前端（node）

- 命令：`node --test web/js/*.test.js web/js/views/*.test.js`（PowerShell，仓库根目录）
- 最终结果：**tests 142 / pass 142 / fail 0 / skipped 0**。
- 增量核对：合流后基线 137（118 基线 + A 5 + B 6 + C 8），段3 整合补 1 条词典断言、`plain-all.test.js` 补 4 条，最终 142，fail 为 0，满足「总数 ≥ 137、fail 必须 0」。
- 证据落盘：`handoff/ui-plain-test.txt`（含 node 与 go 两份最终汇总）。

### 6.2 后端（go）

- 命令：`go test -count=1 ./...`
- 除下列两处**既有失败**外，其余包全部 `ok`。两处均与本次前端改动无关，**未修、不在本次范围**：

| 包 | 失败测试 | 报错 | 复现说明 |
|---|---|---|---|
| `internal/server` | `TestV2SeriesH3AndNightRunIntegration` | `v2_integration_test.go:217: create mock clip failed: 422 {"code":"h3_primary_required","error":"H3 只接受人工主选图片"}` | 已在纯后端提交 `6cb1f51` 上用独立 worktree 复现；本次 `internal/` 零改动。 |
| `internal/zmf/catalog` | `TestSlotAndReasonAssetsMatchContracts` | `assets_test.go:150: reason map has 16 entries` | 同上，`6cb1f51` 已复现；本次零改动。 |

- **零改动证明**：`git diff 6cb1f51..HEAD -- internal/` 输出为空（0 个文件）。
- 本次未新增任何依赖，未使用 `t.Skip` / `test.skip`。

---

## 7. 未改范围的机械证据

- 命令：`git diff 6cb1f51..HEAD -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js web/js/palette.js`
- 结果：**无输出**（四个路径均零改动）。
- 结论：动态化台、自由画布、palette 与改前源码逐字节一致；因源码零改动，浏览器渲染结果与改前像素级一致（未另存改前截图做像素比对）。

---

## 8. 方案七.8 人工验收清单 a–g 逐条状态

> 标注口径：`已实测` 给出具体命令 / 断言 / 截图路径；`未目视验证` 写明原因。DOM 级实测均由 `web/js/views/plain-all.test.js` 与段2 三个 `plain-*.test.js` 在 node 桩环境下执行。

### a. 左栏四组、组名可见、「高级」默认折叠
**已实测（DOM + 截图）。**
- 截图：`handoff/ui-plain-shots/today.png` 左栏可见「每天 / 准备 / 成品 / 高级」四组小标题，「高级」默认收起。
- 源码：`web/js/app.js` `NAV_GROUPS`，`advanced` 项 `collapsed: true`，展开态记 `localStorage["nav-advanced"]`。
- DOM 断言：`plain-all.test.js` 结构测试遍历 12 页，断言根节点 `data-plain-view` 与视图一致。

### b. 每页页头三行齐全，「这页怎么用」首次展开、收起后记住
**部分已实测。**
- 截图：`today.png` 页头见标题「今天」、副标题「早上先看这页」、行动行「你现在该做：审图，有 92 张待审」三行；howto 面板默认展开，右上角「收起」按钮在位。
- DOM 断言：`plain-all.test.js` 结构测试断言 12 页均存在 `data-howto="1"` 面板。
- 未目视验证：收起后写入 `localStorage["zmf-howto-<helpKey>"]` 并在下次访问记住的行为，未在浏览器逐页点击验证（代码路径见 `v2-ui.js` `buildHowto`）。

### c. 右上角无 MOCK/REAL 徽标；演示模式页脚有「当前为演示数据」
**已实测（DOM + 截图）。**
- 截图：`today.png` 页头无 MOCK 合同模式 / REAL API 徽标；页脚有「当前为演示数据」（`data-demo-banner="1"`）。
- DOM 断言：`plain-all.test.js` c 项遍历 12 页，断言文本不含 `MOCK 合同模式`、`REAL API`、`FTS5`、`krea2_refine`、`moss_base`、`catalog_mode`。

### d. 审图页：初筛看不到编号，保存后按 Tab 看到「旧配方 / 新素材」
**未目视验证（原因：静态截图服务器无后端，`/api/zmf/review/queue` 返回 404，review 截图主体为「页面数据加载失败」占位，队列卡片未渲染，初筛编号与保存后 Tab 均无法在浏览器目视确认）。**
- DOM 级已实测：`plain-all.test.js` d 项断言审图页保存前 DOM 不含 `ZR2-`、`ST-SG-`、`legacy_recipe`、`catalog_mode`、`recipe_id`、`template_id`；既有 `v2-review.test.js` 盲审断言在全量 node 测试中通过。

### e. 明晚跑什么：15 格有颜色，底部一个主按钮
**部分已实测。**
- 截图：`quota.png` 见 15 格卡片按决定着色（绿色「不用补」、红色「要补 1 张」、黄色「要补 3 张」等）。
- 主按钮「采纳明晚计划」位于折叠线以下，未截入本屏；DOM 断言：`plain-all.test.js` b 项断言每页 `.btn-primary` 数量 ≤ 1。

### f. 素材库：默认「精选素材」，卡片正面只有图 / 名字 / 数字 / 状态；待确认点详情填理由标为可用
**部分已实测。**
- 截图：`atlas.png` 左侧页签「精选素材」默认选中；目录为空，卡片未渲染，正面字段无卡片可目视。
- DOM 断言：`plain-prepare.test.js` 断言精选卡片正面文案与「用到当前系列 / 详情」按钮；复核理由占位「为什么可用（至少 4 字）」、「标为可用 / 标为试验」按钮在位；参考库整页 0 个 button。

### g. 动态化台、自由画布与改前完全一致
**已实测（机械证据）。**
- 命令与结果见第 7 节：`git diff 6cb1f51..HEAD -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js web/js/palette.js` 无输出；`internal/` 零改动。
- 说明：未做改前/改后浏览器像素级比对（无改前快照），结论基于源码零改动。

---

## 9. 截图清单（绝对路径）

目录：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main\handoff\ui-plain-shots\`

| 页面 | 文件 | 目视结论 |
|---|---|---|
| 今天 | `today.png` | 四组导航、页头三行、howto 展开、演示页脚、三张大数字卡、唯一主按钮均可见。 |
| 审图 | `review.png` | 页头 / howto / 演示页脚可见；队列主体 404 占位，卡片未渲染（见 d 项）。 |
| 明晚跑什么 | `quota.png` | 15 格着色可见；主按钮在折叠线以下（见 e 项）。 |
| 素材库 | `atlas.png` | 默认精选素材页签、howto、空状态可见；目录为空无卡片（见 f 项）。 |

截图方式：本机 Edge 无头模式（`--headless=new --disable-gpu --virtual-time-budget=8000`），静态文件由临时目录内的 node 服务器提供，临时服务器与 profile 均不在仓库内、未提交。
