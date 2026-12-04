# ZMF 抽卡 · 真机首跑修复报告

> 给接手方的一页纸。日期 2026-12-04 · 分支 `client-v2.1-review` · tag `zmf-gacha-p8`
> 背景：P8（真机首跑修复包）已落盘并通过独立验收，随后在**真实机器**上首跑，暴露 3 个 P8 之前没覆盖的问题。本报告只讲这 3 个。

---

## 0. 结论

| 项 | 状态 |
|---|---|
| 抽卡三页（抽卡 / 看图 / 卡池）空白 | **已修** |
| 审图页报「真实后端当前接口不支持 POST /api/zmf/review/session/start」 | **已修** |
| 卡池数据取不到（字段名错） | **已修** |
| 启动预检 block（`Image Comparer (rgthree)` 缺输入名） | **已修**（改冻结工作流，见 §2） |
| 前端测试 | 179 / 179 pass |
| 仓库落点 | tag `zmf-gacha-p8`，工作树干净，**未 push** |

---

## 1. 三页空白 + 审图报错 + 卡池无数据

### 现象

真机打开 `http://127.0.0.1:18520/`：

- 抽卡 / 看图 / 卡池 三页主内容区**完全空白**（导航正常、页面框架正常、就是没内容）
- 审图页显示错误卡片：`真实后端当前接口不支持 POST /api/zmf/review/session/start`
- 设置页「AI 服务」区块**正常**，Base URL / Model / 密钥已保存

### 根因（三个独立问题）

**① 渲染函数没有挂到容器上 —— 三页空白的直接原因**

`web/js/app.js` 的 VIEWS 约定是：

```js
const renderer = VIEWS[currentView] || renderHome;
await renderer(main, ctx, currentParams);   // 返回值没人处理
```

也就是说**渲染函数必须自己往 `main` 里 `appendChild`**，只 `return node` 页面就是空的。

而这四个包装函数全都只 `return node`：

- `renderGachaPage` / `renderLookPage` / `renderPoolPage`（`web/js/views/gacha.js`）
- `renderReviewPage`（`web/js/views/gacha-review.js`）

这是 **P6 就存在的接线缺口**：P6 的测试直接调纯渲染函数（`renderGacha` / `renderLook` / `renderPool` / `renderReview`）断言 DOM，所以测试全绿；但**从没验证过 Page 包装函数真的挂进了 app.js 的容器**。P7 只验了后端 29 条路由连通，也没验这个。P8 任务四加了导航入口，同样没碰渲染接线。

**② `createReviewSession()` 默认用 `v2Api`，real 模式会抛错 —— 审图报错的直接原因**

`web/js/v2-api.js` 的 `createV2RealStore.request` 对白名单之外的 `/api/zmf/*` 路由直接抛：

```js
throw notSupported(`真实后端当前接口不支持 ${m} ${route}`);
```

审图的四条路由（`/api/zmf/review/session/start`、`/judge`、`/undo`、`/session/end`）都不在白名单里，所以一进审图页就抛错。

`gacha.js` 里我加的 `defaultClient`（直连 `api()`）就是为了避开这个，但**没同步改 `gacha-review.js`**。

**③ `safeCards()` 读错字段名 —— 卡池拿不到数据**

```js
const payload = await v2Api.request("GET", "/api/zmf/pool/cards");
return Array.isArray(payload?.items) ? payload.items : [];   // ← 后端不返回 items
```

后端 `GET /api/zmf/pool/cards` 的响应体是（`internal/zmf/pool/pool.go` 的 `cardsResponse`）：

```json
{ "cards": [ ... ], "count": 3, "warning": "..." }
```

字段名是 **`cards`** 不是 `items`。所以即使直连成功也永远拿到空数组。

### 修法

| 文件 | 改动 |
|---|---|
| `web/js/views/gacha.js` | 三个 Page 函数签名改成 `(root, ctx, params)`，新增 `mount(root, node)` 把节点挂到容器；`safeCards` 改用 `defaultClient` 直连 + 读 `payload?.cards` |
| `web/js/views/gacha-review.js` | `renderReviewPage` 同样改签名 + append；新增 `defaultClient`（直连 `api()`）；`createReviewSession` 默认 client 从 `v2Api` 改成 `defaultClient` |

**没有改任何既有断言**：纯渲染函数（`renderGacha` / `renderLook` / `renderPool` / `renderReview`）签名与行为完全不变，`createReviewSession` 仍然接受注入 client（测试就是这么用的）。前端测试 **179 / 179 pass**。

---

## 2. 启动预检 block：`Image Comparer (rgthree)` 缺输入名

### 现象

真机启动预检判 **block**，`POST /api/zmf/gacha/plan` 与 `/gacha/run` 回 503 `E_PREFLIGHT_BLOCKED`，抽卡页「开始抽卡」置灰并显示中文原因（P8 设计的预期行为，但首跑被拦住）。

### 根因

冻结工作流（`internal/zmf/profile/assets/default-mj45-v2.api.json`，43 个节点）里节点 `408`（`Image Comparer (rgthree)`）带了一个 `rgthree_comparer` 字段：

