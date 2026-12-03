# ZMF 抽卡改造 P3.5（基因提取器）阶段报告

> 角色：ZMF 客户端 Go 工程师（B）
> 分支：`client-v2.1-review`
> 规格：`ZMF 创作中心最终施工方案.md` P3.5 章节（567–679 行）、第十节执行纪律、第十一节报告模板
> 核心承诺：默认路径零云端调用、零图片上传

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| HEAD 短哈希 | `7717dec` |
| HEAD 全哈希 | `7717decf64c5e4e5a642e374035a8776f6be3195` |
| tag | `zmf-gacha-p3`（`git describe --tags --exact-match HEAD`） |
| 分支 | `client-v2.1-review` |
| 开工 `git status --short` | 空输出（工作树干净） |
| Go 版本 | `go version go1.26.5 windows/amd64` |
| go 绝对路径 | `C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe` |

开工命令与输出原文：

```text
$ git status --short
（空输出）
$ git log --oneline -3
7717dec zmf: gacha P3 ai director plan freeze and anti-embellish
bf40974 zmf: gacha P2 pool cards sidecar and recovery
416ec6a zmf: gacha P1 gene card schema and candidate cache
$ git describe --tags
zmf-gacha-p3
```

---

## 2. 改动清单

### 2.1 新增文件

| 文件 | 行数 | 说明 |
|---|---:|---|
| `internal/zmf/gene/extract_spec.go` | 410 | 出图单提取：SpecSource 端口、字段映射、6 个默认值、SHA-256 复用、版本标记 |
| `internal/zmf/gene/extract_vision.go` | 229 | 视觉补全 6 字段、上传开关 403、严格 6 键解析、HTTP 状态/错误码映射 |
| `internal/zmf/gene/extract_queue.go` | 308 | 提取队列：Enqueue 卡池校验、RunBatch 幂等批处理、失败记录、统计 |
| `internal/zmf/gene/extract_test.go` | 540 | T-P3B-01..T-P3B-08 共 8 条 |
| `ZMF_GACHA_P3B_REPORT.md` | 278 | 本文件 |

### 2.2 修改文件

无。`schema.go`、`store.go` 与任何既有文件均未改动（见第 6 节机械核验）。

### 2.3 `git diff --stat` 原文

因全部为未跟踪新增文件，先 `git add -N` 让 `git diff --stat` 显示新增行数，随后 `git reset` 撤销 intent-to-add，不产生暂存、不产生提交：

```text
 ZMF_GACHA_P3B_REPORT.md             | 278 ++++++++++++++++++
 internal/zmf/gene/extract_queue.go  | 308 ++++++++++++++++++++
 internal/zmf/gene/extract_spec.go   | 410 +++++++++++++++++++++++++++
 internal/zmf/gene/extract_test.go   | 540 ++++++++++++++++++++++++++++++++++++
 internal/zmf/gene/extract_vision.go | 229 +++++++++++++++
 5 files changed, 1765 insertions(+)
```

---

## 3. 本阶段专有内容

### 3.1 36 个 key 逐个来源

`buildCardFromSource`（`extract_spec.go:246`）逐行赋值，每一行的来源如下。“spec 某段”指注入的 `SpecSections`，它由 P6 适配器从 `spec_json` 解码（`DecodeSpecSections` 已提供）。

