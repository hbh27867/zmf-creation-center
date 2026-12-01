# 外键孤儿行核查记录（修复 2 前置）

- 核查时间：2026-12-01（UTC+8，吉隆坡）
- 对应方案条目：1.4 外键在连接池下失效；本文件记录改 DSN 之前现存孤儿行，**不自动清理**。
- 正式库路径：`%APPDATA%\zmf-client\db.sqlite`（`appdir.DBPath()`，`cmd/zmf/main.go:111` 调用 `store.Open`）。

## 核查方法

1. 开发服务当时在 3415 端口后台运行（pid 10544），持有该库；为避免占用其库文件或写入，没有直接打开正式库。
2. 将 `db.sqlite`、`db.sqlite-wal`、`db.sqlite-shm` 一并复制到临时目录 `%TEMP%\zmf-fkcheck\`（三者必须同拷，否则 WAL 未合并的提交会丢失）。
3. 对副本以只读 URI（`file:...?mode=ro`）打开，执行 `PRAGMA foreign_key_check`；全程未对正式库做任何写操作。
4. 核查器是临时 `go run` 程序，跑完已从仓库删除，未留下源码或产物。

## 核查结果

```
fk-check rows: 0
```

**现存孤儿行：0 行。** `foreign_key_check` 覆盖库内全部外键约束（`images.run_id → runs.id`、`zmf_spec.run_id → runs.id`、`zmf_evidence.image_id → images.id`、`zmf_evidence.task_id → zmf_spec.task_id`、`zmf_spec_catalog.task_id → zmf_spec.task_id`、`zmf_evidence_template(task_id,pass) → zmf_evidence(task_id,pass)` 等），均未发现指向缺失父行的子行。

## 同时记录的旧库上下文（只读）

```
v3 versions: v3-3:65
kv active: （无 zmf_catalog_active_version 键，即未激活任何版本）
spec rows w/o catalog row: 105
spec rows total: 210
```

说明：105 条夜跑 spec 既无 `zmf_spec_catalog` 旁表行、`data.spec.catalog_mode` 也为空；按修复 3 的新读取口径，这些行单独落到 `unknown` 段，不再被静默计入 `legacy_recipe`（A 臂）分母。

## DSN 现状（对照方案 1.4）

- `internal/store/store.go:197-200` `sqliteFileDSN` 本体只带 `busy_timeout(5000)`；`store.go:205-207` `sqliteOpenDSN` 在其之上追加 `&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)`，`Open`（`store.go:210`）使用后者。
- 外键与 WAL 是**按连接**生效的 pragma，因此必须随 DSN 带到池内每一条连接；`schema` 开头的 `PRAGMA foreign_keys=ON` 只覆盖初始化连接，不能替代 DSN 传递。
- 既有测试 `TestStoreOpenEscapesSpecialPathCharsInDSN`（`store_test.go:81`）钉死了 `sqliteFileDSN` 的精确返回串，故未改动该本体；运行效果与方案要求的 DSN 一致。
