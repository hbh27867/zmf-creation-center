# ZMF 抽卡改造 P2 阶段报告：高质量卡池与 sidecar

> 角色：ZMF 客户端 Go 工程师（代号 B）。阶段：P2。串行链第三环。
> 依据：《ZMF 创作中心最终施工方案.md》P2 章节（262–396 行）、第十节执行纪律、第十一节报告模板。

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| 工作目录 | `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main` |
| 分支 | `client-v2.1-review` |
| HEAD | `416ec6a0911fd1bee8fee2fa24f49cc9c314ca27`（短哈希 `416ec6a`） |
| tag | `zmf-gacha-p1`（`git describe --tags` = `zmf-gacha-p1`） |
| 开工 `git status --short` | 空（无输出） |
| Go | `go version go1.26.5 windows/amd64`，绝对路径 `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe`，不在 PATH |
| 开工包数 | `go list ./...` = 43 个包（P1 后基线） |

开工核对结论：HEAD 正好落在 `zmf-gacha-p1`，工作树干净，满足第十节第 1 条。

---

## 2. 改动清单

### 2.1 新增文件

| 文件 | 行数 |
|---|---:|
| `internal/zmf/pool/pool.go` | 940 |
| `internal/zmf/pool/sidecar.go` | 103 |
| `internal/zmf/pool/recover.go` | 162 |
| `internal/zmf/pool/pool_test.go` | 553 |
| `ZMF_GACHA_P2_REPORT.md` | 本文件 |

### 2.2 修改文件

无。`internal/zmf/pool/` 之外没有任何既有文件被改动（见第 6 节机械核验）。

### 2.3 `git diff --stat` 原文

新文件尚未被 Git 跟踪，`git diff --stat` 默认不显示。用 `git add -N`（intent-to-add，只登记不提交）后取原文，取完 `git reset` 还原索引：

```
$ git add -N internal/zmf/pool ZMF_GACHA_P2_REPORT.md
$ git diff --stat
 ZMF_GACHA_P2_REPORT.md         | 412 ++++++++++++++++++
 internal/zmf/pool/pool.go      | 940 +++++++++++++++++++++++++++++++++++++++++
 internal/zmf/pool/pool_test.go | 553 ++++++++++++++++++++++++
 internal/zmf/pool/recover.go   | 162 +++++++
 internal/zmf/pool/sidecar.go   | 103 +++++
 5 files changed, 2170 insertions(+)
$ git reset -q
$ git status --short
?? ZMF_GACHA_P2_REPORT.md
?? internal/zmf/pool/
```

全部是新增（`insertions`），`deletions` 为 0，与「只允许这五个交付文件」一致。`git add -N` 只登记 intent-to-add 不写对象，随后 `git reset -q` 已还原索引，`git status` 回到 `??` 未跟踪态。

---

## 3. 本阶段专有内容

### 3.1 表 DDL 原文

与规格 275–307 行逐字一致，仅在两条 `CREATE TABLE` 之前加了与 P1 相同的两条 PRAGMA 前缀：

```sql
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS zmf_pool_cards (
  card_id TEXT PRIMARY KEY,
  image_id TEXT NOT NULL UNIQUE,
  task_id TEXT NOT NULL,
  spec_json TEXT NOT NULL,
  prompt_compiled TEXT NOT NULL,
  negative_full TEXT NOT NULL,
  workflow_sha256 TEXT NOT NULL,
  catalog_version TEXT NOT NULL,
  gene_id TEXT REFERENCES zmf_gene_cards(gene_id),
  display_name TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'active'
    CHECK(status IN ('active','hidden')),
  pinned INTEGER NOT NULL DEFAULT 0,
  liked_count INTEGER NOT NULL DEFAULT 0,
  reuse_count INTEGER NOT NULL DEFAULT 0,
  liked_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS zmf_pool_weights (
  card_id TEXT PRIMARY KEY REFERENCES zmf_pool_cards(card_id),
  rating_score REAL NOT NULL DEFAULT 3.0,
  base_weight REAL NOT NULL DEFAULT 1.0,
  freshness_factor REAL NOT NULL DEFAULT 1.0,
  compatibility_factor REAL NOT NULL DEFAULT 1.0,
  final_weight REAL NOT NULL DEFAULT 1.0,
  updated_at DATETIME NOT NULL
);
```