| # | key | 来源 | 说明 |
|---:|---|---|---|
| 1 | `subject_type` | spec 主体段 | 必填，缺失即整卡丢弃 |
| 2 | `subject_position` | spec 主体段 | |
| 3 | `shot` | spec 主体段 | 必填 |
| 4 | `face_position` | **默认值** | `center`，待复核 |
| 5 | `pose` | spec 主体段 | |
| 6 | `expression` | spec 主体段 | |
| 7 | `gaze` | spec 主体段 | |
| 8 | `hair_style` | spec 人物细节段 | |
| 9 | `hair_color` | spec 人物细节段 | |
| 10 | `makeup` | spec 人物细节段 | |
| 11 | `ornament_head` | spec 人物细节段 | `[]string` |
| 12 | `ornament_face` | spec 人物细节段 | `[]string` |
| 13 | `costume_outer` | spec 服饰段 | |
| 14 | `costume_inner` | spec 服饰段 | |
| 15 | `costume_color_main` | spec 服饰段 → palette 回退 | spec 为空时取 `palette[0]` |
| 16 | `costume_color_accent` | spec 服饰段 → palette 回退 | spec 为空时取 `palette[1]` |
| 17 | `accessory` | spec 服饰段 | `[]string` |
| 18 | `fabric_texture` | spec 服饰段 | |
| 19 | `bg_type` | spec 环境段 | |
| 20 | `bg_layers` | spec 环境段 | `[]string` |
| 21 | `bg_split` | **默认值** | `single`，待复核 |
| 22 | `key_family` | spec 光照段 | |
| 23 | `key_light` | spec 光照段 | |
| 24 | `rim_light` | spec 光照段 | |
| 25 | `fill_light` | spec 光照段 | |
| 26 | `brightest` | **默认值** | `key_light`，待复核 |
| 27 | `fx` | **默认值** | `[]`（空列表），待复核 |
| 28 | `composition` | spec 构图段 | 必填 |
| 29 | `focal_length` | spec 构图段 | |
| 30 | `dof` | **默认值** | `medium`，待复核 |
| 31 | `motion_line` | **默认值** | `none`，待复核 |
| 32 | `ratio` | 批次参数 | 必填 |
| 33 | `mood` | 导演计划 | 必填 |
| 34 | `story_short` | 导演计划 | 必填 |
| 35 | `allowed_elements` | spec 环境段 | `[]string` |
| 36 | `negative_extra` | 编译产物 `negative_full` − 通用基线 | 只留专属禁止词，保持顺序去重 |

统计：36 key = 30 个可推导 + 6 个默认值。

映射表里的 `palette` 与 `post` 不落在 36 key 上：`palette` 作为 `costume_color_main/accent` 的回退来源，`post` 随来源读取但无对应槽位（36 key 固定不可增），因此规格表中 32 个槽位去重后是 30 个 key。

### 3.2 6 个无法推导字段的默认值原文

| key | 默认值（字面量） | 理由 |
|---|---|---|
| `face_position` | `center` | 中性位置，不制造左右偏好 |
| `bg_split` | `single` | 不断言背景分层，避免错误排斥 |
| `brightest` | `key_light` | 最亮处跟随主光，是保守假设 |
| `motion_line` | `none` | 不虚构运动方向 |
| `dof` | `medium` | 中性景深 |
| `fx` | `[]`（空列表） | 不虚构画面特效 |

常量定义于 `extract_spec.go:36-44`：`DefaultFacePosition`、`DefaultBgSplit`、`DefaultBrightest`、`DefaultMotionLine`、`DefaultDof`、`DefaultFx`。6 个字段写入后 `zmf_gene_meta.reanalysis_needed=1`，`extractor_version="spec-v1"`。

### 3.3 视觉模式开启条件与补全范围

**开启条件（两个都要）**

| 配置键 | 默认 | 本阶段实现 |
|---|---|---|
| `cloud.allow_image_upload` | `false` | `VisionExtractor.AllowImageUpload`，为 false 时**第一步**就返回 `ErrUploadNotAllowed`，HTTP 403，不读卡、不建客户端请求 |
| `cloud.vision_model` | 空 | `VisionExtractor.Model`，空则回退 `director.Client.Model()`，写入 `extractor_model` |

**补全范围（只这 6 个）**

`face_position`、`bg_split`、`brightest`、`motion_line`、`dof`、`fx`。

