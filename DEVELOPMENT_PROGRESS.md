# ZMF 开发进度（2026-11-29）

本文件用于独立代码审查，记录当前源码状态、验证结果与未完成事项。瞬时运行状态以各计划 `ledger.json` 为准；历史证据文件只代表其记录时间点的结果。

## 1. 项目组成

- `handraw-skill/`：ZMF 创作中心前端、提示词资产与参考库。
- `zmf-backend/`：本地 API、WallpaperSpec 编译、MJ4.5 V2 工作流、实验执行与人工验收。
- `scripts/`：候选构建、实验计划、夜跑编排、恢复与汇总工具。
- `tests/`：后端回归测试。
- `evidence/v2_candidate/`：候选包、实验图、实验计划与验证证据。
- `client/`：独立 ZMF 桌面客户端源码快照，来源于 `yang0/handraw-client` fork，保留 MIT 署名。

## 2. 当前完成项

### 2.1 WallpaperSpec 与出图合同

- 合同版本：`ZMF-WPS-2.0.1`，schema 2。
- 已对齐 21 个必填字段、NFKC 与 Python 空白规范化、420 字限制、主体/环境占比、正向环境数组、64 位 hash、风格黑名单、九宫格、自然语言/bbox 编译与条件负向词。
- 默认 MJ4.5 V2 工作流保持正向 `76.value`、负向 `26.text`、种子 `16.seed` / `276.noise_seed`、输出 `437=moss_base` / `407=krea2_refine`、`size=nil`；客户端不注入分辨率。
- M1/M2 使用同一 creative task 的单采/二采组级裁决；`task_id` 是组级键，人工选择与自动 `automatic_verdict.pass` 分账。

### 2.2 夜跑执行与恢复

- 支持 7 个计划、全局 406 输出、12 小时上限。
- 默认 dry-run；真实执行需要 `--run --confirm-live-write`。
- 单进程控制器支持控制窗口与只读观察窗口共享状态，关闭窗口不会停止独立 runner。
- 全局写入锁、提交门禁、停止请求、预算/截止时间恢复、accepted 输出恢复均已实现。
- 输入同步修复：执行前把固定源图复制到 ComfyUI `input` 命名空间。
- 输出回收修复：`recover_one` 先把 ComfyUI 输出复制到夜跑计划目录，再校验哈希并标记 `done`；拒绝越界、链接和目标内容冲突。

### 2.3 406 项夜跑

- 完成时间：`2026-11-29T10:02:25+08:00`。
- 状态：`completed`，406/406 输出完成。
- 计划分布：X1 30、X7 10、X4 23、X2 54、X3 120、X6 160、Y_PROBE 9。
- 406 个文件已逐项核对存在、字节数与 SHA-256。
- 自动完成不等于人工入选；当前人工结论以各计划 `ledger.json` 为唯一真相。

### 2.4 人工验收

- 验收模块：`zmf-backend/experiment_review.py`。
- 验收页面：`zmf-backend/experiment_review.html`。
- 支持七组计划筛选、Y_PROBE 三臂并排、原尺寸大图、全屏键盘审片与人工选择保存。
- 写入前校验输出文件和 SHA-256；自动结果不能直接写成人工入选。
- 406 项人工验收已最终确认：入选 43、备选 23、淘汰 337、最终未标注 3。
- 三项 `selection=null` 是用户明确确认的最终状态，不是待确认；Y_PROBE 九项全部人工淘汰，不代表任何臂胜出，也不改变 bbox 默认模式。
- 脱敏摘要与各计划 ledger SHA-256 见 [`evidence/v2_candidate/human_review_final_20261129.json`](evidence/v2_candidate/human_review_final_20261129.json)；原始 ledger 仍只保存在本机夜跑目录。
- 406 项已最终确认：入选 43、备选 23、淘汰 337、未标注 3。
- 三项未标注经用户明确确认为最终 `selection=null`，不是遗漏或待确认项。
- 详见 [最终人工验收汇总](HUMAN_REVIEW_FINAL_20261129.md)。

### 2.5 独立桌面客户端

- 本地 MJ4.5 V2 生图、WallpaperSpec 2.0.1、本机图库、配方、画布、插件、设置等 10 个主要页面已完成候选级验收。
- local-only 边界已落实：正式入口不连接账号、余额、社区、发布、遥测、在线更新、远程市场与远程安装。
- 客户端源码快照位于 `client/`，不包含 `.git/`、`.local/`、构建产物或本机凭据。

## 3. 验证结果

### 本次上传前重跑

- 后端：`python -m unittest discover -s tests -v`
  - 143 项，142 通过，1 跳过，0 失败。
  - 跳过项：`test_symlinked_output_is_rejected`，原因是当前 Windows 环境不允许创建 symlink。

### 已有记录，未在本次上传前重跑

- 客户端：`go test ./... -count=1 -timeout=180s` 通过。
- 客户端：`go vet ./...`、`go build ./...` 通过。
- 客户端隔离浏览器验收：10 个主要页面 10/10 可运行。
- 本次上传环境 shell 中没有 `go` 命令，因此客户端结果按历史验证记录标注，不冒充本次重跑。

## 4. 安全与数据边界

- 未上传 `.local/`、`migrations/backups/`、`evidence/v2_candidate/audit_backups/`、缓存、构建产物或运行台账。
- 未上传 API key、控制令牌或真实凭据；扫描命中项均为测试用假 token。
- 正式图鉴、四库、拼装器与生产工作流不因本次源码上传而修改。
- `evidence/` 中部分历史 JSON 可能存在编码或快照时效问题，应结合代码与当前 ledger 复核。

## 5. 待完成事项

1. 按实验臂和配对关系复盘最终人工验收结果，确定默认输出模式与参数建议。
2. 生成正式写回候选清单，经用户批准后再决定是否写回正式图鉴或四库。
3. 独立客户端构建 Windows `.exe`，完成安装/启动/图标交付验证。
4. 对客户端与后端接口做端到端联调，确认实际 8191 服务端原子 M1/M2 写入。
5. 根据独立审查结果修复问题并补充回归测试。
