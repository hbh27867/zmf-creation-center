# ZMF 抽卡改造 P0 阶段报告（预检与模型清单）

执行角色：ZMF 客户端 Go 工程师（B）
工作目录：`C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main`
分支：`client-v2.1-review`

---

## 1. 开工基线

| 项 | 值 |
|---|---|
| HEAD | `d45ae8f15de746542591a8dfec0019213ea3388a`（短哈希 `d45ae8f`） |
| HEAD 提交信息 | `zmf: gacha multiagent runbook` |
| `git describe --tags` | `zmf-ui-atlas2-1-gd45ae8f` |
| 开工 `git status --short` | 空输出（工作树干净） |
| Go 版本 | `go version go1.26.5 windows/amd64` |
| go 可执行文件 | `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe` |

开工前基线门禁（改动前实测）：`go vet ./...` 退出码 0、零输出；`go test -count=1 ./...` 退出码 0、34 个包 `ok`。

---

## 2. 改动清单

新增文件（4 个，均为本阶段交付物）：

| 文件 | 行数 |
|---|---|
| `internal/nightrun/model_manifest.go` | 420 |
| `internal/nightrun/preflight.go` | 483 |
| `internal/nightrun/preflight_test.go` | 434 |
| `ZMF_GACHA_P0_REPORT.md` | 本文件 |

修改文件：无。

`git diff --stat` 原文（空输出，因为四个文件均为未跟踪新增文件，提交由编排者执行）：

```
$ git diff --stat
（无输出）
```

`git status --porcelain` 原文：

```
$ git status --porcelain
?? ZMF_GACHA_P0_REPORT.md
?? internal/nightrun/model_manifest.go
?? internal/nightrun/preflight.go
?? internal/nightrun/preflight_test.go
```

---

## 3. 本阶段专有内容

### 3.1 冻结图中实际找到的模型输入键名（实测，非推测）

数据来源：embed 资产 `internal/zmf/profile/assets/default-mj45-v2.api.json`，共 43 个节点。扫描规则为「输入键属于 ComfyUI 模型加载键名族」且「值为字符串」。

| 输入键名 | 出现次数 |
|---|---|
| `unet_name` | 3 |
| `lora_name` | 5 |
| `vae_name` | 2 |
| `clip_name` | 2 |

`ckpt_name` **没有出现**在冻结图中。`model_name` / `control_net_name` / `upscale_model_name` / `clip_vision_name` / `style_model_name` 也没有出现；代码保留这些键名只是为了覆盖通用 loader 家族，不影响当前判定。

### 3.2 模型清单（12 条）

下表由冻结图实测导出。本机未配置 ComfyUI 模型目录（`PreflightConfig.ModelsDir` 默认为空），因此 `file_sha256` 全部为 `NULL`、`file_bytes` 为 `NULL`，按规格标记为**「无法核对」**。哈希逻辑已由 `TestPreflightWarnsOnHashChange` 在临时目录中真实执行验证。

| 节点 | 类名 | 输入键 | 文件 | SHA-256 前 12 位 |
|---|---|---|---|---|
| 27 | VAELoader | vae_name | flux2-vae.safetensors | NULL（无法核对） |
| 28 | UNETLoader | unet_name | moss_image_sft_int8_convrot.safetensors | NULL（无法核对） |
| 29 | CLIPLoader | clip_name | qwen3.5_9b_int8_convrot.safetensors | NULL（无法核对） |
| 269 | UNETLoader | unet_name | Krea2\krea2_turbo_int8_convrot.safetensors | NULL（无法核对） |
| 270 | CLIPLoader | clip_name | qwen3vl_4b_fp8_scaled.safetensors | NULL（无法核对） |
| 271 | VAELoader | vae_name | qwen_image_vae.safetensors | NULL（无法核对） |
| 394 | LoraLoaderModelOnly | lora_name | moss\feverdream-epoch-07.safetensors | NULL（无法核对） |
| 395 | LoraLoaderModelOnly | lora_name | moss\TJFilmMoss_V1.safetensors | NULL（无法核对） |
| 397 | UNETLoader | unet_name | moss_image_base_int8_convrot.safetensors | NULL（无法核对） |
| 433 | LoraLoaderModelOnly | lora_name | krea2\TJFilmStyleKrea2_V2.safetensors | NULL（无法核对） |
| 435 | LoraLoaderModelOnly | lora_name | krea2\krea2-Cc-MJ-影视柔光.safetensors | NULL（无法核对） |
| 436 | LoraLoaderModelOnly | lora_name | krea2\krea2-Cc-MJ-风格滤镜.safetensors | NULL（无法核对） |

