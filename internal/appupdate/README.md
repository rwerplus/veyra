# Velora 应用版本更新

该包只管理 **Velora 客户端本身** 的发行包，不管理代理核心，不运行外部程序、不启动安装器、不修改系统代理、不覆盖当前运行文件。

## 集成方式

由实际应用入口把构建时注入的版本（`veyra --version` 使用的同一值）传入；不要另外硬编码一个版本。建议使用应用私有数据目录下的 updates 子目录：

```go
updater := appupdate.New(filepath.Join(dataDir, "updates"), currentVersion)
channel := appupdate.SuggestedChannel(currentVersion)
status, err := updater.Check(ctx, channel)
// 按 UI 状态呈现 CurrentVersion、Latest、UpdateAvailable、Reason；
// 用户主动点击下载后，在独立可取消的操作中：
if err == nil && status.Latest != nil && status.UpdateAvailable {
    downloaded, err := updater.Download(ctx, channel, status.Latest.Tag, func(p appupdate.Progress) {
        // 通过应用 UI 线程安全机制更新 p.Phase、p.Downloaded、p.Total、p.Percent。
    })
    // 仅在 err == nil 且 phase == ready 时显示文件已下载且校验通过。
    // downloaded.Path 仅用于本机定位经验证的安装包；显示手工安装步骤。
    // 不调用 shell、不自动退出、不直接执行 downloaded.Path。
    _ = downloaded
    _ = err
}
```

- `stable` 仅接受符合规范的稳定发布；`test` 接受稳定与预发行，按 SemVer 取最新。当前 GitHub 仓库只有 beta.1 时，stable 通道应显示暂无公开版本。当前开发构建（例如 dev-<commit>）不可比较，不能显示“发现可升级版本”；用户仍可手工选择公开的精确发行版本下载。
- Windows 使用对应架构 ZIP，macOS 使用对应架构 DMG，Linux 默认便携 tar.gz。Linux DEB 安装方式可以明确使用 `NewForPackage(root, currentVersion, "deb")`。
- `Resolve(tag)` 会重新验证本地留存包，可用于恢复下载结果及定位先前版本，不会联网或执行安装。下载同一版本不覆盖已有留存包；若官方重新上传的资产摘要与旧记录不同，明确报错。下载中断时移除未完成 stage，不影响现用应用及旧包。
- 进度阶段：metadata → checksum → download → verify → ready。失败或取消不出现 ready；百分比 100 仅代表传输字节数，不能代替最终完整性校验。
- 底层只接受固定官方仓库 GitHub REST Release/asset 地址、严格 HTTPS、GitHub 官方签名下载 CDN 跳转，限制响应大小、归档字节数和请求超时。必须验证包及 SHA256SUMS 自身的 GitHub asset SHA256，确认两者对同一文件摘要一致，再校验实际包字节与格式。无摘要直接拒绝；不接受用户传入 URL，也不解包。

## 当前安全边界

GitHub 发行资产 SHA-256 与同一发行版 SHA256SUMS 是对官方仓库内容的传输/完整性保护，**不是独立发布者签名**。目前公开发行的 Windows ZIP 无 Authenticode 发行签名、macOS DMG 中应用仅 ad-hoc 签名且未公证；因此 `SignatureVerified=false`、`AutoInstallSupported=false` 恒为真实状态。不要在界面中声称“签名已验证”“自动应用升级完成”。

未来无人值守升级应另行完成：
1. 受控的签名发行清单（绑定版本、平台/架构、文件 SHA-256、不可回退版本策略），客户端验证预置可信公钥或等效的可验证发行身份；Windows/macOS 正式 OS 代码签名、公证及密钥管理。
2. 用户允许后，退出 GUI 并等待 daemon 真实退出、成功恢复原系统代理/TUN，禁止将网络恢复失败当成功。
3. 使用受验证的独立安装辅助进程处理 Windows 正在使用的文件锁，macOS 应用包权限和签名，Linux 包管理器或便携目录；不自动提升权限。
4. 保留旧程序及数据迁移备份，原子切换，验证新版启动及 IPC，再完成提交；失败恢复旧程序，不能因单纯下载完毕标记更新成功。
5. 对每端进行实际更新、重启、失败回滚、安全提示和用户文件保留验收。

## 验收

普通 unit tests 使用离线 HTTP transport fixture、模拟包/摘要、真实私有 staging 目录，覆盖排序、通道、路径/跳转、摘要、篡改、进度等。没有本地编译/测试要求。

远端 GitHub Actions 专项联网上游发布验证（明确授权时启用）：

```sh
VEYRA_TEST_APP_UPDATE_DOWNLOAD=1 go test -run '^TestOfficialReleaseDownloadIntegration$' -v ./internal/appupdate
```

同一六平台矩阵运行可核实各架构发行包名、下载重定向、双摘要、包格式、落盘/重验。测试使用一个低于实际公开版的虚拟当前版本，仅下载到隔离临时目录，不执行、不安装。其成功不能当作真正的自动升级或 Windows/macOS GUI/安装器测试通过。现有自动测试默认不会访问外网。
