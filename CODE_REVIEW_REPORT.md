# ZMF 源码独立审查报告基线

> 审查日期：2026-11-29
> 审查分支：`review/zmf-v1-20261129`
> 父基线：`main` 分支 `61da34ddd987a4a77b1319eeb02cb36747450a00`；审查快照为 `review/zmf-v1-20261129` 分支最新提交，以该分支当前 SHA 为准。
> 目的：供外部高级模型进行安全、架构、正确性与可维护性审查。

## 1. 审查范围

### 后端与创作中心

- `zmf-backend/server.py`：本地 HTTP 服务、路由、只读/写入门禁。
- `zmf-backend/wallpaper_spec.py`：WallpaperSpec 2.0.1 校验与编译。
- `zmf-backend/workflow_v2.py`：MJ4.5 V2 参数化工作流与白名单保护。
- `zmf-backend/experiment_v2.py`：实验提交、输入同步、输出回收、哈希校验与恢复。
- `zmf-backend/night_experiment_control.py`：单进程夜跑控制器。
- `zmf-backend/experiment_review.py`：人工验收读写与图片服务。
- `scripts/run_night_experiments.py`：夜跑编排、预算与截止时间。
- `tests/`：安全、恢复、预算、锁顺序、HTTP 防护与合同回归。

### 独立客户端

- `client/cmd/handraw/`：桌面与 Web 入口。
- `client/internal/zmf/`：WallpaperSpec、工作流 binding、ComfyUI 客户端。
- `client/internal/jobs/`：任务队列、M1/M2 组级状态。
- `client/internal/server/`：本地 API、SSRF/路径/密钥边界。
- `client/internal/store/`：本地任务与输出记录。
- `client/web/`：创作中心前端。

## 2. 已记录的关键安全约束

- ComfyUI 地址仅允许无凭据、无查询、无片段的本机回环 URL。
- 夜跑控制 API 要求同源令牌、JSON Content-Type、确认标志与请求体上限。
- 全局写入锁防止并行夜跑；直接 CLI 不能绕过控制器占用执行期。
- `submitting` 是提交不明状态，不得自动重试；`accepted` 只做恢复，不重复生成。
- 输出路径必须 containment 校验，拒绝路径穿越、symlink/junction 与内容冲突。
- 人工选择与自动验收分账，自动 `pass` 不能写成 `selected=true`。
- 客户端正式入口不构造 Site/Updater/Telemetry，本地插件与用户主动配置的 provider 除外。

## 3. 建议重点审查的问题

1. **提交与恢复状态机**：`submitting → accepted → done` 在超时、进程退出、ComfyUI 重启和 history 清空时是否仍能保守恢复。
2. **锁与并发**：global lock、execution lock、controller lock 的获取顺序与 Windows 进程身份校验是否存在死锁或 PID 复用问题。
3. **HTTP 安全**：Host/Origin/Token 校验、DNS rebinding、请求体限制、只读模式与错误信息泄露。
4. **文件系统安全**：路径穿越、UNC/设备路径、symlink/junction、原子替换、哈希冲突与 TOCTOU。
5. **预算与截止时间**：恢复输出是否消耗预算、截止时间是否可被重置、慢哈希是否可能越过 deadline。
6. **客户端 local-only 边界**：是否仍有残留远程请求、遥测、更新、市场或账号路径。
7. **前后端合同一致性**：WallpaperSpec 字段、提示词编译、M1/M2 组级裁决与 ledger schema 是否一致。
8. **可维护性**：`server.py` 与 `experiment_v2.py` 的复杂度、错误处理、测试覆盖与文档准确性。

## 4. 当前验证基线

- 后端本次重跑：143 项，142 通过，1 跳过，0 失败。
- 客户端历史记录：`go test ./...`、`go vet ./...`、`go build ./...` 通过；本次上传环境无 `go`，未重跑。
- 406 项夜跑已完成，406 个输出文件存在且 SHA-256 一致。
- 406 项人工验收已最终确认：入选 43、备选 23、淘汰 337、未标注 3；三项未标注经用户确认为最终 `selection=null`。
- Y_PROBE 九项全部人工淘汰，本次同步不改变默认输出模式；详见 [最终人工验收汇总](HUMAN_REVIEW_FINAL_20261129.md)。

## 5. 审查输出建议

请按以下格式反馈，便于直接转成开发任务：

```text
严重度：Critical / High / Medium / Low
文件与行号：
问题描述：
触发条件：
可复现证据：
安全影响：
建议修复：
需要补充的回归测试：
```

如果未发现阻断问题，请明确说明审查覆盖范围、仍无法验证的部分，以及发布前必须完成的检查。