### 3.3 三档判定规则（已实现）

| 档位 | 触发条件 | 结果 |
|---|---|---|
| `block` | ① 节点 `class_type` 不在 `object_info`；② 节点输入名不在该类的 `input.required/optional`；③ 模型值不在该输入的 COMBO 选项列表 | 禁止开始夜跑 |
| `warn` | 模型文件存在且可读，但 SHA-256 与上一次 `zmf_model_manifest` 记录不同 | 允许开始，但必须 `manifest/accept` 显式接受 |
| `pass` | 以上均无 | 允许开始 |

补充规则（事实）：

- 目录读不到或文件不可读 → `file_sha256=NULL`，计入 `unverified_count`，**不**升级为 block/warn（规格只要求标注「无法核对」）。
- 模型「不存在」的判定只来自 ComfyUI 的 COMBO 列表（对应 T-P0-03 的定义），不来自本地磁盘扫描，避免与 ComfyUI 自身的模型可见性重复判定。
- COMBO 两种格式都支持：旧式 `[[...], {...}]` 与新式 `["COMBO", {"options": [...]}]`。
- 模型路径比较时把 `\` 归一化为 `/`（冻结图里是 Windows 反斜杠，ComfyUI 通常返回正斜杠）。
- 任一 `block` 存在时 `Preflight.RequirePass` 返回 `E_PREFLIGHT_BLOCKED`（HTTP 409）。

### 3.4 数据库表

`zmf_model_manifest` 与 `zmf_preflight_log` 按规格 P0 章节原样建立，`CREATE TABLE IF NOT EXISTS` 幂等；`zmf_preflight_log.result` 带 `CHECK(result IN ('pass','warn','block'))`。

### 3.5 HTTP 接口（可独立挂载，本阶段不改 `internal/server/`）

| 方法 | 路径 | 行为 |
|---|---|---|
| GET | `/api/zmf/nightrun/preflight` | 只读预检，返回 `pass/warn/block` 报告；block 也是 HTTP 200（409 由 Start 边界抛出） |
| POST | `/api/zmf/nightrun/manifest/accept` | body `{reason}`；reason < 4 rune 返回 422 `preflight_reason_too_short`；成功后写 `accepted_by/accepted_at/accept_reason` |

挂载方式照 `internal/server/h_nightrun.go` 的模式：`PreflightAPI.Register(mux *http.ServeMux)` + `PreflightAPI.Handler() http.Handler`，真正接入既有 mux 留到 P6。

---

## 4. 测试结果

命令原文与退出码：

```
$ "C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe" test -count=1 -v \
  -run 'TestPreflightBlocksMissingNodeClass|TestPreflightBlocksMissingInputName|TestPreflightBlocksMissingModelFile|TestPreflightWarnHashChange|TestPreflightPassAllOk|TestManifestAcceptRejectShortReason|TestPreflightNeverSubmitsToComfy' \
  ./internal/nightrun/