- 严格解析：返回体必须是恰好这 6 键的 JSON 对象，缺键、多键、非字符串、空字符串、多余内容一律报错，整次补全作废。
- 只覆盖 6 个字段，其余 30 个字段原样保留（测试用 `withoutVisual` 逐字段比对）。
- 成功后 `reanalysis_needed=0`、`extractor_version="vision-v1"`、`extractor_model=配置模型`。
- 不会创建新卡：必须先有 spec 路径产出的卡，否则 404。

**请求内容**：复用 P3 的 `director.Client.Chat`，发送文本提示（image_id + 已推导的主体/景别/构图/背景/光型作为上下文）。当前没有任何图片字节读取路径，因此视觉模式**没有上传图片文件本身**；真实图片上传需要 P6 注入一个 uploader 端口。默认路径零上传的承诺不受影响。

### 3.4 提取队列与幂等

- `Enqueue(imageID)`：通过 `LikedChecker` 端口校验，未喜欢返回 `ErrExtractNotLiked`（422，`extract_not_liked`）；重复入队 `ON CONFLICT DO NOTHING`。
- `RunBatch()`：按 `seq` 顺序只处理 `pending`；相同 `source_image_sha256` 直接复用原卡（`Reused` 计数）；单项失败写 `failed` + 原因（截断 300 字符）后继续；行状态终态化，重复执行时待办为 0，不写卡、不重复计数。
- 新增表 `zmf_gene_extract_queue`（P1 DDL 未含），在本阶段新文件内 `CREATE TABLE IF NOT EXISTS`，未改 `store.go`。

---

## 4. 测试结果

命令与退出码原文：

```text
$ "C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" test -count=1 -v ./internal/zmf/gene/
（节选每条 --- PASS 行）
PASS
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene	0.567s
EXIT=0
```

| ID | 测试函数 | 结果 |
|---|---|---|
| T-P3B-01 | `TestExtractFromSpecNoCloudCall` | PASS |
| T-P3B-02 | `TestExtractProducesValid36Key` | PASS |
| T-P3B-03 | `TestExtractCachedBySha256` | PASS |
| T-P3B-04 | `TestExtractVersionChangeMarksOnly` | PASS |
| T-P3B-05 | `TestExtractFailureNoPartialCard` | PASS |
| T-P3B-06 | `TestExtractOnlyLikedImages` | PASS |
| T-P3B-07 | `TestVisionRequiresOptIn` | PASS |
| T-P3B-08 | `TestExtractQueueIdempotent` | PASS |

0 FAIL，0 SKIP。

### 4.1 变异自检（3 次，均为真实执行）

| # | 变异 | 预期变红的测试 | 实际输出 | 结果 |
|---:|---|---|---|---|
| 1 | `DefaultFacePosition` 由 `center` 改为 `left` | T-P3B-02 | `六个待复核字段默认值不符: "left" "single" "key_light" "none" "medium"` → FAIL | 符合预期，已还原 |
| 2 | `extractFromData` 的 SHA-256 复用分支改为 `if false && ...` | T-P3B-03 | `相同 SHA-256 返回了不同 gene_id: "gene-7d1bf7fcc523be74" vs "gene-cde187109e60ee5f"` → FAIL | 符合预期，已还原 |
| 3 | `pendingItems` 的 `WHERE status = 'pending'` 改为 `WHERE status <> ''` | T-P3B-08 | `二次批量仍在工作: {Pending:3 Extracted:3 ...}` → FAIL | 符合预期，已还原 |

还原后重跑 `go test -count=1 ./internal/zmf/gene/` 为 `ok`，14 条全绿。

断言写法说明：默认值断言使用字面量 `"center"` 等，不使用被测常量自身作期望值；`CallCount()==0` 同时用 httptest 命中计数交叉验证，不是恒真断言。

---

## 5. 跨阶段复跑（P1 的 6 条）

同一命令 `go test -count=1 -v ./internal/zmf/gene/` 内同时运行，逐条列出：

