# 发布 ZMF 客户端

推送 `v*` 标签后，`.github/workflows/release.yml` 会构建 Windows（amd64、arm64）和 macOS（arm64、amd64）客户端，生成 `SHA256SUMS` 和 ed25519 签名 `SHA256SUMS.sig`，发布到 GitHub Releases。

发布产物统一使用 ZMF 名称：

- `zmf-windows-amd64.exe`
- `zmf-windows-arm64.exe`
- `zmf-windows-amd64-bundle.zip`
- `zmf-windows-arm64-bundle.zip`
- `zmf-darwin-arm64.zip`
- `zmf-darwin-amd64.zip`
- `SHA256SUMS`
- `SHA256SUMS.sig`

Windows 独立 `.exe` 供在线更新直接下载；对应 `-bundle.zip` 同时包含 `.exe`、`LICENSE` 与 `NOTICE.md`。macOS 压缩包内为 `ZMF 创作中心.app`，可执行文件为 `Contents/MacOS/zmf`，`Contents/Resources` 中包含 `LICENSE` 与 `NOTICE.md`。

## 准备签名密钥

```sh
go run -tags nogui ./tools/signsums keygen
```

- 公钥保存为仓库 Variable：`ZMF_RELEASE_PUBKEY`。
- 私钥种子保存为仓库 Secret：`ZMF_RELEASE_SIGNING_KEY`，并离线备份。

两项缺任何一项，流水线会在构建前停止，不会发布未签名版本。签名内容为 `zmf release <版本号>` 加 `SHA256SUMS`，一个签名只对一个版本有效。

## 创建版本

```sh
git tag -a v1.0.0 -m "ZMF v1.0.0：更新说明"
git push origin v1.0.0
```

发布前应确认目标仓库已经配置上述 Variable 和 Secret。工作流不会自动发布到上游 Handraw 仓库。

## 只先发 Windows

设置仓库 Variable：

```sh
gh variable set ZMF_RELEASE_PLATFORMS --body windows
```

推送标签后删除该 Variable，恢复默认平台策略。也可以在 Actions 页面手动运行 Release，将 `platforms` 选为 `windows`。

macOS 验证完成后，手动运行 Release，`tag` 填同一版本、`platforms` 选 `all`，即可补齐 macOS 产物并重新生成签名后的校验文件。

## Gitee 镜像

ZMF 不预设 Gitee 仓库，也不会向 Handraw 上游仓库推送。需要镜像时显式配置：

- Variable：`GITEE_OWNER`
- Variable：`GITEE_REPO`
- Secret：`GITEE_RSA_PRIVATE_KEY` 或 `GITEE_TOKEN`

未同时配置 owner 和 repo 时，镜像步骤跳过。Release 资产直传还需设置 Variable `GITEE_UPLOAD_FROM_ACTIONS=true` 并提供 `GITEE_TOKEN`。

## 本地 Windows 资源

`cmd/zmf` 中的 `.syso` 文件由 `packaging/windows/winres.json` 生成。修改 `winres.json` 或 `zmf.ico` 后，必须重新生成 amd64 与 arm64 资源，再执行：

```sh
go build -ldflags "-s -w -H windowsgui" -o dist/zmf.exe ./cmd/zmf
```

## 已知限制

- macOS 包没有 Apple 开发者签名和公证，首次打开可能需要在「系统设置 → 隐私与安全性」中允许。
- Windows 包没有代码签名证书，SmartScreen 可能提示“未知发布者”。
- 当前 v1 候选仅在 ZMF GitHub Releases 提供签名更新；未配置有效签名公钥或平台产物时不会提供更新。
