# Velora

Velora 原名 Veyra。升级前请从托盘退出旧版。新版沿用原有数据目录，节点、订阅和设置无需迁移。Windows 可直接打开 `velora.exe`。

在「系统设置 → 网络与代理」中可更改 TUN 网卡名称，默认值为 `velora-tun`。先停止内核并恢复路由，再修改和保存。名称须以英文字母开头，后续可使用英文字母、数字、下划线或短横线，最多 15 个字符。下次启用 TUN 时生效。macOS 由系统分配设备名称。

**TUN 域名解析**默认使用真实 IP。要切换模式，先关闭 TUN，在「系统设置 → 网络与代理」打开或关闭「启用 Fake-IP」，保存后重新开启 TUN。普通代理可以保持连接。此设置只影响内置 TUN 接管的 DNS 查询，独立内核沿用自己的配置。

开启 Fake-IP 后，普通域名的 A 和 AAAA 查询使用 `198.18.0.0/16` 和 `2001:2::/48` 中的虚拟地址。系统 hosts 记录优先，局域网短名称、常见内网后缀和系统 DNS 搜索后缀交给本地解析。Windows 还会读取计算机域和活动网卡的 DNS 后缀。切换办公网络或 VPN 后，重新开启 TUN 可刷新这些后缀。若公司域名无法自动识别，可在「补充内网域名」中每行填写一个域名，例如 `office.example.com`，同时匹配其子域名。排除列表只控制 DNS 解析，流量仍按分流规则处理。