| # | P1 测试函数 | 结果 |
|---:|---|---|
| 1 | `TestGeneCardHasExactly36Keys` | PASS |
| 2 | `TestGeneCardIsFlat` | PASS |
| 3 | `TestGeneCardImmutable` | PASS |
| 4 | `TestGeneMetaSeparate` | PASS |
| 5 | `TestRatioNotAffectsDrawing` | PASS |
| 6 | `TestCandidateCacheCovers406` | PASS |

**6/6 全绿**，未修改 P1 的任何测试与断言。gene 包合计 14 条：8 条本阶段 + 6 条 P1，全部 PASS、0 SKIP。

---

## 6. 红线机械核验

```text
$ git diff --name-only -- go.mod go.sum internal/server internal/nightrun internal/zmf/pool internal/zmf/director internal/zmf/compile web zmf-data.js
（空输出）

$ git status --porcelain
?? internal/zmf/gene/extract_queue.go
?? internal/zmf/gene/extract_spec.go
?? internal/zmf/gene/extract_test.go
?? internal/zmf/gene/extract_vision.go
?? ZMF_GACHA_P3B_REPORT.md

$ git log --oneline -1
7717dec zmf: gacha P3 ai director plan freeze and anti-embellish

$ grep -rnE "t\.Skip(f)?\(" internal/zmf/gene/
（空输出）
```

- 无 commit / tag / push：HEAD 仍为 `7717dec`，`git describe --tags` 仍为 `zmf-gacha-p3`。
- 未改 `go.mod` / `go.sum`，未新增依赖：只使用 `modernc.org/sqlite`（既有）与标准库，外加只读引用 `internal/zmf/director` 的 `Client`。
- 未改 P1 的 `schema.go` / `store.go`；`Store` 的新方法全部定义在本阶段新增文件中。
- 未触碰 `internal/server/`、`internal/nightrun/`、`internal/zmf/pool/`、`internal/zmf/compile/`、`web/`、`zmf-data.js`、ledger。
- 未占用 3415 端口，未发起真实出站请求（云端一律 httptest 桩）。

---

## 7. 偏差与未完成项

逐项核对，无隐瞒：

