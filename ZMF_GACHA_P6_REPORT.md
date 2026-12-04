# ZMF 抽卡改造 P6 阶段报告（三页前端）

> 阶段：P6 · tag `zmf-gacha-p6` · 规格：`ZMF 创作中心最终施工方案.md` P6 章节

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| 分支 | `client-v2.1-review` |
| 开工 HEAD | `d230d6a`（tag `zmf-gacha-p5`） |
| 开工工作树 | 干净 |
| 前端基线 | `node --test web/js/*.test.js web/js/views/*.test.js` = **161 pass / 0 fail** |
| 后端基线 | `go vet ./...` 零输出；`go test -count=1 ./...` 38 包 ok / 0 FAIL |

---

## 2. 改动清单

```
$ git status --porcelain
 M web/js/app.js
 M web/js/zmf-labels.js
?? web/js/views/gacha.js
?? web/js/views/gacha.test.js
```

| 文件 | 行数 | 性质 |
|---|---|---|
| `web/js/views/gacha.js` | 162 | 新增：三页渲染 + 导航表 + 纯函数 |
| `web/js/views/gacha.test.js` | 160 | 新增：6 条测试 |
| `web/js/app.js` | +6 / -0 | 改：import、VIEWS 三项、NAV_GROUPS 一组 |
| `web/js/zmf-labels.js` | +18 / -0 | 改：新增 18 个词条 |

`git diff --stat`：

```
 web/js/app.js         | 6 ++++++
 web/js/zmf-labels.js  | 18 ++++++++++++++++++
 2 files changed, 24 insertions(+)
```

---

## 3. 本阶段专有内容

### 3.1 三页职责（一页一件事）

| 页 | id | 主按钮 | 内容 | 空状态 |
|---|---|---|---|---|
| 抽卡 | `gacha` | 抽一批 | 一批卡片平铺；有卡时显示来源行与系列·景别 | 「还没有卡」+「先抽一批，看看有没有喜欢的」 |
| 看图 | `look` | 喜欢，收进卡池 | 大图舞台 + 来源行（**只读**，明写「只读，不能改」） | 「还没有选中的图」+「从卡池里点一张进来看」 |
| 卡池 | `pool` | 抽一批 | 看过的正常显示；**没看过的加 `is-blurred` 且不渲染内容** | 「卡池还是空的」+「喜欢过的图会出现在这里」 |

### 3.2 导航

新增第一组导航「抽卡」，恰好三个入口：`抽卡 / 看图 / 卡池`（`GACHA_NAV`，`app.js` 的 `NAV_GROUPS` 以 `items: GACHA_NAV` 引用）。原「每天 / 准备 / 成品 / 高级」四组保持不变。

### 3.3 防剧透设计（`is-blurred`）

`splitCards(cards)` 按 `viewed` 分流；`renderPool` 先渲染看过的，再渲染没看过的模糊占位。模糊卡**只输出「点开看看」**，不输出 `render_line`、不输出系列名——测试 `TestRevealBlur` 明确断言模糊卡文本中不含被遮内容（`老船工`）。

### 3.4 文案

全部走 `t()`，新增 18 个词条（抽卡 / 看图 / 卡池 / 抽一批 / 还没有卡 / 这张的来源 / 只读，不能改 / 点开看看 / 未分系列 / 未知景别 等）。`t()` 对缺键回退原键并只告警一次，因此词典缺失不会白屏。

### 3.5 数据来源

三个 `render*Page` 包装调用 `GET /api/zmf/pool/cards`，失败时降级为空列表（渲染空状态，不抛错、不弹错误框）。**纯渲染函数不取数**，所以测试无需打桩网络。

---

## 4. 测试结果

命令原文与退出码：

```
$ node --test web/js/views/gacha.test.js
ok 1 - 导航恰好三个入口：抽卡 / 看图 / 卡池，且已接进 app.js
ok 2 - 抽卡页文案全中文，且每页只有一个主按钮
ok 3 - 空卡池给出空状态提示，不渲染卡片
ok 4 - 看图页显示这张的来源行，并标明只读
ok 5 - 卡池里没看过的卡保持模糊，且不泄露内容
ok 6 - 三页渲染结果都不出现技术编号
# tests 6
# pass 6
# fail 0
exit code 0
```

| ID | 测试 | 结果 | 锁定行为 |
|---|---|---|---|
| T-P6-01 | 导航恰好三个入口：抽卡 / 看图 / 卡池，且已接进 app.js | PASS | `GACHA_NAV` 三项且 `app.js` 真的引用（读源码断言 `items: GACHA_NAV` 与三条 VIEWS 注册） |
| T-P6-02 | 抽卡页文案全中文，且每页只有一个主按钮 | PASS | 无连续 3 个以上英文字母；`.btn-primary` 恰好 1 |
| T-P6-03 | 空卡池给出空状态提示，不渲染卡片 | PASS | 空状态文案 + `.gacha-card` 计数为 0 |
| T-P6-04 | 看图页显示这张的来源行，并标明只读 | PASS | 来源行原样出现 + 「只读，不能改」 |
| T-P6-05 | 卡池里没看过的卡保持模糊，且不泄露内容 | PASS | `is-blurred` 恰好 1，模糊卡不含被遮内容 |
| T-P6-06 | 三页渲染结果都不出现技术编号 | PASS | 六个禁词在三页文本中均不出现 |

