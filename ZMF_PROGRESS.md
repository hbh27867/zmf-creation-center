# ZMF v2 施工进度

日期：2026-11-30

## 已交付

- v2 数据模型、迁移、只读导入边界与 15 槽 / 60 秒模板。
- 系列、九维晨审、自动降级、组装、竖版 Spec、S1–S6 配额、发布记录 API。
- 夜跑状态机、冻结、CAS、锁、崩溃恢复、对账、watchdog、结算与 JSONL 日志。
- H3 官方契约客户端、mock、任务查询、下载恢复与 cut_sheet。
- 网页与桌面共用的 v2 导航和八个工作页面。
- Windows 客户端构建与本地网页服务构建。

## 验证结果

- 前端 Node 测试：58/58。
- Go：`go test ./...`、`go vet ./...`、`go build` 全部通过。
- 独立 20261129 导入：首次新增 406，第二次新增 0 / 已存在 406；四态 43/23/337/3；SQLite integrity_check=ok。
- 真实浏览器：今日、世界观、晨审、组装、动态化、夜跑、配额、发布八页通过；无错误面板、破图或 null/undefined/NaN/[object HTMLElement] 文本，console error/warn 为 0。
- 当前运行验收库：1 series、15 slots、0 candidates、1 frozen night plan、15 planned items、总 quota 75、15 spec hashes、2 events、0 clips、1 publish。
- 当前运行验收库没有导入 20261129；406 行证据来自独立导入验收库，二者未混用。

## 明确未执行

- 未真实 ComfyUI 出图。
- 未启动夜跑。
- 未调用付费 H3。
- 未 push，未操作远程 Issue / PR。
- 未修改正式图鉴、四库、拼装器、出图工作流或自由画布。

## 待人工决定

- H3 本地首帧如何转换成官方可访问的公网 HTTPS URL；当前严格拒绝不安全地址。
- 是否将独立实验库接入正式客户端数据目录。
- 次日是否解除冻结并启动真实夜跑。
