# ZMF 晨审闭环差距盘点（只读基线）

基线：2026-11-30，HEAD `0640b9c` 之上的未提交工作树。仅审阅源码，未写业务数据，未提交真实图片或 H3 任务。

| # | 要求 | 状态 | 证据与差距 |
|---|---|---|---|
| 1 | 24 图快筛、Space 写 triage_pass、隐藏标签 | 部分 | `internal/zmfseries/service.go:333` 定义 triage；`web/js/views/v2-review.js:98` 每次渲染全部卡片，无 24 图分页、Space 快捷键，并直接显示槽位、ID、语义签名。 |
| 2 | 仅快筛通过者二审；同槽并排；已选主图参考 | 缺失 | `web/js/views/v2-review.js:115` 单候选检查器，没有同槽并排及主图参考；后端 `service.go:433` 有二审前置校验。 |
| 3 | 四态、null_note、0 撤销留痕 | 部分 | `internal/zmfseries/models.go:12` 四态齐全；`service.go:442` 校验 null_note；没有独立撤销/历史记录表，当前直接覆盖候选行。 |
| 4 | 淘汰原因或显式暂不归因、持续计数 | 部分 | `service.go:451` 要求原因但无“暂不归因”；`ZMF_REASON_MAP.json:10` 仅 15 条，无队列未归因统计。 |
| 5 | 入选/备选后五维一致性与五维可动性 | 已有 | `service.go:24` 两组 key；`service.go:460` 调用 `validateDimensions`；`service.go:498` 强制恰好五项且失败有原因。 |
| 6 | 自动降级 motion_risk / series_mismatch | 已有 | `service.go:471` 系列失败降级，`service.go:476` 动态失败降级并写 risk；旧测试覆盖。 |
| 7 | Tab 揭晓系列、槽位、配方、pass、prompt | 部分 | `v2-review.js:64` 只有九维 Tab；系列/槽位在树和标题始终可见，配方与 prompt 当前不显示，但不是完整 Tab 遮蔽。 |
| 8 | 主线/小样/竖版独立队列与统计 | 缺失 | `internal/store/v2_repository.go:393` 候选来源硬编码 production；候选模型无 scope/orientation/batch 字段；前端无三类队列。 |
| 9 | 主备数量与 S1–S6 自动更新 | 已有 | `internal/zmfseries/service.go:492` 保存后刷新；`quota.go:158` S1–S6；`quota.go:191` null 不计分母。尚需限定 production/landscape。 |
| 10 | H3 仅允许人工主选且双检通过 | 缺失 | `internal/server/h_h3.go:73` 解码后直接 Submit，无候选/人工复核查询；`v2_integration.go:22` 仅注入 mock client。 |
| 11 | 淘汰样本盲评、推翻率、批次回写与预警 | 缺失 | 无抽样接口、盲评响应、批次推翻率字段或黄/红预警代码。 |
| 12 | 每次保存导出 CSV | 缺失 | 无 review ledger CSV 导出函数或保存后调用；SQLite 已有候选、证据和 Spec 可作为真相源。 |

## 已确认可复用

- 人工候选登记已有生产证据校验：`CandidateSourceSlots` 排除 imported 与 selected/human_verdict 已写的夜跑候选。
- 候选图片不可替换：`service.go:398`。
- 九维不是自动评分：失败原因必须由人工请求提交，系统只做结构校验与降级。
- null 在配额统计中单独计数：`quota.go:194`。
- SQLite 的 `zmf_spec` 已有 `orientation` 与 `scope`（`internal/store/v2_schema.go:69`、`:71`），无需重建正式数据。
- H3 默认 mock，真实付费客户端必须显式构造：`internal/server/h_h3.go:19`、`:26`。

## 实施边界

不改既有测试期望，不增加 t.Skip；不自动填写任何人工判定；不写 reviewer_type=human；不改 2026-11-29 验收批次；不动自由画布。本轮真实图片生成另依用户明确授权执行，真实 H3 仍禁止。