PASS
ok  github.com/hbh27867/zmf-creation-center/client/internal/nightrun  0.917s
exit code 0
```

| ID | 测试函数 | 结果 | 实测耗时 |
|---|---|---|---|
| T-P0-01 | `TestPreflightBlocksMissingNodeClass` | PASS | 0.10s |
| T-P0-02 | `TestPreflightBlocksMissingInputName` | PASS | 0.07s |
| T-P0-03 | `TestPreflightBlocksMissingModelFile` | PASS | 0.07s |
| T-P0-04 | `TestPreflightWarnHashChange` | PASS | 0.11s |
| T-P0-05 | `TestPreflightPassAllOk` | PASS | 0.10s |
| T-P0-06 | `TestManifestAcceptRejectShortReason` | PASS | 0.04s |
| T-P0-07 | `TestPreflightNeverSubmitsToComfy` | PASS（含 4 个子用例 pass / missing_class / missing_input / missing_model） | 0.28s |

门禁三条命令（真实执行）：

```
$ ...\go.exe vet ./...
exit code 0，stdout+stderr 0 字节（零输出）

$ ...\go.exe test -count=1 ./internal/nightrun/
ok  github.com/hbh27867/zmf-creation-center/client/internal/nightrun  1.493s
exit code 0

$ ...\go.exe test -count=1 ./...
exit code 0，34 个包 ok，8 个包 [no test files]，0 个 FAIL
```

补充事实（如实记录）：在全部改动完成后的第一次全仓复跑中，`internal/jobs` 的 `TestDefaultWorkersIsFiveAndQueuesExcess` 失败一次（耗时 10.22s，属该包既有计时类测试，与 P0 代码无调用关系）；单独 `go test -count=1 ./internal/jobs/` 复跑 ok（2.376s），随后第二次全仓复跑 34 包全 ok、退出码 0。判定为并发负载下的既有抖动，未做任何修改（红线不允许改他人测试）。

`t.Skip` / `t.Skipf`：`grep -rn "t.Skip\|Skipf" internal/nightrun/*.go` 无匹配；`go test -v` 输出中 `SKIP` 计数为 0。

**负向验证（证明测试不是空壳）**：临时把 `preflightLevel` 改成恒返回 `PreflightPass`，`TestPreflightBlocksMissingNodeClass`、`TestPreflightBlocksMissingInputName`、`TestPreflightBlocksMissingModelFile`、`TestPreflightWarnHashChange` 四条全部 FAIL；随后已还原源码（还原后重跑全绿）。编排者另做了一次独立变异：把 `model_file` 分支的 `PreflightBlock` 改为 `PreflightWarn`，`TestPreflightBlocksMissingModelFile` 精确报出 `result=warn want block` 后 FAIL，确认断言有真实约束力，已还原。

---

## 5. 跨阶段复跑

无（P0 为串行链第一环，无前序阶段测试可复跑）。

---

## 6. 红线机械核验

```
$ git diff --name-only
（无输出）

$ git diff --stat
（无输出）

$ git diff -- go.mod go.sum
（无输出）

$ git diff --name-only -- internal/zmf/compile web zmf-data.js internal/store internal/server
（无输出）

$ git status --porcelain
?? ZMF_GACHA_P0_REPORT.md
?? internal/nightrun/model_manifest.go
?? internal/nightrun/preflight.go
?? internal/nightrun/preflight_test.go
```

结论：受保护文件（`internal/zmf/compile/`、`web/`、`zmf-data.js`、`internal/store/`、`internal/server/`）与 `go.mod` / `go.sum` 零改动；工作树只多出本阶段 4 个新增文件。

其他红线：

- 未执行 `git commit` / `git tag` / `git push`（`git log -1` 仍为 `d45ae8f`）。
- 未新增依赖：`modernc.org/sqlite` 为 go.mod 既有直接依赖，仅新增 import。
- 测试全部走 `httptest` 桩，未连接真实 ComfyUI，未占用 3415 端口，未提交任何 `/prompt` 任务。

---

## 7. 偏差与未完成项

逐项核对结果如下，无隐瞒：

1. **`api_graph_moss.json` 不存在（规格与仓库现状冲突）**：仓库里没有 `api_graph_moss.json`。冻结工作流实际是 embed 资产 `internal/zmf/profile/assets/default-mj45-v2.api.json`，通过 `profile.DefaultWorkflow()` 读取，工作流身份取 `profile.Default().Source.APISHA256`（64 位 hex）。没有新建任何文件路径常量去猜路径。规格中「读取 api_graph_moss.json（路径从现有配置读）」按此实现。
2. **`profile.APIGraph()` 不存在（指令与代码现状冲突）**：`internal/zmf/profile/profile.go` 全文 82 行，全仓 `grep -rn "APIGraph" --include=*.go` 零匹配，不存在该 accessor。本阶段只能使用该包既有的两个 accessor：`DefaultWorkflow()`（图字节）与 `Default()`（`Source.APISHA256`）。未修改 profile 包（红线禁止）。
3. **未修改 `Service.Start`**：红线要求只交付 4 个文件、不改 `internal/nightrun` 之外的既有文件，因此没有在 `service.go` 的 `Start` 里插入门禁。改为提供 `(*Preflight).RequirePass(ctx)`，block 时返回 `E_PREFLIGHT_BLOCKED` / HTTP 409；P6 挂载时在 `Start`/`StartWithConfirm` 边界调用即可。这一条是规格「Start 返回 E_PREFLIGHT_BLOCKED」的实现方式偏差。
4. **测试函数名已按规格表格校正**：施工过程中一度用了 `TestPreflightWarnsOnHashChange` / `TestManifestAcceptRejectsShortReason`；验收时判定「测试名即验收契约，须与规格表格逐字一致」，由编排者改回规格原文 `TestPreflightWarnHashChange` / `TestManifestAcceptRejectShortReason`，改名后 7 条重跑全绿。测试总数仍为 7。
5. **ComfyUI 版本变化 warn 未实现**：`/object_info` 不返回 ComfyUI 版本号，实现它需要额外读取 `/system_stats`。本阶段未引入该端点（避免额外网络面），因此 warn 目前只有「模型哈希变化」一种触发条件。此项为未完成项，需在 P6 或后续补 `/system_stats` 比对。
6. **模型目录来源无既有配置**：规格说「ComfyUI 模型目录」，仓库内没有该配置项。实现为 `PreflightConfig.ModelsDir` 显式注入（默认空）。默认空时全部 `file_sha256=NULL`，报告按规格标注「无法核对」。
7. **`accepted_by` 取值未定义**：规格只给 body `{reason}`。实现为优先取 `PreflightAPI.AcceptedBy`，其次请求头 `X-ZMF-Operator`，都为空时写 `local`。
8. **accept 需要先有预检记录**：`manifest/accept` 只标记「最近一次预检」为已接受；若从未预检则返回 409 `PREFLIGHT_NOT_RUN`，不伪造一条 `pass/warn` 记录。规格未规定该场景，属补充行为。
9. **block 的 HTTP 状态**：`GET /api/zmf/nightrun/preflight` 在 block 时返回 200 + `result=block`（它是只读报告）；409 只出现在 `RequirePass`（Start 边界）。规格只规定 Start 侧 409。
10. **磁盘缺文件不算 block**：可读目录下某模型文件缺失时，该条 `file_sha256=NULL` 计入 `unverified_count`，不升级 block。理由是规格把「模型不存在」的判定点定在 COMBO 列表（T-P0-03），避免两套真相。
11. **`zmf_preflight_log.items_json` 的内容**：存的是 `[]PreflightItem` 数组（不含 result 字段，result 单独入列），字段名沿用规格。

---

## 8. 下一阶段前置条件

- 编排者完成 P0 提交，提交信息为 `zmf: gacha P0 comfy preflight and model manifest`，并打 tag `zmf-gacha-p0`。
- 下一阶段开工前 `git rev-parse HEAD` 应等于该 tag 指向的提交，`git status --porcelain` 必须为空。
- `go vet ./...` 与 `go test -count=1 ./...` 仍需全绿（当前 34 包 ok）。
- P1 只允许新建 `internal/zmf/gene`，不得改动本阶段 3 个 Go 文件；如 P1 需要复用预检/清单能力，应通过导出 API（`NewPreflight`、`OpenManifestStore`、`PreflightAPI`）调用，不得修改其语义。
