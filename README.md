# ZMF 国风壁纸创作中心客户端 v1

基于 **手绘风 Handraw** 的 Windows / macOS 桌面客户端改造版，面向本机 MOSS 国风壁纸创作。作品、提示词、参考图、任务记录与 API Key 保存在本机。

## 当前边界

- 默认使用本机 ComfyUI 的 MJ4.5 V2 工作流，输出 MOSS 基础图与 Krea2 精修图。
- WallpaperSpec 合同为 `ZMF-WPS-2.0.1`，生图入口提交原始创作输入，由 `POST /api/zmf/generate` 统一解析、校验、编译、验证并入队；`directPrompt` 不作为编译链旁路。
- 不连接原网站账号、余额、社区、发布、遥测、在线更新或远程市场。
- 用户主动配置的第三方 OpenAI 兼容接口、本地 Harness、本地插件与本地导入仍可使用。
- 当前为 v1 候选版本；在线更新仅接受 ZMF 仓库发布的签名校验文件与校验通过的二进制。

## 运行

需要 Windows 10 / 11（`amd64` 或 `arm64`）与系统 WebView2。本机构建：

```bash
go build ./cmd/zmf
```

开发调试可使用本地 Web 模式：

```bash
go run ./cmd/zmf web -port 3415 -no-open
```

随后在浏览器打开 `http://127.0.0.1:3415/`。ComfyUI 地址必须在配置中指向本机回环地址。

Windows 构建输出默认为 `zmf.exe`。应用数据默认位于 `zmf-client` 目录；便携运行或测试可通过 `ZMF_HOME` 覆盖，资源包可通过 `ZMF_PACK_DIR` 覆盖。个人库默认位于 `~/.zmf-style`，可通过 `ZMF_PROFILE_HOME` 覆盖。

## 上游署名

本项目 fork 自 [yang0/handraw-client](https://github.com/yang0/handraw-client)，保留 **MIT License (with Attribution Requirement)**、原版权声明、Handraw 名称与图标，以及原作者仓库链接。详见 [LICENSE](LICENSE)。

- 上游仓库：https://github.com/yang0/handraw-client
- 上游 Handraw Style：https://github.com/yang0/handraw-style
- 第三方与修改说明：[NOTICE.md](NOTICE.md)
