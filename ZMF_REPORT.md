# ZMF v2 交付报告

日期：2026-11-30
范围：干净 `zmf-main` 仓库；网页与 Windows 客户端共用 Go 后端。此次为功能与安全验收交付，不是真实生产跑图验收。

## 交付物

- 网页版入口：`http://127.0.0.1:3415`
- 本地启动：`./dist/zmf-v2.exe web -port 3415 -no-open`
- Windows exe：`dist/zmf-v2.exe`
- SHA-256：`89ba188cf9504fef28ddd3a8870f57cb610ab931e431e1d64ee9e6609de6114d`
- 施工进度：`ZMF_PROGRESS.md`
- 多智能体任务书：`ZMF_V2_多智能体并行无人值守任务书.md`

## 自动化验证

- `go test ./...`：通过。
- `go vet ./...`：通过。
- `go build -o dist/zmf-v2.exe ./cmd/zmf`：通过。
- 前端：`node --test web/js/v2-*.test.js web/js/generate-zmf.test.js`，58/58 通过，0 跳过。

### 核心硬用例

1. 20261129 总计 406，四态 43 / 23 / 337 / 3，七计划计数一致，null 不进 rated 分母。
2. 创建系列恰好 15 槽，编号 1–15 各一次。
3. 同槽第三条同签名拒绝；不同槽允许同签名。
4. selected + motion fail 自动降 backup 且 motion_risk=1；series fail 自动降级。
5. filled / topping / filling / fix_spec / redesign / relock 配额规则有测试。
6. 12 候选无 selected 判 redesign，配额 0。
7. 竖版 Spec 为 portrait，720×1280，含上 15% / 下 20% 安全区。
8. 冻结后修改 409；unknown 不自动重提。
9. 夜跑结果只建候选，不自动写人工 selected。
10. 导入记录不可更新/删除，夜跑仓储拒绝写入 20261129。
11. 自由画布与夜跑配额隔离；生成完成先落 ZMF 路径和证据再标 done。
12. H3 未核实字段不发送；默认 mock，不触发付费调用。

## 数据与导入

### 图鉴迁移

- 源四库：STYLES 63、COLORS 170、LAYOUTS 123、SCENES 175、RECIPES 259。
- 迁移后：63 / 133 / 85 / 138 / 120。
- 排除 37 CR 色彩、38 LR 构图、37 场景、139 配方。
- 53 个生产风格、10 个非生产风格；120 个配方保持 auto=false。
- 548 条否定句原文保留；未覆盖正式图鉴或四库。
- 15 槽模板，每槽 4 秒，总 60 秒；原因映射 15 类（11 compiler、4 track）。

### 20261129 只读实验导入

独立验收库：`C:\tmp_zmf\zmf_v2_import_audit_20261130_0515\db.sqlite`。
机器可读审计：同目录 `audit.json`。
源 CSV SHA-256：`ac3cf3c78666e0d9ad9862147d4e0f3364abc3df926447c3a283338d9b39e357`，导入前后相同。

| 计划 | 总数 | selected | backup | rejected | null |
|---|---:|---:|---:|---:|---:|
| X1 | 30 | 16 | 6 | 6 | 2 |
| X2 | 54 | 14 | 5 | 35 | 0 |
| X3 | 120 | 5 | 7 | 108 | 0 |
| X4 | 23 | 0 | 0 | 23 | 0 |
| X6 | 160 | 4 | 1 | 154 | 1 |
| X7 | 10 | 4 | 4 | 2 | 0 |
| Y_PROBE | 9 | 0 | 0 | 9 | 0 |
| 合计 | 406 | 43 | 23 | 337 | 3 |

- 首次 inserted=406；第二次 inserted=0、existing=406。
- previewOnly=406、missingPreview=0。
- spec / evidence / images / runs / FTS 各 406。
- 全部 scope=experiment、batch_id=20261129、imported=1，series/slot 为空。
- 337 条 rejected 的 reject_reason 全空；3 条 null 未补标注；推断标注字段全空。
- 重导前后快照一致：`03be9fd4bbe4f1c00f15417a7b38e9270ae46509a0d77abb08ba2b148c152766`。
- SQLite integrity_check=ok。

当前客户端运行验收库 `C:\Users\hello Teng\AppData\Roaming\zmf-client\db.sqlite` 是独立干净实例：spec/evidence/images 均为 0，未导入 20261129；1 series、15 slots、0 candidates。独立实验导入结果未冒充运行库结果。

## 夜跑