全量门禁：

```
$ node --test web/js/*.test.js web/js/views/*.test.js
# tests 167
# pass 167
# fail 0
exit code 0

$ ...\go.exe vet ./...
exit code 0，零输出

$ ...\go.exe test -count=1 ./...
exit code 0，38 包 ok，0 FAIL
```

**167 = 基线 161 + 本阶段 6**，既有前端测试一条未改。

**负向验证**：把 `cardTile` 的 class 恒定为 `gacha-card`（去掉 `is-blurred` 分支），`卡池里没看过的卡保持模糊` 立即 `not ok`（5 pass / 1 fail），已还原并复跑 167 全绿。

---

## 5. 跨阶段复跑

| 复跑对象 | 命令 | 结果 |
|---|---|---|
| 全量前端（含 P0–P5 无关但同仓） | `node --test web/js/*.test.js web/js/views/*.test.js` | 167 pass / 0 fail |
| 全量后端（P0–P5 全部包） | `go test -count=1 ./...` | 38 包 ok / 0 FAIL |
| P0 七条（nightrun 包内） | 含在上面的全量里 | 全绿 |
| P1/P3.5 十四条（gene 包内） | 含在上面的全量里 | 全绿 |
| P3 十二条（director） | 含在上面的全量里 | 全绿 |
| P4 十四条（geneengine） | 含在上面的全量里 | 全绿 |
| P5 十四条（nightrun） | 含在上面的全量里 | 全绿 |

---

## 6. 红线机械核验

```
$ git diff --name-only -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js
（空）

$ git diff --name-only -- internal/zmf/compile go.mod go.sum
（空）

$ grep -rn "t.Skip" web/js/views/gacha.test.js
（无匹配）

$ grep -rn "catalog_mode\|recipe_id\|template_id\|ZR2-\|ST-SG-\|legacy_recipe" web/js/views/gacha.js
（无匹配）
```

- 三份动态化/画布文件零改动。
- `internal/zmf/compile/` 与 `go.mod` / `go.sum` 零改动。
- 既有前端测试一条未改（167 中 161 条原样通过）。
- 每页 `.btn-primary` 恰好 1（三页三条断言）。
- 未占用 3415 端口。

---

## 7. 偏差与未完成项

1. **【重要】后端路由未挂载**。三页取数走 `GET /api/zmf/pool/cards`，但 P0–P5 的 `XxxAPI.Register(mux)` **尚未挂到 `internal/server` 的真实 mux 上**。仓库既有做法也是如此（`NightRunAPI` 自带 `Register`/`Handler`，但全仓 `grep registerNightrun` 零匹配），即"接口可独立挂载、由集成方接线"。后果：**三页目前只能在测试里渲染，真实运行时会拿到空列表并显示空状态**。这是 P6 之后必须补的一步，不属于前端缺陷。
2. **看图页没有真实图片**。`gacha-stage-frame` 目前是空容器，未接 `<img src>`：一是因为卡池卡的图片地址字段在 P2 的 sidecar 里有、但列表接口未返回；二是接真实图片需要处理鉴权与本地路径。列为未完成项。
3. **抽卡页「抽一批」只渲染按钮，未绑定点击行为**。点击后该调用哪个接口（创建计划？直接提交？）规格未定义，本阶段不臆造。按钮是纯 UI 占位，属未完成项。
4. **导航放在第一组**。规格只说"三页抽卡产品"，未规定导航位置。本阶段把「抽卡」组放在最前，理由是这三页是产品主入口；若产品要求保留原四组顺序，把该组移到末尾即可，不影响测试（测试只断言 `GACHA_NAV` 三项与 `app.js` 的引用关系，不断言组顺序）。
5. **`viewed` 字段来源未接线**。`splitCards` 依赖 `card.viewed`，但 P2 的 `zmf_pool_cards` 没有该列。当前取值来自接口返回；若接口不返回，全部卡会被判为"没看过"而全部模糊。需在后续阶段明确"看过"的判定口径（建议：进入看图页即记一次浏览）。
6. **`series_name` / `shot` 为可选字段**，缺失时回落「未分系列」「未知景别」，不报错。
7. **测试用轻量 DOM 桩而非 jsdom**，沿用仓库既有做法（`plain-all.test.js`），不新增依赖。桩不支持 CSS 布局断言，因此"模糊"只验证 class 与文本隔离，不验证视觉模糊效果。
8. **未做响应式与深色主题适配**：只用了既有 `v2-page` / `btn-primary` 类，未新增样式表。

---

## 8. 下一阶段前置条件（收尾清单）

1. 编排者提交（`zmf: gacha P6 three gacha pages and nav`）并打 tag `zmf-gacha-p6`。
2. **补接线**：把 P0–P5 的 API 注册进 `internal/server` 的真实 mux，并给三页的 `/api/zmf/pool/cards` 提供真实数据。这是三页真正可用的前提（第 7 节第 1 条）。
3. **补 `viewed` 口径**（第 7 节第 5 条），否则卡池全模糊。
4. 补看图页真实图片与抽卡按钮行为（第 7 节第 2、3 条）。
5. 人工过一遍三页：空状态、单主按钮、无技术编号、模糊不泄露。
6. 全部 8 个 tag 齐备后按运行手册第 11 节做次日复核。