```json
"rgthree_comparer": { "images": [
  {"name":"A","selected":true,"url":"/api/view?filename=rgthree.compare._temp_koqde_00001_.png&type=temp&subfolder=&rand=0.33"},
  {"name":"B","selected":true,"url":"...&rand=0.76"} ]}
```

它是**导出工作流时带出来的 UI 预览状态**，不是节点参数：

- 值是**对象**（不是连线、不是字符串），内容是两张 `_temp_` 临时预览图的 URL，本机不存在这些文件
- 本机 ComfyUI 0.45.2 的该类定义里**没有这个字段**（`required` 为空，`optional` 只有 `image_a` / `image_b`）
- **没有任何下游引用节点 408**（它是末端展示节点）

P0 预检（`internal/nightrun/preflight.go`）遍历工作流 inputs 的键，发现这个键不在节点定义里 → 判 block「节点类缺输入名」。

### 修法（4 个文件）

| 文件 | 改动 |
|---|---|
| `default-mj45-v2.api.json` | 删掉节点 408 的 `rgthree_comparer`（只删这一段，其余字节不动） |
| `default-profile.json` | `source.apiSha256`：`92a233d9…` → `0ad3094d…` |
| `internal/server/h_zmf_test.go:251` | 硬编码的同一 hash 字面量同步更新 |
| `docs/product.md` | 校验哈希同步更新 |

**没动** `steps` / `cfg` / `denoise` / LoRA 权重，也没动任何节点连线。43 个节点数不变，节点 408 现在只剩 `image_a` / `image_b` 两个合法连线。

### 验证

- 冻结工作流 vs 真实 `object_info`（3479 个节点类）比对：`block_count` 从 1 降到 **0**
- `profile` / `catalog` / `workflow` / `nightrun` 四包绿
- 排除 `internal/server` 的 42 包全绿 0 FAIL
- 受影响的 `TestZMFWorkflowImportValidatesBeforeWriting` 单跑 PASS

---

## 3. 你需要知道的三件事

### 3.1 冻结工作流是懒释放的

删掉旧副本后 `%APPDATA%\zmf-client\workflows\` 是**空的**，这是正常状态：

```go
// internal/zmf/workflow/workflow.go
func (s *Store) Load() (*Loaded, error) {
    info, err := os.Lstat(path)
    if err != nil {
        if os.IsNotExist(err) {
            if err := s.installDefault(); err != nil { ... }   // ← 文件不存在时自动释放
```

要**有人调一次 `Load()`**（例如 `GET /api/zmf/workflow`）才会把新版写进去。

**抽卡流程不受影响**：夜跑提交用的是 `scheduler.go` 的 `buildSubmit` 构造的最小图（`CLIPTextEncode` ×2 + `EmptyLatentImage` + `KSampler`），不用冻结工作流。冻结工作流只在旧的 zmf 出图链路（`/api/zmf/tasks` 等）里用。

### 3.2 `internal/server` 包在 ComfyUI 运行时全包测试会挂起

该包有测试带 `ComfyURL: "http://127.0.0.1:8188"`。P8 跑门禁时 8188 无服务 → 立刻拒连；真机首跑时 ComfyUI 在跑 → 留下挂起连接 → 最终在 `TestChatGenerateUsesSingleTextLLMCall` 处超时。

**不是代码缺陷**：该测试单跑在我工作树 4.14s PASS、在未改动的 tag worktree 4.03s PASS。

要取干净的全量门禁，需在 **ComfyUI 未运行**时执行。

### 3.3 push 未完成

沙箱拦截外网 HTTPS（TCP 443 到 github.com 通，但 TLS 层被重置）。需要你在沙箱外执行：

```powershell
git push origin client-v2.1-review
git push origin zmf-gacha-p8
```

（其余 8 个 `zmf-gacha-p0..p7` tag 也还没推过。）

---

## 4. 关键位置速查

| 事 | 位置 |
|---|---|
| 渲染约定（必须自己 append） | `web/js/app.js` 的 `const renderer = VIEWS[currentView] \|\| renderHome; await renderer(main, ctx, currentParams);` |
| 三页渲染 + 抽卡按钮行为 + 启动预检阻断条 | `web/js/views/gacha.js` |
| 审图页 + 会话控制器 | `web/js/views/gacha-review.js` |
| v2Api 白名单（不在里面的路由会抛 notSupported） | `web/js/v2-api.js` 的 `createV2RealStore` |
| 冻结工作流 | `internal/zmf/profile/assets/default-mj45-v2.api.json` |
| 工作流身份 hash | `internal/zmf/profile/assets/default-profile.json` 的 `source.apiSha256` |
| 预检的「缺输入名」判据 | `internal/nightrun/preflight.go` 的 `Check` |
| 工作流懒释放 | `internal/zmf/workflow/workflow.go` 的 `Load` / `installDefault` |
| 卡池列表响应体 | `internal/zmf/pool/pool.go` 的 `cardsResponse`（`cards` / `count` / `warning`） |

---

## 5. 阶段报告与验收

- `ZMF_GACHA_P8_REPORT.md` — P8 阶段报告（8 节，含 27 条偏差）
- `ZMF_GACHA_P8_VERIFY.md` — 独立验收报告（PASS，56 条变异 killed 51 / survived 5）
- `handoff/gacha/HANDOFF-P8.md`、`state.json`、`runlog.jsonl` — 机器可读交接
