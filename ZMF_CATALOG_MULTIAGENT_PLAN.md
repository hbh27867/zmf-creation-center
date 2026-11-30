# ZMF 图鉴迁移 · 多智能体夜间分工方案（执行用）

## 现状前提（决定分工形态）

阶段 1–3 的核心实现已在 2026-12-01 夜间施工落地并合并（`008d7ed` / `d5fc380` / `7fec14c` / `50b088a`）。因此本轮的多智能体不是“重写”，而是**分线验证 + 仅补缺口**；能并行的只有只读验证。

## 角色与文件所有权

| 代号 | 职责 | 可写范围 | 只读 |
|---|---|---|---|
| C0 主控 | 盘点、依赖裁决、闸门、合并、报告 | 仓库根 `ZMF_*.md`、`handoff/**` | 全部 |
| M1 legacy 线 | 校验 1083 行导入、幂等、405 守卫、ResolveLegacy、reference 403 | `internal/zmf/catalog/legacy*.go`、`internal/server/legacy_catalog_test.go` | `internal/store/**` |
| M2 v3 线 | 校验六轨转换、映射完整性、确定性、手工 5+5、ST-SG-01 | `internal/zmf/catalog/v3*.go`、`internal/store/catalog_v3.go` | `internal/server/**` |
| M3 双轨线 | 校验 catalog_mode、对照 90 条、盲审剥离、归因分段、dry-run | `internal/server/h_zmf_control*.go`、`cmd/zmf-ab-dryrun/**` | `web/**` |
| R 验收 | 17 条测试逐条对号、数据核对、出报告 | 无（只写 `handoff/ACCEPTANCE*.md`） | 全部 |

## 波次

| 波 | 内容 | 依赖 | 时长 |
|---|---|---|---|
| 0 | C0：源文件哈希/条数/分布、迁移现状、非空率 | 无 | 20 分钟 |
| 1 | M1/M2/M3 并行只读验证（各自跑 test + 数据核对） | 波 0 | 30 分钟 |
| 2 | C0：按 17 条闸门逐条比对，处理冲突 → HALT 或补丁 | 波 1 | 30 分钟 |
| 3 | R：合并后全量 go vet/test、数据抽检、写 `ZMF_CATALOG_REPORT.md` | 波 2 | 40 分钟 |

## 交接与冲突

- 交接文件沿用 `handoff/`：`heartbeat/<代号>.log`、`DONE_<代号>.md`、`HALT_<代号>.md`。
- 同一文件同一时刻只允许一个写者；M1/M2/M3 读到的 `internal/store` 归 M2，跨线改动一律交 C0。
- 任何人发现规则冲突写 HALT，不自行改测试、不猜数据。
- 闸门：`go vet ./...` 与 `go test ./...`；本仓存在 2 个既有红，需用户白名单口径。

## 监控与日志

- 每 30 分钟读心跳；45 分钟无心跳标 STALLED，不接管。
- 测试输出落 `handoff/test-output/`；HALT 原文保留，不摘要。

## 本次实际执行方式

单会话 C0 直接执行波 0–2（原因：上一轮三个后台智能体均出现环境漂移/网关超时，且本轮以只读验证为主，分派无增量）。结果见 `ZMF_CATALOG_GAP.md` 与 `ZMF_HALT.md`。
