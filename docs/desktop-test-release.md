## Veyra 桌面客户端测试版

请在 GitHub Releases 中根据自己的系统和处理器下载相应文件。这是原生 Go/Viva 客户端，而非浏览器预览。

| 系统 | 架构 | 下载格式 |
|---|---|---|
| Windows 10/11 | x64 (amd64)、ARM64（Windows on ARM） | ZIP，解压运行 `veyra.exe` |
| macOS 13+ | Intel (amd64)、Apple Silicon (arm64) | DMG，拖入 Applications |
| Linux（X11/XWayland） | x64 (amd64)、ARM64 | tar.gz 便携包或 Debian/Ubuntu .deb |

Linux 需要 X11/XWayland、系统 XCB、Pango 与 Cairo；Vulkan 渲染需要系统 Vulkan Loader 与对应显卡驱动。Debian/Ubuntu 可使用 `sudo apt install ./Veyra-...deb` 安装依赖和桌面快捷方式；其他发行版请使用便携包并安装相应系统库。建议安装 Noto CJK 字体。

**注意：** 此版本用于功能测试，Windows 未经 Authenticode 签名，macOS 仅使用本地 ad-hoc 签名、未经过 Apple 公证。系统可能提示无法验证开发者，请先确认下载来自项目官方仓库。不要为安装或运行关闭系统安全保护。系统代理/TUN 功能仍须在目标操作系统中验证；测试时请先关闭可能冲突的其他代理客户端。

所有发布文件附有 `SHA256SUMS`（完整性校验，非发布者身份签名）。

### 构建及发布流程（维护者）

- 分支提交、Pull Request、手动触发：构建 6 个系统/架构组合，使用 `go.mod` 指定的 Go 版本、锁定依赖及完整协议编译标签，运行 Go 测试，然后上传 Actions 构建产物。
- 预发行标签（例如 `v0.1.0-beta.1`）推送：运行同一套全平台测试与打包；只有全部成功、完整的 8 个包及 SHA-256 校验文件准备齐全，才将草稿 Release 转为公开预发行版本。构建失败不会创建公开发行版。
- Windows/Linux 使用 `CGO_ENABLED=0`；macOS 使用 `CGO_ENABLED=1` 与 Xcode SDK。无需额外的发布访问令牌或签名证书，只有发布作业具有仓库内容写权限。
- 自动测试及打包成功不能代替实体设备上的 GUI、托盘、系统代理、网络权限及 TUN 兼容性测试。收到预发行版本后，请按实际系统逐项体验。
- 已公开的发行版不得在重跑时静默覆盖；需要修复时应创建新标签。

Actions runner 参考：[GitHub-hosted runners](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)；Viva 工具链参考：[Viva v0.7.1](https://github.com/vivaui/viva/tree/v0.7.1)。

### 开源与对应源代码

Veyra 采用 GPL-3.0-only 开源。每个 Release 附带该标签对应的 GitHub 源码归档（Source code ZIP / tar.gz）。完整构建及打包脚本、精确依赖版本和校验信息均在对应源码版本内；第三方源码定位及许可见 `THIRD_PARTY_NOTICES.md`，可使用 `go mod download` 从锁定的模块版本获取。二进制包附带项目及依赖的许可证与声明。