幂等性：两条都是 `CREATE TABLE IF NOT EXISTS`，`Open()` 每次执行，重复调用不报错、不改既有表。

**外键是否真的生效（本阶段重点核验）**：`zmf_pool_cards.gene_id → zmf_gene_cards(gene_id)`。`foreign_keys` 是连接级 pragma，写进建表脚本只对建表那条连接有效，所以 DSN 必须带上：

```go
// pool.go:229
return "file:" + escaped + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
```

`Open()` 之后用 `checkForeignKeys()` 同时持有 **两条** 连接各读一次 `PRAGMA foreign_keys`，必须都为 1，否则 `Open` 直接返回错误。为什么是两条：第一版只查一条，查到的正是建表那条连接（它被建表脚本里的 `PRAGMA foreign_keys=ON` 打开过），即使 DSN 丢掉 pragma 也返回 1——变异 M1 实测「测试仍然全绿」，证明那种写法是假核验。改成同时持有两条连接后，第二条是真正的池内新连接，M1 立刻 8/8 全红（见 4.3）。测试脚手架 `newTestPool` 里另有一次机械探针：插入一条 `gene_id='gene-does-not-exist'` 的卡，必须报 `FOREIGN KEY` 错误，否则直接 `t.Fatalf`。

### 3.2 sidecar 字段清单

文件名：图片路径直接追加 `.zmf.json`（`a.png` → `a.png.zmf.json`），与图片同目录。`schema` 固定 `zmf-sidecar-v1`。

| # | 字段 | 类型 | 说明 |
|---:|---|---|---|
| 1 | `schema` | string | 固定 `zmf-sidecar-v1`，读回时不匹配即拒收 |
| 2 | `card_id` | string | `card-` + `sha256("zmf-pool-v1:"+image_id)` 前 8 字节 hex |
| 3 | `image_id` | string | 图片 id |
| 4 | `task_id` | string | 出图任务 id |
| 5 | `spec_json` | object | 规格 JSON 原文；空则写 `{}` |
| 6 | `prompt_compiled` | string | 编译后正向提示词 |
| 7 | `negative_full` | string | 完整负向提示词 |
| 8 | `workflow_sha256` | string | 工作流哈希 |
| 9 | `catalog_version` | string | 素材目录版本 |
| 10 | `gene_id` | string | 关联基因卡，可为空串 |
| 11 | `liked_at` | string(RFC3339) | 收藏时间，恢复时原样写回 |

正好 11 个键，无 `omitempty`，`T-P2-02` 逐键断言「不多不少」。数据库专有列（`display_name`/`status`/`pinned`/`liked_count`/`reuse_count`/`created_at`）全部 `json:"-"`，不进 sidecar。

写入用「临时文件 + rename」，崩溃不会留下半个 sidecar 被恢复流程误读。

### 3.3 权重公式

```text
rating_score = 3.0（无评分时）或贝叶斯收缩后均值
base_weight  = 1 + 0.35×(rating_score-3) + 0.12×ln(1+liked_count) + 0.5×pinned
base_weight  = clamp(base_weight, 0.6, 2.5)
final_weight = base_weight × freshness_factor × compatibility_factor
新卡初始：rating_score=3, liked_count=0, pinned=0 → base_weight=1.0
```

实现（`pool.go:503`）：

```go
func BaseWeight(rating float64, likedCount int, pinned bool) float64 {
	base := 1 + WeightRatingSlope*(rating-WeightDefaultRating) +
		WeightLikeLogSlope*math.Log(1+float64(likedCount))
	if pinned {
		base += WeightPinnedBonus
	}
	return clampWeight(base)
}
```

新卡落在 **正好** 1.0：`0.35×(3-3)=0`、`0.12×ln(1)=0`、`pinned=0`，`1+0+0` 在 float64 里精确等于 1.0，测试用 `!=` 精确比较而非 epsilon。

**系数集中在 pool.go:55–73 一处常量块，并已注明「首版未实测，待校准」**：

