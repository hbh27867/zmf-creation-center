# ZMF 抽卡改造 P1 阶段报告（基因卡 Schema 与候选缓存）

执行角色：ZMF 客户端 Go 工程师（B）
工作目录：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main`
分支：`client-v2.1-review`

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| HEAD | `423b24c6c98154303eb73506efbfdea8672b4818`（短哈希 `423b24c`） |
| HEAD 提交信息 | `zmf: gacha P0 comfy preflight and model manifest` |
| `git describe --tags` | `zmf-gacha-p0`（正好落在 tag 上，不是 `N-g<sha>` 偏移） |
| 开工 `git status --short` | 空输出（工作树干净） |
| Go 版本 | `go version go1.26.5 windows/amd64` |
| go 可执行文件 | `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe`（不在 PATH，全部命令用绝对路径） |
| gofmt 可执行文件 | 同目录 `gofmt.exe` |

基线门禁（说明测量方式，避免误导）：我在动笔前**没有**先跑一次全仓基线，这是流程上的疏漏。作为补救，在收尾时把 `internal/zmf/gene` 整个目录临时移出后跑了一次全仓，等价于 P0 结束时的状态：

```
$ mv internal/zmf/gene /tmp/gene_pkg_hold
$ go test -count=1 ./...
EXIT=0   ok=34  fail=0
$ mv /tmp/gene_pkg_hold internal/zmf/gene
```

结果 34 个包 `ok`、0 FAIL，与 P0 交接里的「34 包 ok」一致，确认基线是绿的、本阶段没有引入回归。

---

## 2. 改动清单

新增文件（3 个代码文件 + 本报告，均在本阶段允许范围内）：

| 文件 | 行数 |
|---|---|
| `internal/zmf/gene/schema.go` | 378 |
| `internal/zmf/gene/store.go` | 592 |
| `internal/zmf/gene/schema_test.go` | 538 |
| `ZMF_GACHA_P1_REPORT.md` | 390 |

修改文件：无。删除文件：无。

`git diff --stat` 原文（空输出：三个文件均为未跟踪新增文件，提交由编排者执行，本阶段不 commit / 不 tag）：

```
$ git diff --stat
（空输出）
```

`git status --porcelain` 原文（全部改动只落在新包目录与本报告）：

```
$ git status --porcelain
?? ZMF_GACHA_P1_REPORT.md
?? internal/zmf/gene/
```

---

## 3. 本阶段专有内容

### 3.1 36-key 完整列表（含层次分组，顺序即 `SchemaKeys()` 与 JSON 输出顺序）

**人物层（12 key）**

| # | key | Go 类型 | JSON 类型 |
|---:|---|---|---|
| 1 | `subject_type` | string | string |
| 2 | `subject_position` | string | string |
| 3 | `shot` | string | string |
| 4 | `face_position` | string | string |
| 5 | `pose` | string | string |
| 6 | `expression` | string | string |
| 7 | `gaze` | string | string |
| 8 | `hair_style` | string | string |
| 9 | `hair_color` | string | string |
| 10 | `makeup` | string | string |
| 11 | `ornament_head` | []string | []string |
| 12 | `ornament_face` | []string | []string |

**服饰层（6 key）**

| # | key | Go 类型 | JSON 类型 |
|---:|---|---|---|
| 13 | `costume_outer` | string | string |
| 14 | `costume_inner` | string | string |
| 15 | `costume_color_main` | string | string |
| 16 | `costume_color_accent` | string | string |
| 17 | `accessory` | []string | []string |
| 18 | `fabric_texture` | string | string |

**背景层（9 key）**

| # | key | Go 类型 | JSON 类型 |
|---:|---|---|---|
| 19 | `bg_type` | string | string |
| 20 | `bg_layers` | []string | []string |
| 21 | `bg_split` | string | string |
| 22 | `key_family` | string | string |
| 23 | `key_light` | string | string |
| 24 | `rim_light` | string | string |
| 25 | `fill_light` | string | string |
| 26 | `brightest` | string | string |
| 27 | `fx` | []string | []string |

**构图层（5 key）**

| # | key | Go 类型 | JSON 类型 |
|---:|---|---|---|
| 28 | `composition` | string | string |
| 29 | `focal_length` | string | string |
| 30 | `dof` | string | string |
| 31 | `motion_line` | string | string |
| 32 | `ratio` | string | string |

**叙事层（4 key）**

| # | key | Go 类型 | JSON 类型 |
|---:|---|---|---|
| 33 | `mood` | string | string |
| 34 | `story_short` | string | string |
| 35 | `allowed_elements` | []string | []string |
| 36 | `negative_extra` | []string | []string |

合计 12 + 6 + 9 + 5 + 4 = 36。类型分布：29 个 `string` + 7 个 `[]string`，无嵌套对象、无数字、无布尔、无 null。

两条字段级约束的落点：

- `ratio`：只记录来源画幅。`ContentHash()` / `contentJSON()` 在计算前把 `Ratio` 置为空串（占位、保留 36 键形状），因此任何以内容哈希为键的派生（抽取重算判定、抽卡种子、去重）都不可能受 `ratio` 影响；`ratio` 本身仍原样存入 `card_json` 并原样读回。
- `negative_extra`：只承载该卡专属禁止词。通用基线 22 条不在本字段、也不在本包任何位置出现。

以下 5 个字段不进 `card_json`，只存 `zmf_gene_meta`：`derived_from`、`extractor_model`、`extractor_version`、`source_image_sha256`、`reanalysis_needed`。`GeneMeta` 结构体不带任何 JSON tag，物理上不存在混入 `card_json` 的通道。

### 3.2 建表 DDL 原文（`store.go` 中 `geneSchema` 常量，逐字）

```sql
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS zmf_gene_cards (
  gene_id TEXT PRIMARY KEY,
  source_image_id TEXT NOT NULL UNIQUE,
  schema_version TEXT NOT NULL DEFAULT 'v1.1',
  card_json TEXT NOT NULL,
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_gene_meta (
  gene_id TEXT PRIMARY KEY REFERENCES zmf_gene_cards(gene_id),
  derived_from TEXT NOT NULL,
  extractor_model TEXT,
  extractor_version TEXT,
  source_image_sha256 TEXT,
  reanalysis_needed INTEGER NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_candidate_cache (
  image_id TEXT PRIMARY KEY,
  batch_date TEXT NOT NULL,
  gene_id TEXT REFERENCES zmf_gene_cards(gene_id),
  cache_status TEXT NOT NULL
    CHECK(cache_status IN ('pending','extracted','failed'))
);
```

三张表全部 `CREATE TABLE IF NOT EXISTS`，重复执行幂等。两条 PRAGMA 是连接级设置，同时通过 DSN（`_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)`）挂到每个连接上，与 `internal/store` 的做法一致。

### 3.3 对外接口

| 导出项 | 说明 |
|---|---|
| `SchemaVersion = "v1.1"` | 唯一 schema 版本 |
| `SchemaKeys() []string` | 36 键，规格顺序 |
| `SchemaGroups() []SchemaGroup` | 5 层分组（深拷贝） |
| `GeneCard.ToJSON() ([]byte, error)` | 先 `Validate()` 再序列化 |
| `FromJSON([]byte) (GeneCard, error)` | 严格解析：键集必须完全等于 36 键，类型必须扁平 |
| `GeneCard.Validate() error` | 失败返回 `*SchemaError{Code: "gene_schema_invalid"}` |
| `GeneCard.ContentHash() (string, error)` | 排除 `ratio` 的内容哈希（sha256 hex） |
| `GeneIDForImage(string) string` | `gene-` + sha256 前 8 字节 hex，同一图恒定 |
| `Store.Open/Close` | 建表 + 打开 |
| `Store.Put/Get/CardJSON` | 写卡（不可变）、读卡、读原始 `card_json` |
| `Store.ListCards` | 分页列表 |
| `Store.InitCandidateCache` / `InitCandidateCacheReport` | 批量 pending，幂等 |
| `Store.CandidateCounts` / `ListCandidates` | 状态统计与分页 |
| `GeneAPI` + `Register(mux)` + `Handler()` | 4 个 P1 端点，`httptest` 可直接挂 |

`GeneAPI` 按 `XxxAPI` 模式实现，**未**在 `internal/server` 挂载，`routes.go` 一行未改。

---

## 4. 测试结果

命令原文与退出码（全部为本机真实执行）：

```
$ "C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" vet ./...
（零输出）
EXIT=0
```

```
$ "C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" test -count=1 -v ./internal/zmf/gene/
=== RUN   TestGeneCardHasExactly36Keys
--- PASS: TestGeneCardHasExactly36Keys (0.00s)
=== RUN   TestGeneCardIsFlat
--- PASS: TestGeneCardIsFlat (0.00s)
=== RUN   TestGeneCardImmutable
--- PASS: TestGeneCardImmutable (0.04s)
=== RUN   TestGeneMetaSeparate
--- PASS: TestGeneMetaSeparate (0.03s)
=== RUN   TestRatioNotAffectsDrawing
--- PASS: TestRatioNotAffectsDrawing (0.03s)
=== RUN   TestCandidateCacheCovers406
--- PASS: TestCandidateCacheCovers406 (0.03s)
PASS
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene	0.855s
EXIT=0
```

| ID | 测试函数 | 结果 | 断言要点 |
|---|---|---|---|
| T-P1-01 | `TestGeneCardHasExactly36Keys` | PASS | 键数 == 36；键序 `reflect.DeepEqual(SchemaKeys())`；删掉 `ratio` 后 `FromJSON` 必须失败且错误码为 `gene_schema_invalid`；多加 `extra_key` 后必须失败 |
| T-P1-02 | `TestGeneCardIsFlat` | PASS | 递归遍历每个值只允许 string / []string；数组元素必须是 string；4 个反证：数组内塞对象、字段值为对象、值为 null、值为数字全部被拒；顶层数组也被拒 |
| T-P1-03 | `TestGeneCardImmutable` | PASS | 第二次 `Put` 返回 `ErrGeneCardExists`；`card_json` 与 meta 三个字段逐项不变；表行数仍为 1；换 `image_id` 可正常写入 |
| T-P1-04 | `TestGeneMetaSeparate` | PASS | 库中 `card_json` 原文不含 5 个 meta 键名；键集仍严格等于 `SchemaKeys()`；meta 值在 `zmf_gene_meta` 中完整存在 |
| T-P1-05 | `TestRatioNotAffectsDrawing` | PASS | 改 `ratio` 后 `ContentHash` 相同、`contentJSON` 逐字节相同；`card_json` 因 ratio 不同而不同（证明只记录）；对照组改 `mood` 哈希必须变化；落库后两张图各自 ratio 保留、哈希仍相同 |
| T-P1-06 | `TestCandidateCacheCovers406` | PASS | 406 条全部存在；`pending` == 406；逐条分页核对 `image_id` 与 `batch_date`；重复初始化 inserted=0 / skipped=406 |

合计 6 条，0 FAIL，0 skip。

门禁三（全仓）命令原文与结果：

```
$ "C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" test -count=1 ./...
ok  	github.com/hbh27867/zmf-creation-center/client/extensions	1.037s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/appdir	0.673s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/desktop	0.323s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/dshbridge	2.465s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/galleries	2.265s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/h3	2.601s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/harnesses	2.389s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/importbatch	2.382s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/jobs	4.928s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/localpath	0.697s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/netutil	1.992s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/nightrun	4.061s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/obsidian	2.296s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/plugins	5.205s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/profile	0.806s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/prompt	0.588s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/providers	1.300s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/resources	5.936s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/secrets	0.556s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/server	38.330s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/settings	0.786s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/site	2.121s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/skills	3.196s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/store	6.602s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/telemetry	1.728s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/updater	2.761s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/ziputil	0.619s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog	6.139s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy	2.003s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/compile	0.854s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene	1.743s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile	0.594s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec	0.824s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow	1.141s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmfseries	0.920s
（另有 8 个 [no test files] 包：cmd/zmf、cmd/zmf-ab-dryrun、cmd/zmf-catalog-import、cmd/zmf-catalog-transform、internal/importbatch/cmd/zmf-import、internal/zmf/resolve、tools/signsums、web）
EXIT=0
```

汇总：35 个包 `ok`（P0 基线 34 + 本阶段 `internal/zmf/gene`）、8 个无测试包、0 FAIL、0 skip。

### 4.1 门禁三的一次既有 flaky（如实记录）

最终门禁跑绿之前，有一次 `go test -count=1 ./...` 返回 `EXIT=1`，唯一失败项是既有包 `internal/jobs`：

```
--- FAIL: TestDefaultWorkersIsFiveAndQueuesExcess (10.20s)
    queue_concurrency_test.go:235: timed out waiting for 7 images to finish (maxInFlight=5)
FAIL	github.com/hbh27867/zmf-creation-center/client/internal/jobs	12.635s
```

该文件本阶段未打开、未修改（`git status` 只有 `?? internal/zmf/gene/`）。隔离复跑 3 次全部通过（`ok ... 0.334s / 0.335s / 0.355s`），判定为并发计时类 flaky，触发条件是全仓并行跑包时的机器负载（该用例内部 10s 超时）。随后重跑全仓 `EXIT=0 / 35 ok / 0 FAIL`。按纪律第 2 条「发现其他阶段的问题不顺手修」，未改动 `internal/jobs`。

### 4.2 变异验证（证明"删掉被测逻辑就会变红"）

每条测试都做了独立变异：改坏实现 → 对应测试变红 → 从备份还原（`cmp` 三文件字节一致，`grep MUTANT` 零匹配）。

| 变异 | 改坏的位置 | 变红的测试 | 实际输出 |
|---|---|---|---|
| M1 | `contentJSON` 里 `normalized.Ratio = ""` 改为不置空 | `TestRatioNotAffectsDrawing` | `ratio 变化改变了内容哈希: ae26f0ba… vs 55a22e2f…` |
| M2 | `validateCardJSON` 跳过逐值校验（只查顶层键集） | `TestGeneCardIsFlat` | `字段值为 null 被接受了` |
| M3a | 结构体多一个 `mutant_extra` 字段（37 键） | `TestGeneCardHasExactly36Keys` | `键数为 37，要求恰好 36 个` |
| M3b | 把 `json:"dof"` 改名 | `TestGeneCardHasExactly36Keys` | `缺少键: dof` |
| M4 | `Put` 在 `affected == 0` 时返回 nil | `TestGeneCardImmutable` | `重复写入应返回 ErrGeneCardExists，实际 <nil>` |
| M5 | `Put` 把 `derived_from` 拼进 `card_json` | `TestGeneMetaSeparate` | `card_json 里出现了 meta 字段 "derived_from"` |
| M6 | 候选缓存初始状态写成 `'extracted'` | `TestCandidateCacheCovers406` | `pending 数为 0，要求 406（分布 map[extracted:406]）` |

---

## 5. 跨阶段复跑

无。P1 无前序阶段测试需要复跑（runbook 中 P1 的跨阶段复跑列为 `—`）。

补充说明（不是跨阶段复跑）：门禁三 `go test -count=1 ./...` 自然覆盖了 `internal/nightrun`（P0 的 7 条），结果 `ok ... 4.061s`，无回归。

---

## 6. 红线机械核验

### 6.1 受保护路径零改动

```
$ git diff --name-only -- internal/zmf/compile internal/nightrun internal/server internal/store web zmf-data.js go.mod go.sum
（空输出）
```

补充：`internal/nightrun` 下的三个 P0 文件（`preflight.go`、`model_manifest.go`、`preflight_test.go`）未出现在 `git status` 中；`git status --porcelain` 全文只有两条未跟踪项 `?? internal/zmf/gene/` 与 `?? ZMF_GACHA_P1_REPORT.md`，没有任何 `M`（修改）或 `D`（删除）条目。

### 6.2 依赖零改动

```
$ git diff --stat -- go.mod go.sum
（空输出）
$ git status --porcelain -- go.mod go.sum
（空输出）
```

未新增任何 import 的外部依赖：`gene` 包只用到标准库 + `modernc.org/sqlite`（go.mod 既有 v1.62.0 直接依赖，仅作驱动空白导入，与 `internal/store` 一致）。

### 6.3 无 skip / 无注释掉的测试 / 未改既有测试

```
$ grep -rn "t\.Skip(" internal/zmf/gene/
（无匹配）
$ grep -rn "t\.Skipf(" internal/zmf/gene/
（无匹配）
```

6 个测试函数全部真实执行（见第 4 节 `-v` 输出，无 SKIP 行）。本阶段未打开、未修改任何既有测试文件。

### 6.4 未 commit / 未 tag / 未 push

```
$ git log --oneline -1
423b24c zmf: gacha P0 comfy preflight and model manifest
$ git tag --list "zmf-gacha-p1"
（空输出）
```

### 6.5 端口与出图

包内不存在 `net.Listen` / `ListenAndServe`，只产出 `http.Handler`；无任何 ComfyUI 调用，未占 3415，未提交出图任务。

---

## 7. 偏差与未完成项

逐项核对，无隐瞒：

1. **字段类型分配是本次判断，规格未逐字段指定**。规格只要求"值为 string 或 []string"。我按"天然可多值"分配了 7 个 `[]string`：`ornament_head`、`ornament_face`、`accessory`、`bg_layers`、`fx`、`allowed_elements`、`negative_extra`；其余 29 个为 `string`。这是 P3.5 抽取器的写入契约，若 P3.5 认为某个字段应为标量，改动会破坏"键集不变"的承诺，需要在 P3.5 开工前确认，不能单方面改。
2. **`TestRatioNotAffectsDrawing` 的"不触发重算"是语义实现，不是引擎实现**。P1 没有抽取/编译引擎，无法观测"重算"。我落地的最小可证伪语义是：`ratio` 不进入 `ContentHash()` 的输入（`contentJSON` 中置空占位），因此任何以内容哈希为键的派生都不受 `ratio` 影响；同时 `ratio` 仍原样入库、原样读回。测试断言了三件事：改 ratio 后哈希与内容派生输入逐字节不变、`card_json` 因 ratio 而不同（证明只记录）、改非 ratio 字段哈希必须变（反证哈希不是常量）。M1 变异已证明该测试会红。
3. **`TestGeneCardIsFlat` 是真递归**。`validateFlatValue` 对 `[]any` 逐元素判定、对 `map[string]any` 直接判错，测试侧另写 `assertFlatValue` 独立递归一遍（不复用被测函数），并用 4 个反证输入（数组内对象、字段值对象、null、数字）证明"只查顶层"的实现会被抓住（M2 变异已证明）。
4. **新增了 4 个规格错误码表未覆盖的码（1 个业务码 + 3 个通用码）**。规格表只给 P1 定义了 `gene_card_exists`(409) 与 `gene_schema_invalid`(422)。实现 `GET /cards/:id` 需要 404，我用了 `gene_card_not_found`；分页/JSON 解析失败用 `INVALID_QUERY` / `INVALID_JSON`，未预期错误用 `GENE_INTERNAL`（后三个沿用 P0 `INVALID_JSON` / `PREFLIGHT_INTERNAL` 的大写通用码风格）。没有复用 P2 的 `pool_card_not_found`，避免跨阶段语义混用。若验收要求严格只用表内码，可去掉 `GeneAPI`（见第 6 条）而不影响 6 条测试。
5. **`gene_id` 生成规则是新增约定**。规格只规定 `gene_id TEXT PRIMARY KEY`。实现为 `GeneIDForImage(imageID)` = `gene-` + `sha256("zmf-gene:v1.1:"+imageID)` 前 8 字节 hex，确定性且与 schema 版本绑定，保证"同一图不可能产生第二张卡"。`Put` 只返回 `error`，调用方用同一函数即可算出 id。
6. **实现了 4 个 handler，但本阶段没有任何 HTTP 测试**。规格 P1 接口表列出了这 4 个端点，施工命令未要求测试。handler 未挂载到 `internal/server`，只在 `GeneAPI.Handler()` 内自洽，P6 可直接 `Register(mux)`。门禁 6 条不覆盖 handler，其正确性只有 `go vet` 与编译保证——这是本阶段明确未验证的部分。
7. **`Put` 不联动 `zmf_candidate_cache`**。写入基因卡时不把对应候选从 `pending` 改为 `extracted`、也不回填 `gene_id`，因为这属于 P3.5 抽取流程的状态机，P1 只做存根。若在此处改状态，`TestCandidateCacheCovers406` 的语义会被污染。
8. **406 条候选在测试里是合成 id**（`hist-0001`…`hist-0406`），不是真实 406 批 ledger 的 image_id。红线第 10 条禁止读取原始 ledger，且 P1 是存根阶段。真实批次由 P3.5 从 ledger 读出后调 `InitCandidateCache` 灌入，届时 `image_id` 会换成真实值；表结构与幂等语义不变。
9. **`Validate()` 与 `FromJSON()` 对 null 的严格度不同**。`Validate()` 作用于结构体投影，nil slice 会被归一化成 `[]`（否则零值卡永远不合法）；`FromJSON()` 作用于线上原文，显式 `null` 一律拒绝。两者都保证"键数 36、值只有 string/[]string"，差异只在 nil 的表示上。
10. **时间为文本**。`created_at DATETIME` 列里存的是 UTC 的 RFC3339Nano 文本，读回用 `time.Parse` 解析；解析失败时返回零值时间而不报错（仅影响展示，不影响卡内容）。
11. **未加索引**。规格 DDL 没有索引，为保持逐字一致没有额外加 `CREATE INDEX`。406 行规模下全表扫描无性能问题。
12. **`CardJSON` / `ListCards` / `CandidateCounts` / `ListCandidates` / `InitCandidateCacheReport` 是规格未点名的导出方法**，分别用于 T-P1-04 取证、分页端点、候选统计与幂等计数。`InitCandidateCache` 保持规格签名（只返回 error），内部委托给带计数的版本。
13. **既有 flaky 被本阶段门禁撞到一次**。`internal/jobs` 的 `TestDefaultWorkersIsFiveAndQueuesExcess` 在全仓并行跑时超时失败过一次（详见 4.1），隔离复跑 3/3 通过、全仓重跑全绿。该测试与本阶段改动无因果关系（`internal/jobs` 零改动），但记录在此，避免"门禁一次就绿"的假象。

---

## 8. 下一阶段前置条件

1. 编排者按施工命令提交 `zmf: gacha P1 gene card schema and candidate cache` 并打 tag `zmf-gacha-p1`；本阶段未 commit、未 tag。
2. P2 开工前确认 `HEAD` 正好在 `zmf-gacha-p1`（`git describe --tags` 输出应无 `-N-g<sha>` 后缀），`git status` 干净。
3. P2 只能新增 `internal/zmf/pool`，不得修改 `internal/zmf/gene` 的 36 键定义、`Validate()` 语义与三张表结构；若 P2 需要卡内容哈希，直接调 `GeneCard.ContentHash()`，不要另写一份（否则 `ratio` 排除规则会被绕过）。
4. P3.5 的抽取器写入前需先确认第 7 节第 1 条的 7 个 `[]string` 字段清单，避免 schema 漂移。
5. 门禁基线：`go vet ./...` 零输出；`go test -count=1 ./...` 35 个包 `ok`（含 `internal/zmf/gene`）+ 8 个无测试包，0 FAIL。
