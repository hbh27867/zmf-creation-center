# ZMF_UI_PLAIN_SPEC — 段2 页面改造施工规范

本文件是段2 三路（A 每天 / B 准备 / C 成品与高级）并行改页面的唯一施工依据。
段1 已交付：词典、分组导航、页壳组件、基础样式、今日页样板。段2 只按本规范改各自负责的页面，不碰冻结共享文件。

## 1. 文件地图

### 1.1 冻结共享文件（段2 一律不许改）

| 文件 | 用途 | 段2 缺东西怎么办 |
|---|---|---|
| `web/js/zmf-labels.js` | 术语词典 `LABELS` / `t` / `hint` / `info` | 缺术语键或悬停说明，回传段1 补，不在页面里自造同义词 |
| `web/js/views/v2-ui.js` | 页壳与通用组件（`pageShell` / `section` / `field` / `empty` / `art` / `statusBadge` / `runButton` / `errorPanel` / `seriesPicker` / `modalForm` / `detailsBox` / `formatTime` / `progress` / `planCounts` / `inputValue` / `checkValue`） | 缺组件回传段1 补，不在页面文件里复制一份 |
| `web/js/app.js` | 路由表 `VIEWS`、四组导航、角标加载 | 不改 |
| `web/css/v2.css` | 段1 追加的全部基础样式 | 缺样式回传段1 追加，不在页面 `<style>` 或其它 css 里补 |
| `web/js/v2-api.js` | 接口封装、`statusLabel`（已纯中文）、`isUnknownStatus` | 不改接口路径、请求/响应字段名、localStorage 键名 |
| `web/index.html` | 顶栏与骨架 | 不改 |

### 1.2 段2 可改的页面（按三路分组）

| 路 | 视图 id | 页面新名 | 实现文件 | 方案小节 |
|---|---|---|---|---|
| A | review | 审图 | `web/js/views/v2-review.js` | 5.2 |
| A | quota | 明晚跑什么 | `web/js/views/v2-quota.js` | 5.3 |
| A | nightrun | 夜跑 | `web/js/views/v2-nightrun.js` | 5.4 |
| B | world | 系列设定 | `web/js/views/v2-world.js` | 5.5 |
| B | create | 单张试跑 | `web/js/views/v2-workbench.js`（`create.js` 仅转发到 `renderWorkbench`） | 5.6 |
| B | atlas | 素材库 | `web/js/views/atlas.js` → `web/js/views/v2-atlas.js` | 5.7 |
| C | assemble | 排 15 格 | `web/js/views/v2-assemble.js` | 5.8 |
| C | works | 成品库 | `web/js/views/works.js` → `web/js/views/v2-library.js` | 5.9 |
| C | publish | 发布登记 | `web/js/views/v2-publish.js` | 5.10 |
| C | compare | 同题换画风 | `web/js/views/v2-compare.js` | 5.11 |
| C | nodes | 批量编排 | `web/js/views/v2-nodes.js` | 5.12 |

### 1.3 绝对冻结（一行不动）

- `web/js/views/v2-motion.js`（动态化台）、`web/js/views/canvas.js`（自由画布）、`web/js/views/palette.js`。
- 后端 Go 代码、接口路径、请求体/响应体字段名、既有 localStorage 键名。
- 人工判定写入路径（selected / backup / verdict 怎么写回后端不变，只改显示文字）。

## 2. 每页改造五步固定套路

每个页面都按 a–e 走一遍，样板见 `web/js/views/v2-today.js`（段1 已完成的「今天」页）。

**a. 页头三行 + 怎么用**
调用 `pageShell(container, 标题, 一句话副标题, actions, options)`：

```js
import { pageShell } from "./v2-ui.js";

const root = pageShell(container, "审图", "看昨晚的图，标入选、备选、淘汰", [
  /* 页头右侧按钮，可选 */
], {
  doing: "第 1 步：初筛，86 张剩 32 张",   // 没有动态行动项就传 ""，该行不渲染
  howto: [                                 // 3–6 条，用「你」开头的句子，照方案原文
    "初筛：粗看，像的就按空格，不用想理由。",
    "细审：同一格的图排一起，挑最好的按 1，备用按 2，其余按 3 并点一个原因。",
  ],
  helpKey: "review",                       // = 视图 id，见 §5
});
```

- 标题、副标题、doing、howto 文案照方案第五节原文，不要自己改写。
- `pageShell` 会自动写 `data-plain-view="<helpKey>"`。

**b. 状态词 / S 码 / 术语一律走词典**

```js
import { t, hint, info } from "../zmf-labels.js";

el("span", null, t(selectedItem.verdict));   // 入选 / 备选 / 淘汰
el("span", { title: hint("selected") }, info("selected"));
```

- 英文状态词一个不留；按钮名、标签名、列名与词典中文保持一致。
- S1–S6 显示词典中文（`t("S1")` …），原码保留在 `data-decision` 属性供测试。
- 未知键：`t()` 回退原键本身并只警告一次，不抛错；页面代码不要依赖回退值做判断。

**c. 技术编号折进详情**

card_id、task_id、sha256、workflow 哈希、Spec 原文、编译后提示词，一律放进 `detailsBox`：

```js
import { detailsBox } from "./v2-ui.js";

detailsBox("详情", [
  ["卡片编号", item.id],
  ["素材版本", item.source_sha256 || "—"],
]);
```

默认收起，不摆在卡片正面。

**d. 一页一个主按钮**