| 常量 | 值 | 含义 |
|---|---:|---|
| `WeightRatingSlope` | 0.35 | rating 每偏离 3.0 一分的贡献 |
| `WeightLikeLogSlope` | 0.12 | 重复收藏取对数后的边际贡献 |
| `WeightPinnedBonus` | 0.5 | 钉住固定加成 |
| `WeightBaseMin` / `WeightBaseMax` | 0.6 / 2.5 | base_weight 钳制区间 |
| `WeightDefaultRating` | 3.0 | 无评分时的 rating_score |
| `WeightDefaultFreshness` | 1.0 | 新鲜度系数，首版固定 |
| `WeightDefaultCompatibility` | 1.0 | 构图兼容性系数，首版固定 |

**首版未实测，待校准**：以上 7 个数值全部来自规格给定公式，没有任何真实审图数据支撑，属于估算初值。`freshness_factor` 与 `compatibility_factor` 首版恒为 1.0（规格未给计算方式），意味着 `final_weight` 当前只由 `base_weight` 决定；等 P4/P5 积累出图与复用数据后必须重新标定，届时只改常量块，不动公式结构。

### 3.4 新增的公开 API（供 P6 挂载）

```go
func Open(path string) (*Pool, error)
func (p *Pool) Close() error
func (p *Pool) SetClock(fn func() time.Time)
func (p *Pool) SetImageResolver(fn func(imageID string) (string, error))
func CardIDForImage(imageID string) string

func (p *Pool) Like(imageID, taskID, reviewerType string) error
func (p *Pool) LikeCard(card PoolCard, reviewerType string) (PoolCard, error)
func (p *Pool) Hide(cardID string) error
func (p *Pool) Unhide(cardID string) error
func (p *Pool) Pin(cardID string, pinned bool) (PoolWeight, error)
func (p *Pool) UpdateWeight(cardID string) (PoolWeight, error)
func (p *Pool) ListActive() ([]PoolCard, error)
func (p *Pool) ListAll() ([]PoolCard, error)
func (p *Pool) Get(cardID string) (PoolCard, error)
func (p *Pool) Weight(cardID string) (PoolWeight, error)
func BaseWeight(rating float64, likedCount int, pinned bool) float64

func WriteSidecar(imagePath string, card PoolCard) error
func ReadSidecar(sidecarPath string) (PoolCard, error)
func SidecarPath(imagePath string) string

func (p *Pool) ScanAndRecover(dir string) (restored int, err error)

type PoolAPI struct{ Pool *Pool; RecoverDir string }
func (a *PoolAPI) Register(mux *http.ServeMux)
func (a *PoolAPI) Handler() http.Handler
```

HTTP 面（照 P0 `XxxAPI` + `Register`/`Handler` 模式，未挂到 `internal/server`，P6 再挂）：

| 方法 | 路径 | 实现 |
|---|---|---|
| POST | `/api/zmf/pool/like` | `handleLike`，body `{image_id, task_id, reviewer_type?, image_path?, ...}` |
| POST | `/api/zmf/pool/hide` | `handleHide`，body `{card_id}` |
| POST | `/api/zmf/pool/unhide` | `handleUnhide`，body `{card_id}` |
| POST | `/api/zmf/pool/pin` | `handlePin`，body `{card_id, pinned}` |
| GET | `/api/zmf/pool/cards` | `handleCards`，`?include_hidden=true` 含隐藏卡 |
| POST | `/api/zmf/pool/recover` | `handleRecover`，body `{dir}` |

错误体沿用 P0 形状 `{"error": "<文案>", "code": "<码>"}`。

---

## 4. 测试结果

### 4.1 逐条结果

命令原文：

```
"C:/Users/hello Teng/Documents/Qoder/2026-11-04/264a3989/toolchains/go/bin/go.exe" test -count=1 -v ./internal/zmf/pool/
```

退出码：**0**。`--- PASS` 8 条，`--- FAIL` 0 条，`SKIP` 0 条。