**Velora** 是跨平台代理与网络管理桌面客户端。当前 develop 的 Windows 测试构建使用 React + shadcn/ui + Wails 桌面界面、Go 守护进程及官方 [sing-box](https://github.com/SagerNet/sing-box) 内嵌核心；独立内核按其能力分别管理。历史 Viva 原生界面仍在仓库中，不是本次 React 构建的入口。

### 可选的网络调优

在「系统设置 → 网络与代理」中，以下三项默认关闭。关闭 TUN 后可分别修改，保存并再次启用 TUN 生效。遇到兼容性问题可逐项关闭。

- **DNS 并发择优**对需要真实地址的 A 和 AAAA 查询同时使用同一组的两个加密 DNS，优先采用有效地址。这会增加请求数。由 Fake-IP 本地分配的地址无需并发查询。
- **国内 DNS 分流**只对直连规则覆盖的常用国内后缀启用阿里加密 DNS。可配合「绕过中国大陆」使用。全局代理保留原解析路径。hosts 和内网优先处理，显式代理或拦截的域名不分到国内。无法排除进程等特殊规则冲突时保留原路径。与 Fake-IP 同时开启时，符合国内分流条件的域名返回真实地址。
- **自动调整 MTU**在启动 TUN 时按出口网卡估算，范围为 1280 至 1440，无法判断时使用 1400。协议栈默认保留 mixed。实际值可在「连接监控 → 运行日志」查看。

重复选择同一内置节点时，若配置一致且连接检测通过，普通代理可以复用已有监听。切换到其他节点仍会检查连通性，系统代理接管前保留 HTTPS 验证。TUN 保留路由核验和失败恢复流程。

### 对比不同客户端

在各客户端选择相同节点和分流模式，关闭各自的 TUN，确保测速域名走代理。进入「连接监控 → 诊断工具 → 客户端性能对比」，填入 Throne 或 Clash Verge Rev 的本机 HTTP 或混合端口，可同时对比两者。各端口必须不同。

点击「开始对比」后，程序通过 Cloudflare 在测试前后核对出口和机房，轮流下载 5 轮，每个客户端约 5 MiB。测试不会修改系统代理、TUN 或其他客户端的配置。相同出口无法证明选择了同一节点。先看成功次数，再比较成功请求的首字节耗时中位数和 P95。

第一阶段连接管理重构见 [连接生命周期与验收](docs/connection-lifecycle.md)。

---

## 本地规则库

内嵌 sing-box 在「绕过中国大陆」模式下依次匹配广告域名过滤、代理组覆写、自定义路由规则和 13 个 [Loyalsoldier 规则集](https://github.com/Loyalsoldier/clash-rules)。全局代理和直连模式跳过这些规则集，独立内核继续使用各自的原生配置。

请将整包解压到可写目录。后台从可执行文件旁的 `rulesets/loyalsoldier/current.json` 读取当前版本，每个版本保存 YAML 源文件和编译后的 sing-box SRS 文件。缺少完整缓存时自动下载，准备好前不会用几条示例规则代替完整规则库。下载使用固定的 GitHub 源和 jsDelivr 备用源，完整校验后才切换版本。已有缓存时可以离线使用。

后台每 24 小时更新一次，失败后保留上一份完整缓存并在 30 分钟后重试。为保护现有连接，后台更新在下次连接或重载时生效。主动选择「更新并应用」会在版本变化时重载运行中的内嵌规则模式，已有会话可能中断。

## 核心特性

- **原生桌面窗口**
  - 首页仪表盘提供连接按钮、代理模式、系统代理、TUN 和 Windows 开机自启。节点卡片可搜索、收藏、测速和连接。批量操作与协议筛选位于「节点管理器」。
  - 新安装默认使用浅色极光玻璃和紫色强调色。升级保留现有外观设置。操作提示显示在窗口右下角，切换页面时保留现有内容直到新页就绪。
- **主要功能模块（测试版仍在验证中）**
  1. **节点列表**支持分组、协议筛选、延迟检测与排序、剪贴板导入和批量管理。单击选择节点，双击连接或切换。「定位当前」会显示正在使用的节点，必要时清除筛选条件。
  2. **订阅管理**：分组与远程订阅 CRUD、HTTPS 订阅拉取与 `subscription-userinfo` 流量配额解析、一键更新全部订阅。
  3. **路由规则**支持绕过中国大陆、全局代理和直连模式。进入「路由策略 → 路由规则」可查看本地规则集、逐条搜索、测试命中和编辑自定义规则。
  4. **连接监控**提供活跃会话列表，可按应用分组、搜索、暂停刷新、断开连接或添加快捷分流规则。
  5. **运行日志**：5,000 行环形缓冲区日志查看器，支持级别筛选（`全部 / INFO / WARN / ERROR`）、关键字检索、暂停滚动与清空。
  6. **实用工具**：并发 **Cloudflare WARP 端点优选**、真实 HTTPS **AI / 流媒体 / DNS 连通性检测**与一键综合体检。
  7. **系统设置**：6 款主题强调色（赛博青 / 翡翠绿 / 极光紫 / 琥珀橙 / 珊瑚红 / 深海蓝）+ 深色/浅色/跟随系统、本地混合端口、TUN、DNS 与严格路由相关配置入口（高级网络能力尚待完整实现和验证），及关闭最小化到托盘。
- **严格的 GUI / Core 进程隔离与 0% 闲置占用**
  - 单一多用途二进制（`velora` 桌面端 / `velora daemon` 守护进程 / `velora ctl` CLI 控制端）。
  - Windows 使用 Named Pipe（`\\.\pipe\veyra-daemon`），macOS / Linux 使用 Unix Domain Socket（`0600`），强制 256-bit Bearer Token 鉴权。
  - 最小化或隐藏至系统托盘后自动退订高频流量与日志流，保持后台接近 0% CPU 占用。
- **零 CGO 纯 Go 持久化**
  - 基于 `modernc.org/sqlite`（WAL 模式 + 外键约束），本地持久化所有分组、节点、路由规则与偏好设置。

---

## 目录结构

```text
veyra/
├── cmd/
│   └── veyra/                  # 单一多用途二进制入口 (GUI / daemon / ctl)
├── scripts/
│   ├── build-windows.ps1       # Windows PowerShell 一键打包 .exe 脚本
│   └── build-windows.sh        # Linux/macOS 交叉编译 Windows .exe 脚本
├── internal/
│   ├── api/                    # IPC 协议定义、Bearer 鉴权、Named Pipe / UDS 传输与客户端
│   ├── app/                    # Viva 无边框窗口生命周期、自定义窗口控件与中文系统托盘
│   ├── core/
│   │   ├── builder/            # 多协议 + 路由规则到 sing-box JSON 编译器与校验器
│   │   └── singbox/            # 内嵌 sing-box 引擎、活跃连接追踪与流量统计
│   ├── ctl/                    # CLI 控制子命令实现
│   ├── daemon/                 # 隔离 Core Daemon（HTTP-over-IPC + NDJSON 事件流）
│   ├── parser/                 # 8 种代理协议 URI 与 Base64 订阅批量解析器
│   ├── platform/
│   │   └── sysproxy/           # Windows / macOS / Linux 系统代理跨平台驱动
│   ├── storage/                # 纯 Go SQLite Schema、迁移、WAL 与 Repository CRUD
│   ├── store/                  # GUI 响应式状态容器与可见性感知事件订阅
│   └── ui/
│       ├── components/         # 复用 UI 组件（顶栏开关胶囊、徽章、卡片、导航项）
│       ├── layout/             # 自定义无边框标题栏、侧栏工作台与顶部代理模式操作区
│       ├── pages/              # 节点列表 / 订阅管理 / 路由规则 / 连接监控 / 运行日志 / 实用工具 / 系统设置
│       └── theme/              # 6 款主题强调色、深/浅色设计令牌与矢量图标
├── tests/
│   └── headless_ui/            # 基于 Viva app.NewDriver 的无头端到端 UI 测试
├── src/                        # 配套中文 Web 交互预览界面（Vite + React + Tailwind）
├── go.mod
└── README.md
```

---

## 快速开始与打包 `.exe`

### 环境要求

- **Go 1.26.12+**（Viva v0.7.1 要求 Go 1.26+）

### 运行全量测试（含竞态检测与无头 UI 测试）

```bash
go test -race -p 1 ./...
```

### 一键打包 Windows 桌面程序 (`dist/velora.exe`)

- **Windows PowerShell**：
  ```powershell
  .\scripts\build-windows.ps1
  # 或启用 QUIC / Hysteria2 / TUIC / WireGuard / gVisor 完整协议栈：
  .\scripts\build-windows.ps1 -FullTags
  ```
- **Linux / macOS 交叉编译**：
  ```bash
  bash scripts/build-windows.sh
  # 或完整协议栈：
  bash scripts/build-windows.sh --full
  ```
- 构建完成后直接双击 `dist/velora.exe` 即可运行（无命令行黑框，采用原生标题栏与系统托盘）。

### 构建 Linux / macOS 本地可执行文件

```bash
mkdir -p dist
go build -trimpath -ldflags "-s -w" -o dist/velora ./cmd/veyra
```

---

## 命令行用法

```bash
# 启动桌面端（自动拉起隔离的 Core Daemon）
./dist/velora

# 独立启动后台核心守护进程
./dist/velora daemon

# CLI 快捷控制
./dist/velora ctl status
./dist/velora ctl import "vless://uuid@example.com:443?security=tls#HK-01"
./dist/velora ctl list
./dist/velora ctl start 1
./dist/velora ctl proxy on
./dist/velora ctl stop
```

可通过环境变量 `VEYRA_DATA_DIR` 指定自定义数据目录（默认使用系统用户配置目录下的 `veyra/`）。

## 测试版本与开源许可

- [GitHub Releases](https://github.com/rwerplus/veyra/releases)：Windows、macOS、Linux 的 x64 / ARM64 原生测试包。
- [自动构建与测试](https://github.com/rwerplus/veyra/actions)：分支推送只构建，安全扫描、功能验证及对应版本的真机验收通过后，由维护者手动确认发布。见 [质量门槛](docs/qa-release.md) 和 [测试版说明](docs/desktop-test-release.md)。
- 代理组支持可视化增删改、JSON 导入预览及导出；连接页支持按应用查看并配置应用、域名和目标地址的分流目标。可编辑的组类型以当前内嵌 sing-box 支持的 selector / urltest 为准，不兼容的 Mihomo 字段只做可视化查看，不会静默转换。
- 内置 TUN 需要系统网络权限。当前测试版未提供 Kill Switch，具体网络环境中的路由、DNS 和恢复行为仍需在实体设备验证。

Velora 以 [GNU General Public License v3.0](LICENSE)（GPL-3.0-only）开源。第三方组件及其各自的许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

### 独立多内核开发候选

- 参见 [独立内核与能力边界](docs/multi-core.md)，包括独立 sing-box、Mihomo、Xray 官方版本管理、各自原生配置、实际进程启动和测试要求。当前尚未发布。