- 状态机：planned → compiled → submitting → submitted → running → succeeded；confirmed failed 和 unknown 独立处理。
- 冻结：计划定义、item 定义与 spec hash 落库后不可修改；冻结后返回 409；重复冻结/启动幂等。
- 崩溃恢复：启动时将遗留 submitting 转 unknown；禁止重复 POST；submitted/running 只按 task ID 查询。
- 409 锁冲突：1 / 2 / 4 / 8 / 16 秒退避，最多 5 次。
- 对账：状态不明只按 request/task ID 查询；本地无 request-id 查询端点时保持 unknown。
- 回写：事务化写 night run/image/spec/evidence/candidate/item/event；不写 legacy 图、不写人工判定、不触碰导入 ledger。
- 日志：`C:\Users\hello Teng\AppData\Roaming\zmf-client\logs\nightrun-events.jsonl`。
- 结算报告目录：`C:\Users\hello Teng\AppData\Roaming\zmf-client\nightrun\reports`；输出 JSON 与 Markdown。
- 预算语义：plan budget 上限 406；无人值守总 quota 硬上限 75，二者未混用。

### 本次真实冻结验收

- plan：`nightplan_95231bd299ae33b54a4aad06`
- status=frozen，budget=75，15 items，总 quota=75。
- 15/15 spec_hash 完整；全部 item=planned。
- started_at / last_heartbeat_at 为空。
- 事件仅 create、freeze 两条；night result run/candidate 均为 0。
- 服务重启后仍为 frozen；未调用 start。

## H3

- 已读官方创建与查询文档，并记录于 `internal/h3/http.go`：
  - https://platform.minimax.io/docs/api-reference/video-generation-v2-create
  - https://platform.minimax.io/docs/api-reference/video-generation-v2-query
- 已实现真实客户端与 mock；默认 mock。
- 创建：`POST https://api.minimax.io/v2/video_generation`。
- 查询：`GET https://api.minimax.io/v2/query/video_generation/{task_id}`。
- 鉴权：Bearer API key，仅从 keyring 读取，不回传 HTTP 调用方。
- 请求只发送已核实字段；提交结果缺 task ID 时转 unknown；下载不带鉴权头。
- 未验证：付费真实调用、真实任务结果下载、本地首帧转公网 HTTPS URL/data URI。

## 真实浏览器验收

REAL API 模式，八个导航页逐页点击验收：

- 今日：1 活跃系列、0/15 人工主选、0 待审、1 发布。
- 世界观：15 槽，锁字段禁用，授权参考图正常。
- 晨审：15 槽、0 候选，无 null 文本。
- 组装：15 卡片，无对象字符串。
- 动态化：15 片段条，空片段与空 cut_sheet 正常。
- 夜跑：15 行，预算 75 / 406，frozen。
- 配额：15 槽 S3，总 quota 75，主攻 52 / 备用 23。
- 发布：1 条本地登记，播放 123、完播率 42.5%。

八页均无 null、undefined、NaN、[object HTMLElement] 独立文本、错误面板或破图；console error/warn/assert 为 0。

## 未完成项

- 未真实 ComfyUI 出图，未验证生成速度、图像质量和实际夜跑吞吐。
- 未启动夜跑，watchdog 长时运行与次日恢复仅自动化测试覆盖。
- 未调用付费 H3；真实账单、任务延迟、结果下载未验证。
- H3 本地首帧到公网 URL/data URI 的传递未解决。
- 独立 20261129 实验库未自动并入客户端正式数据目录。

## 次日人工复核清单

1. 确认正式图鉴、四库、拼装器、生产工作流与自由画布未变化。
2. 抽查 406 行源 CSV 与导入 Spec/evidence，重点 3 条 null 和 337 条 rejected。
3. 检查冻结计划 15 槽 reference、seed、quota 与 spec_hash。
4. 确认磁盘、ComfyUI 健康、输出目录和 API token 后再决定是否 start。
5. 首次真实夜跑先小批次；观察 submitting、unknown、409 与 watchdog 日志。
6. 次日核对 run/image/spec/evidence/candidate 数量及每槽填充率，不把自动候选当人工入选。
7. 人工复核晨审九维、主备选和组装顺序；H3 通过后再登记发布指标。

## 安全边界

- 不修改 MOSS / Krea2 模型、LoRA、采样器、步数、CFG、放大倍率或依赖版本。
- 不改既有测试期望，不加跳过。
- 不写 reviewer_type=human；自动结果不等于人工入选。
- 不覆盖历史 ledger，不补 null/rejectReason。
- 不 push，不创建或修改远程 Issue / PR / 评论。