| ID | 测试函数 | 结果 | 实测输出 |
|---|---|---|---|
| T-P2-01 | `TestPoolOnlyFromHumanLike` | PASS | `--- PASS: TestPoolOnlyFromHumanLike (0.06s)` |
| T-P2-02 | `TestPoolSidecarWritten` | PASS | `--- PASS: TestPoolSidecarWritten (0.07s)` |
| T-P2-03 | `TestPoolHiddenNotInDefault` | PASS | `--- PASS: TestPoolHiddenNotInDefault (0.06s)` |
| T-P2-04 | `TestPoolUnhideRestores` | PASS | `--- PASS: TestPoolUnhideRestores (0.06s)` |
| T-P2-05 | `TestPoolRecoveryFromSidecar` | PASS | `--- PASS: TestPoolRecoveryFromSidecar (0.07s)` |
| T-P2-06 | `TestPinIncreasesWeight` | PASS | `--- PASS: TestPinIncreasesWeight (0.07s)` |
| T-P2-07 | `TestPoolLessThan5Warning` | PASS | `--- PASS: TestPoolLessThan5Warning (0.07s)` |
| T-P2-08 | `TestWeightFormulaNewCard` | PASS | `--- PASS: TestWeightFormulaNewCard (0.06s)` |

包级结论行：`ok  github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool  1.130s`

每条测试断言的具体事实：

- **T-P2-01**：存储层 `Like(...,"agent")` 与 `Like(...,"HUMAN")` 都返回 `ErrNotHuman`（大小写敏感），且卡池仍为 0 张；HTTP 层返回 422、`code=pool_not_human`；之后 `human` 能正常入池 1 张。
- **T-P2-02**：like 后 `img-002.png.zmf.json` 存在；`schema=="zmf-sidecar-v1"`；`image_id/task_id/card_id` 正确；`liked_at` 非零；原文 JSON 键数正好 11 且 11 个键名逐个命中。
- **T-P2-03**：两张卡时默认列表 2 张；hide 后默认列表 1 张且隐藏卡不在其中、另一张仍在；`?include_hidden=true` 回到 2 张且隐藏卡 `status=="hidden"`；hide 不存在的卡返回 `ErrCardNotFound`。
- **T-P2-04**：hide 后 active 0 张；unhide 后 active 1 张且 `status=="active"`；unhide 不存在的卡返回 `ErrCardNotFound`。
- **T-P2-05**：注入固定时钟 `2026-12-04T05:00:00Z`，like 后删掉 `zmf_pool_weights` 与 `zmf_pool_cards` 全部行，`POST /pool/recover {"dir":...}` 返回 200、`restored=1`；恢复后 `card_id` 一致、`liked_at` 与注入值 `Equal`、权重行存在；再扫一次 `restored=0`、卡数仍为 1（幂等）。
- **T-P2-06**：pin 前 `final_weight=1.0`，`POST /pin {"pinned":true}` 后 `pinned==true` 且 `final_weight==1.5 > 1.0`；取消钉住后回到 `1.0`，证明变化来自 pinned 而非别的副作用。
- **T-P2-07**：2 张时 `warning` 非空且原始 JSON 里确实存在 `warning` 键；补到 5 张后 `warning==""`；再 hide 一张回到 4 张，`warning` 重新出现。
- **T-P2-08**：like 后 `Weight()` 返回 `base_weight==1.0`、`final_weight==1.0`、`rating_score==3.0`；直接 `SELECT base_weight, final_weight` 复核库内也是 1.0/1.0；另用 `BaseWeight(3,0,false)==1.0`、`BaseWeight(3,4,true)!=1.0`、`BaseWeight(3,0,true)==1.5`、`BaseWeight(1,0,false)==0.6`、`BaseWeight(5,20,true)==2.5` 证明 1.0 不是常量。

### 4.2 门禁三条原文与退出码

```
$ "…/go.exe" vet ./...
（零输出）
VET_EXIT=0        # vet 输出字节数 = 0

$ "…/go.exe" test -count=1 ./internal/zmf/pool/
ok  github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool  1.156s
POOL_EXIT=0       # 8 pass / 0 fail / 0 skip

$ "…/go.exe" test -count=1 ./...
FULL_EXIT=0       # 36 包 ok + 8 包 no test files，0 条 FAIL
```

全仓口径：`go list ./...` 现为 44 个包（P1 后 43 + 本阶段新增 `internal/zmf/pool`），其中 36 个有测试且全部 `ok`，8 个无测试文件。与 P1 报告的「35 包 ok + 8 包无测试」相比正好多出 pool 这一包，无回归。