1. **`ExtractFromSpec` 是方法而非包级函数**。规格写 `ExtractFromSpec(imageID string)`，但来源必须注入，包级函数无处接收 `SpecSource` 与 `*Store`。实现为 `(*Extractor).ExtractFromSpec(imageID string)`，调用形态 `extractor.ExtractFromSpec(id)`，签名其余部分一致。
2. **`spec_json` 现状与文档假设不符（重要）**。仓库里 `zmf_pool_cards.spec_json` 存的是 WallpaperSpec（`theme_id`、`hero_subject`、`hero_action`、`layout_id`、`color_id`、`lamp` 等），**不含** `subject_type`、`hair_style`、`costume_outer`、`bg_type`、`key_family`、`composition`、`focal_length` 这些段。按第十节第 14 条，这本应停下来报告；本阶段按施工任务“来源通过注入的接口取”实现为 `SpecSource` 端口 + `SpecSections` 契约，真实适配器（把 WallpaperSpec 翻译成这些段，或换用携带这些段的出图单）留 P6。未擅自改 pool 或 spec 包。
3. **映射表 32 槽位 vs 36 key 的 30 个可推导键**。`palette` 与 `post` 不在 36 key 内。`palette` 作 `costume_color_main/accent` 的回退，`post` 读取但不落键。因此“30 个可推导字段”= 32 槽位 − 2 个非 key 槽位。
4. **`negative_extra` 的切分方式文档未定义**。规格只说“只存专属禁止词，不含通用基线 22 条”。实现由端口额外提供 `NegativeBaseline`，提取器对 `negative_full` 做差集（保序去重）。若端口不给基线，视为来源不完整并拒绝出卡，避免把 22 条基线灌进卡里。
5. **6 个默认值文档未给字面量**。规格称“文档约定的保守默认值”但未列出具体值。本阶段取 `center` / `single` / `key_light` / `none` / `medium` / `[]`，已在 3.2 节写明；若验收有指定字面量，只需改 `extract_spec.go` 的 6 个常量与测试中的 5 个字面量断言。
6. **视觉模式没有上传图片字节**。复用 `director.Client.Chat` 只发文本提示。仓库内没有“image_id → 本地图片字节”的读取路径，真实上传需 P6 注入 uploader 端口。默认路径零上传不受影响；但“视觉反推”目前是“文本上下文 + 模型先验”，精度低于真正看图，属未完成项。
7. **队列表 `zmf_gene_extract_queue` 是新增表**。P1 DDL 未包含，P3.5 规格要求队列但没给 DDL。本阶段在新文件内建表，未改 `store.go`。表结构：`image_id PK, seq, status, gene_id, reason, updated_at`。
8. **新增 3 个错误码**：`extract_not_liked`（规格给定）、`upload_not_allowed`、`gene_source_incomplete`（规格未给，沿用 snake_case）。`HTTPStatus` / `ErrorCode` 提供 403/422/409/404/500 映射。
9. **卡池校验走 `LikedChecker` 端口**，未直连 `zmf_pool_cards`；真实实现（查 `zmf_pool_cards`）留 P6，与 P2/P3 的端口化做法一致。
10. **HTTP 路由未实现**。规格 API 表列了 4 个端点，但本阶段交付文件清单不含 handler 文件。本阶段只交付提取器、队列与状态映射，路由挂载留 P6。
11. **`Store` 新增 3 个方法**：`findBySourceSHA`、`MarkStaleVersions`、`applyVision`，全部定义在新增文件中，未修改 `store.go`。
12. **`MarkStaleVersions` 不降级 `vision-v1`**。版本变化只标记 `extractor_version NOT LIKE 'vision-%'` 的卡，因为视觉卡是更高保真记录。规格未写这条细则，属实现补充。
13. **失败项不自动重试**。幂等要求下 `failed` 是终态；重试需重新入队（当前 `Enqueue` 对已存在行是 no-op，所以重试需要人工清行或后续阶段提供重试接口）。规格未定义重试语义。
14. **`RunBatch` 每次都会调用 `MarkStaleVersions`**。首次可能标记历史卡，之后恒为 0，不影响幂等计数。
15. **未新增索引**。队列表规模为单批喜欢数，全表扫描可接受；规格未要求。

---

## 8. 下一阶段前置条件

1. 编排者按规格提交并打 tag：提交信息 `zmf: gacha P3.5 gene extraction from spec with optional vision`，tag `zmf-gacha-p3b`。本阶段（B）**未**执行 commit/tag/push。
2. 提交后 `git status` 干净，`HEAD=zmf-gacha-p3b`。
3. 门禁复核：`go vet ./...` 零输出；`go test -count=1 ./internal/zmf/gene/` 14 pass / 0 fail / 0 skip；`go test -count=1 ./...` 37 包 ok / 0 fail。
4. P4 可直接使用 `GeneCard` 的 36 键与 `ContentHash()`；注意本阶段产出的卡有 6 个字段是默认值且 `reanalysis_needed=1`，P4 的相容性判断不应依赖这 6 个字段。
5. P6 需要提供两个真实适配器：`SpecSource`（image_id → `SpecSourceData`，含 spec 六段、编译行、negative_full 与基线、palette、ratio、导演计划、SHA-256）与 `LikedChecker`（查 `zmf_pool_cards`）。若出图单仍是 WallpaperSpec 形状，需先决定翻译规则或改用新出图单。
6. P6 挂载 4 个端点时使用 `HTTPStatus` / `ErrorCode` 保持 403/422 语义；视觉端点必须先判 `cloud.allow_image_upload`。
7. 视觉模式的真实图片上传若要做，需要新增 uploader 端口；在此之前 `allow_image_upload=true` 只会发送文本上下文。

---

## 附：HANDOFF

见对话返回的 HANDOFF 块（与本报告第 2/4/5/6 节数值一致）。