- 每页只有一个 `btn-primary`，就是方案指定的那个动作；其余全是普通 `btn`。
- 主按钮加 `data-primary="1"` 供测试识别。
- 页壳末尾有开发期自检：多于一个主按钮时 `console.warn` 并把多余的降级为普通按钮（不抛错），但页面代码仍应主动保证只有一个。

**e. 空状态带下一步按钮**

```js
import { empty } from "./v2-ui.js";

empty("还没有系列。先去『系列设定』建一个", {
  label: "去系列设定",
  onClick: () => ctx.go("world"),
});
```

不要写光秃秃的「暂无」。

## 3. data-* 属性约定（测试用，不许改名）

| 属性 | 取值 | 写入位置 |
|---|---|---|
| `data-plain-view` | 视图 id（today/review/…） | `pageShell` 自动写在 `.v2-page` 根节点 |
| `data-decision` | S1–S6 原码 | 配额/决定卡片上，中文决定走 `t()`，原码留此属性 |
| `data-arm` | `A` / `B` | 新旧对比实验条目；显示文案用 `t("A 臂")` / `t("B 臂")` |
| `data-details` | `"1"` | `detailsBox` 根节点（组件已写） |
| `data-howto` | `"1"` | 怎么用面板根节点（组件已写） |
| `data-demo-banner` | `"1"` | 演示模式页脚小字（组件已写） |
| `data-step-tab` | 步骤标识（如 `triage` / `review`） | 顶部步骤标签（初筛 / 细审） |
| `data-primary` | `"1"` | 本页唯一主按钮 |

## 4. 词典用法与文案口径

### 4.1 导入

视图文件在 `web/js/views/` 下：

```js
import { LABELS, t, hint, info } from "../zmf-labels.js";
```

### 4.2 允许直接写中文字面量的只有

- howto 步骤句子、doing 行动句、一次性说明文字（方案里给的白话句子）。

### 4.3 必须走词典或与词典中文一致的

- 一切状态词（入选/备选/淘汰/可用/待确认/试验/停用/待审/加审/…）。
- 一切术语（系列、第 N 格、出图单、候选图、画风、光色、构图、场景、主体、…）。
- 按钮名与标签名。

### 4.4 未知键回退规则

`t(key)`：命中返回 `zh`；未命中返回原键字符串本身，`console.warn` 一次，绝不返回 `undefined`、绝不抛错。`hint(key)` 未命中返回 `""`。`info(key)` 产出带 `ⓘ` 与 `title=hint` 的 `span`。

## 5. helpKey 命名规则

`helpKey` = 视图 id，与导航项一致：

`today` · `review` · `quota` · `nightrun` · `world` · `create` · `atlas` · `assemble` · `works` · `publish` · `compare` · `nodes`

收起态持久化键为 `localStorage["zmf-howto-<helpKey>"]`，值为 `"closed"`；页头「？怎么用」只展开面板，不改写该标记。

## 6. 测试写法

### 6.1 硬规则

- 段2 每路**只新增一个**测试文件：`web/js/views/plain-<组名>.test.js`（组名如 `daily` / `prepare` / `final`）。
- 禁止新建其它测试文件；禁止改既有测试的业务断言。
- 不装 jsdom、不 `npm install`；沿用 `web/js/views/v2-review.test.js` 的「纯函数断言 + 极简 `document` 桩」写法。需要 DOM 桩时照 `v2-atlas-catalog.test.js` 顶部的 `StubNode` / `StubText` 抄。
- 不加 `t.Skip` / `test.skip`。

### 6.2 断言模板

```js
import assert from "node:assert/strict";
import test from "node:test";

// 1. 本页主按钮 ≤ 1（渲染后在根节点内统计 .btn-primary）
test("<组> 页面主按钮不超过 1 个", () => {
  // 用既有桩渲染目标视图，统计 root.querySelectorAll(".btn-primary").length <= 1
});

// 2. 禁词扫描：渲染文本不得出现下列英文/技术词
const FORBIDDEN = ["MOCK 合同模式", "REAL API", "FTS5", "krea2_refine", "moss_base", "catalog_mode"];

test("<组> 页面无英文状态词与技术禁词", () => {
  // 遍历渲染产物的文本，逐条断言 FORBIDDEN 不出现
});

// 3. 本组关键文案存在（照方案小节列 2–4 条）
test("<组> 关键白话文案在位", () => {
  // 断言标题 / 主按钮 / 关键标签与方案一致
});
```

### 6.3 审图页附加盲审红线

保存前 DOM 文本不得出现：`catalog_mode`、`recipe_id`、`template_id`、`ZR2-`、`ST-SG-`、`legacy_recipe`。既有 `v2-review.test.js` 的盲审断言继续通过，不得破坏。

## 7. 运行命令与自检口径

```powershell
Set-Location <repo>
node --test web/js/*.test.js web/js/views/*.test.js
```

- 基线 111 条全绿；段1 新增词典测试后为 118 条。段2 合流后总数只增不减，`fail` 必须为 0。
- 后端自检（段3 合流时跑一次）：
  `& "C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe" test -count=1 ./...`
- 每路提交前自查：
  1. 本页页头三行齐全，howto 首次展开、收起后记住；
  2. 无英文状态词，技术编号都在详情里；
  3. 只有一个主按钮且带 `data-primary="1"`；
  4. 空状态带下一步按钮；
  5. 没改冻结文件、没动接口与字段名、没加新运行时依赖。

## 8. 提交口径

- 纯本地提交，不 push、不开 GitHub issue。
- 提交信息格式：`zmf-ui: <视图名>`（每页一个提交）。
- 段2 三路各自在独立 git worktree 施工，绝不共用同一工作树改页面；合流由段3 串行完成。