### 4.3 变异自检（4 次，全部实测）

目的：证明测试「删掉被测逻辑就会变红」，不是恒绿。

**M1 — DSN 去掉 `_pragma=foreign_keys(1)`**

改动：`poolDSN` 返回值删掉 `&_pragma=foreign_keys(1)`。

结果：8/8 全红，首行报错 `打开卡池: pool: 外键约束未生效（第 2 条连接 PRAGMA foreign_keys=0）`，`FAIL` 退出码 1。

附带发现：**第一次做 M1 时全绿**——当时的 `Open` 只查一条连接，查到的正是被建表脚本 `PRAGMA foreign_keys=ON` 打开过的那条，假阳性。改成同时持有两条连接后 M1 才变红。这个变异直接修掉了一个「外键静默失效」的真实缺陷，是本阶段最有价值的一次自检。

**M2 — `ListActive()` 不再过滤 hidden**

改动：`return p.list("WHERE c.status = 'active'")` → `return p.list("")`。

结果：3 条红 —— `TestPoolHiddenNotInDefault`（`隐藏后活跃卡 = 2, 期望 1`）、`TestPoolUnhideRestores`（`hide 后活跃卡 = 1, 期望 0`）、`TestPoolLessThan5Warning`（`隐藏后 count=5 warning="", 期望 count=4 且带 warning`）。

**M3 — 钉住加成 0.5 → 0.0**

结果：2 条红 —— `TestPinIncreasesWeight`（`pin 后 final_weight = 1, 未高于 pin 前 1`）、`TestWeightFormulaNewCard`（`BaseWeight(3,0,true) = 1, 期望 1.5`）。

**M4 — `WriteSidecar` 变成空操作**

结果：2 条红 —— `TestPoolSidecarWritten`（`like 后同名 sidecar 不存在`）、`TestPoolRecoveryFromSidecar`（`恢复前 sidecar 缺失`）。

4 次变异均已 `cp` 备份还原，还原后复跑 `go test -count=1 ./internal/zmf/pool/` 为 `ok`，`gofmt -l internal/zmf/pool/` 无输出，`WeightPinnedBonus` 回到 0.5，`sidecar.go` 无残留 `return nil // M4` 标记。

---

## 5. 跨阶段复跑

无。

（说明：P0/P1 的测试没有单独复跑，但第 4.2 条的全仓 `go test -count=1 ./...` 已经覆盖 `internal/nightrun`、`internal/zmf/gene` 等全部既有包，36 包全 ok、0 FAIL，可视为等价证据。）

---

## 6. 红线机械核验

### 6.1 受保护文件零改动

```
$ git diff --name-only -- internal/server internal/zmf/gene internal/nightrun internal/zmf/compile internal/store web zmf-data.js go.mod go.sum
（空输出）
```

（`git diff` 只覆盖已跟踪文件；本阶段新增文件全部落在 `internal/zmf/pool/` 一个目录内，未触碰上述任何路径。）

### 6.2 依赖零改动

```
$ git diff --stat -- go.mod go.sum
（空输出）
```

未新增、未升级任何依赖；`modernc.org/sqlite` 是既有依赖，`sql.Open("sqlite", dsn)` 写法照 `internal/store` 与 `internal/zmf/gene`。

### 6.3 工作树只多一个目录

```
$ git status --short
?? internal/zmf/pool/
```

（`ZMF_GACHA_P2_REPORT.md` 写完后同样显示为 `??`，仍是未跟踪的新文件，不含任何既有文件的 M/A/D 行。）

### 6.4 测试纪律

```
$ grep -rn "t\.Skip" internal/zmf/pool/
（无匹配）
```

无 `t.Skip`/`t.Skipf`，无注释掉的测试，未修改任何既有测试文件。8 个测试函数名与规格表逐字一致（`grep -c "^func Test" internal/zmf/pool/pool_test.go` = 8）。

### 6.5 未提交、未打 tag、未 push

```
$ git rev-parse HEAD
416ec6a0911fd1bee8fee2fa24f49cc9c314ca27
$ git describe --tags
zmf-gacha-p1
```

HEAD 仍停在 P1 的 tag 上，本阶段没有 `git commit` / `git tag` / `git push`。唯一一次写索引是 `git add -N` 取 `diff --stat`，随后 `git reset -q` 还原。

