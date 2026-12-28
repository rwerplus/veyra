# Velora

Velora 原名 Veyra。升级前请从托盘退出旧版。新版沿用原有数据目录，节点、订阅和设置无需迁移。Windows 可直接打开 `velora.exe`。

在「系统设置 → 网络与代理」中可更改 TUN 网卡名称，默认值为 `velora-tun`。先停止内核并恢复路由，再修改和保存。名称须以英文字母开头，后续可使用英文字母、数字、下划线或短横线，最多 15 个字符。下次启用 TUN 时生效。macOS 由系统分配设备名称。

**TUN 域名解析**默认使用真实 IP。要切换模式，先关闭 TUN，在「系统设置 → 网络与代理」打开或关闭「启用 Fake-IP」，保存后重新开启 TUN。普通代理可以保持连接。此设置只影响内置 TUN 接管的 DNS 查询，独立内核沿用自己的配置。

开启 Fake-IP 后，普通域名的 A 和 AAAA 查询使用 `198.18.0.0/16` 和 `2001:2::/48` 中的虚拟地址。系统 hosts 记录优先，局域网短名称、常见内网后缀和系统 DNS 搜索后缀交给本地解析。Windows 还会读取计算机域和活动网卡的 DNS 后缀。切换办公网络或 VPN 后，重新开启 TUN 可刷新这些后缀。若公司域名无法自动识别，可在「补充内网域名」中每行填写一个域名，例如 `office.example.com`，同时匹配其子域名。排除列表只控制 DNS 解析，流量仍按分流规则处理。

**Velora** 是跨平台代理与网络管理桌面客户端。当前 develop 的 Windows 测试构建使用 React + shadcn/ui + Wails 桌面界面、Go 守护进程及官方 [sing-box](https://github.com/SagerNet/sing-box) 内嵌核心；独立内核按其能力分别管理。历史 Viva 原生界面仍在仓库中，不是本次 React 构建的入口。

第一阶段连接管理重构见 [连接生命周期与验收](docs/connection-lifecycle.md)。

---

## 核心特性

- **原生桌面窗口**
  - 采用系统原生标题栏和系统窗口按钮；顶部只保留代理模式、连接和主题操作，设置页提供全局字号调节。
- **主要功能模块（测试版仍在验证中）**
  1. **节点列表**：顶部连接状态主卡 + 实时吞吐面积图、分组筛选、并发 TCP 握手测速、剪贴板/批量 URI 导入、表格/卡片视图切换、右侧滑出式节点编辑器与编译后 `sing-box JSON` 实时预览抽屉。
  2. **订阅管理**：分组与远程订阅 CRUD、HTTPS 订阅拉取与 `subscription-userinfo` 流量配额解析、一键更新全部订阅。
  3. **路由规则**：内置 `绕过中国大陆 / 全局代理 / 直连模式` 预设方案、有序分流规则增删改启停、**实时规则测试器**。
  4. **连接监控**：4 项实时 KPI 卡片、1 秒采样实时吞吐趋势图、直接读取 `sing-box ConnectionTracker` 的活跃连接表与单条强制断开、底部实时日志流预览。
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