### 6.6 端口与外部服务

测试全程只用 `t.TempDir()` + `httptest.NewRecorder`，没有真实监听端口，没有连接 ComfyUI，没有占用 3415。

---

## 7. 偏差与未完成项

逐项核对，无隐瞒：

1. **`liked_count` 首次入池为 0，重复收藏才 +1**。规格只给了「新卡初始：rating_score=3, liked_count=0, pinned=0 → base_weight=1.0」，没定义 `liked_count` 的业务语义。我按这条把「收藏」本身当作入池门票而不计数，同一张图再点一次收藏才 +1（`ON CONFLICT` 分支 `liked_count = liked_count + 1`）。这样 T-P2-08 的 1.0 才成立。若验收认为「收藏一次就该记 1」，T-P2-08 与规格的「新卡初始」会直接冲突，需要先改规格再改代码。

2. **`Like` 签名装不下 provenance 六列，另开了 `LikeCard`**。规格固定 `Like(imageID, taskID, reviewerType)`，但 `spec_json/prompt_compiled/negative_full/workflow_sha256/catalog_version/gene_id` 都是 `NOT NULL`，三个参数填不满。实现为：`Like` 委托 `LikeCard(PoolCard, reviewerType)`，`Like` 只写 `image_id/task_id/display_name`，其余列写空串与 `{}`，由 P3.5（基因）/P4（编译）回填。`Like` 的规格签名与语义未变。

3. **`Like` 收不到图片路径，sidecar 靠注入的 resolver**。规格的 `WriteSidecar(imagePath, card)` 需要路径，而 `Like` 只有 `image_id`。实现加了 `Pool.SetImageResolver(func(imageID) (string, error))` 与 `PoolCard.ImagePath`（`json:"-"`，不进 sidecar）：没配 resolver 也没给 `ImagePath` 时只写库、不写 sidecar。T-P2-02/T-P2-05 显式配置了 resolver。生产侧由 P4 出图后拿到真实路径再调用。

4. **sidecar 写入与数据库行不是同一事务**。DB 行先提交，再写 sidecar；sidecar 写失败会返回错误但**不回滚**已提交的卡。理由：用户点过的收藏不该因为磁盘问题消失，而 sidecar 缺失正是 `ScanAndRecover` 要兜底的场景。代价是极端情况下会出现「库里有卡、旁边没 sidecar」。

5. **sidecar 只有规格列出的 11 个字段，装不下权重因子**。恢复时 `rating_score/freshness/compatibility/pinned/reuse_count/liked_count` 全部丢失，只能按新卡口径重算（rating=3、liked=0、pinned=0、两系数=1.0）。因此「恢复后的 `final_weight` 与被删前一致」**不成立**，恢复保证的是「卡、卡内容、`liked_at` 一致」，不保证权重一致。这是规格字段表的直接后果，不是实现取舍。

6. **`reviewer_type` 缺省视为 `human`，但存储层不认缺省**。规格 API 表的 like body 只有 `{image_id, task_id}`，若缺省不补默认值，文档里那个 body 会永远 422，所以 HTTP 层把空串补成 `human`。存储层 `Like(...,"")` 仍然返回 `ErrNotHuman`。两层语义不同，T-P2-01 分别断言了（HTTP 传 `"agent"` → 422；存储层传 `""`/`"HUMAN"` → `ErrNotHuman`）。

7. **恢复时 `gene_id` 悬空则置 NULL**。若 sidecar 里的 `gene_id` 在 `zmf_gene_cards` 里已不存在，直接插入会触发外键失败、整批恢复中断。实现先查一次父表，查不到就写 NULL 继续，**不会**把悬空引用悄悄指向别的基因卡。代价：这种情况恢复出来的卡会永久丢掉 gene 关联。

8. **新增了 5 个规格错误码表未列出的码**。规格只为 P2 定义了 `pool_not_human`(422) 与 `pool_card_not_found`(404)。实现还需要：`INVALID_INPUT`(422，参数缺失)、`INVALID_JSON`(400，沿用 P0 同名码)、`INVALID_QUERY`(400，`include_hidden` 取值非法)、`POOL_INTERNAL`(500)、`POOL_NOT_CONFIGURED`(503，`PoolAPI.Pool == nil`)。全部沿用 P0 的大写通用码风格，未自创同义业务码。

9. **`warning` 的文案与阈值 5 是本次判断**。规格只要求「active 卡少于 5 张 → 响应含 `warning` 字段」，没给文案。实现取 `MinActiveCards = 5`、文案「活跃卡池不足 5 张，抽卡效果会明显下降，建议先多收藏几张」，用 `omitempty` 保证 ≥5 张时该键不出现。前端文案按纪律应走 `t()`，P6 需要把这个字符串接进 i18n。

10. **`ScanAndRecover` 是 `Pool` 的方法，不是包级函数**。规格写作 `ScanAndRecover(dir string) (restored int, err error)`，但恢复必须访问数据库，包级函数无处拿 `*sql.DB`。签名与返回值保持规格形状，只多了接收者。同批次还导出了 `CardIDForImage` 供调用方算 id（`Like` 只返回 error，调用方需要这个函数才能定位卡）。

11. **列表排序是本次决定**。规格未规定顺序，实现 `ORDER BY c.created_at DESC, c.card_id`（新卡在前，同秒用 card_id 兜底保证确定性）。没有 `ORDER BY final_weight`，因为规格没说卡池列表要按权重排序。

12. **未加索引**。DDL 与规格逐字一致，没有额外 `CREATE INDEX`。卡池规模是几十到几百张，全表扫描无压力；加索引会破坏「DDL 原文」的可核对性。

13. **时间以 RFC3339Nano 文本存进 `DATETIME` 列**，与 P1 的 `zmf_gene_cards` 一致；解析失败返回零值时间而不报错（只影响展示）。

14. **`PoolAPI` 未挂到 `internal/server`**。按 P6 才接线的约定，本阶段只保证 `PoolAPI.Handler()` 自洽，`Register(mux)` 可供 P6 直接调用。本阶段 4 条 HTTP 测试都是通过 `Handler()` 打的，没有走真实鉴权中间件——**鉴权未验证**是明确缺口。

15. **`Like` 的幂等语义是新增约定**。规格没写「重复收藏同一张图」怎么办。实现为不报错、`liked_count+1`、重写一次 sidecar。若验收期望重复 like 返回冲突码（如 409），需要新增一个码并改 T-P2-01 之外的测试。

16. **`freshness_factor` 与 `compatibility_factor` 恒为 1.0**。规格给了公式但没给这两个系数的算法，本阶段只保证它们参与乘法且默认为 1.0。`UpdateWeight` 会保留库内已有值，所以 P4 写入非 1.0 系数后重算仍然生效。

---

## 8. 下一阶段前置条件

P3（AI 导演层）开工前需确认：

1. 本阶段改动已由编排者提交为 `zmf: gacha P2 pool cards sidecar and recovery` 并打 tag `zmf-gacha-p2`；开工时 `git describe --tags` 应为 `zmf-gacha-p2`，`git status --short` 应为空。
2. 本报告第 4.2 条的三条门禁在提交后复跑仍为 `vet=0` / `pool 8 pass` / 全仓 36 包 ok。
3. `internal/zmf/pool` 的对外契约已冻结：`PoolCard` 的 JSON 标签就是 sidecar 契约（11 字段），`BaseWeight` 是权重唯一入口，`PoolAPI.Register` 是 P6 的挂载点。P3 只读卡池（`ListActive` / `Get`），不得写 `zmf_pool_cards`。
4. P3 若需要「来源卡不在活跃卡池」的判定，请用 `ListActive()` 的返回集，不要直接查库——隐藏卡必须被排除，这是 T-P2-03 钉住的行为。
5. 第 7 节第 1、5 条需要产品侧拍板：`liked_count` 首次是否记 1（影响 T-P2-08 与规格冲突）、恢复后权重是否允许与原值不同。这两条不阻塞 P3，但会阻塞 P4 的权重调参。
6. 若 P3 要在同一个 SQLite 文件上建表，`Open` 的 DSN 已带 `foreign_keys(1)`，新表的外键会真正生效——不要在建表脚本里另写一套不带 pragma 的 DSN。
