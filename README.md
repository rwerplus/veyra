# Veyra

**Veyra** 是一款纯 Go、GPU 原生渲染、零 WebView/Electron 依赖的跨平台代理与网络管理工作台，基于 [Viva](https://github.com/vivaui/viva) 原生 GUI 框架与内嵌 [sing-box](https://github.com/SagerNet/sing-box) 核心构建。当前优先完整支持 **Windows**，同时在架构层统一兼容 **Windows / macOS / Linux** 三端。

---

## 核心特性

- **单一多用途二进制（Multi-Call Single Binary）**
  - `veyra`：启动 GPU 原生桌面端，自动拉起并连接隔离的 Core Daemon
  - `veyra daemon`：独立运行后台代理内核与持久化服务
  - `veyra ctl`：通过本地认证 IPC 控制节点启停、导入、状态查询与系统代理开关
- **严格的 GUI / Core 进程隔离**
  - UI 与内核零内存共享，通过本地安全通道通信：Windows 使用 **Named Pipe**（`\\.\pipe\veyra-daemon`），macOS / Linux 使用 **Unix Domain Socket**（`0600`），并强制 256-bit 随机 Bearer Token 鉴权。
- **零 CGO 纯 Go 持久化**
  - 采用 `modernc.org/sqlite`（WAL 模式 + 外键约束），完整管理节点分组、配置节点、路由预设与规则、IP 列表与全局设置。
- **全协议解析与编译**
  - 支持 `VLESS`、`VMess`、`Shadowsocks`（SIP002 / Legacy）、`Trojan`、`Hysteria2`、`TUIC`、`SOCKS5`、`HTTP` 分享链接及 Base64 批量订阅导入，并编译为经 `sing-box` 校验的标准 JSON 配置。
- **现代桌面工作台与 ~0% 空闲 CPU 占用**
  - 三栏可折叠布局（Dark / Light / System 主题、Simple / Advanced 工作模式、卡片/表格双视图、右侧滑出式节点检查与 `sing-box JSON` 预览抽屉、`Ctrl+K` / `Cmd+K` 全局命令面板、原生系统托盘）。
  - 最小化或隐藏至托盘时自动退订高频流量与日志流，保持后台空闲 CPU 接近 0%。
- **跨平台系统代理管理**
  - Windows：WinINET 注册表 + `InternetSetOptionW` 即时刷新，并支持退出时快照恢复原始系统代理；
  - macOS：`networksetup`；
  - Linux：`gsettings`（无桌面环境下优雅降级）。

---

## 目录结构

```text
veyra/
├── cmd/
│   └── veyra/                  # 单一多用途二进制入口 (GUI / daemon / ctl)
├── internal/
│   ├── api/                    # IPC 协议定义、Bearer 鉴权、Named Pipe / UDS 传输与客户端
│   ├── app/                    # Viva 桌面窗口生命周期、系统托盘与可见性钩子
│   ├── core/
│   │   ├── builder/            # 多协议 + 路由规则到 sing-box JSON 编译器与校验器
│   │   └── singbox/            # 内嵌 sing-box 引擎封装与无锁流量/连接统计
│   ├── ctl/                    # CLI 控制子命令实现
│   ├── daemon/                 # 隔离 Core Daemon（HTTP-over-IPC + NDJSON 事件流）
│   ├── parser/                 # 8 种代理协议 URI 与 Base64 订阅批量解析器
│   ├── platform/
│   │   └── sysproxy/           # Windows / macOS / Linux 系统代理跨平台驱动
│   ├── storage/                # 纯 Go SQLite Schema、迁移、WAL 与 Repository CRUD
│   ├── store/                  # GUI 响应式状态容器与可见性感知事件订阅
│   └── ui/
│       ├── components/         # 复用 UI 组件（卡片、状态胶囊、协议/延迟标签、导航项）
│       ├── layout/             # 三栏桌面工作台、状态栏与 Ctrl+K 命令面板
│       ├── pages/              # Dashboard / Profiles / Routing / Logs / Settings 页面
│       └── theme/              # Dark / Light / System 设计令牌与矢量图标
├── tests/
│   └── headless_ui/            # 基于 Viva app.NewDriver 的无头端到端 UI 测试
├── src/                        # 配套 Web 预览界面（Vite + React + Tailwind）
├── go.mod
└── README.md
```

---

## 快速开始

### 环境要求

- **Go 1.26.0+**（Viva v0.7.1 要求 Go 1.26+）

### 运行测试（含竞态检测）

```bash
go test -race -p 1 ./...
```

### 构建本地二进制

```bash
mkdir -p dist
go build -trimpath -ldflags "-s -w" -o dist/veyra ./cmd/veyra
```

### Windows 原生构建（推荐）

```bash
# 标准纯 Go 构建（无黑框 GUI 程序）
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
  -trimpath -ldflags "-s -w -H=windowsgui" \
  -o dist/veyra.exe ./cmd/veyra

# 如需在运行时启用 QUIC / Hysteria2 / TUIC / WireGuard / gVisor 协议栈：
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
  -tags "with_quic,with_utls,with_wireguard,with_gvisor" \
  -trimpath -ldflags "-s -w -H=windowsgui" \
  -o dist/veyra.exe ./cmd/veyra
```

---

## 使用方式

```bash
# 启动桌面 GUI（自动拉起隔离的 Core Daemon）
./dist/veyra

# 独立启动后台 Core Daemon
./dist/veyra daemon

# CLI 控制命令
./dist/veyra ctl status
./dist/veyra ctl import "vless://uuid@example.com:443?security=tls#MyNode"
./dist/veyra ctl list
./dist/veyra ctl start 1
./dist/veyra ctl proxy on
./dist/veyra ctl stop
```

可通过环境变量 `VEYRA_DATA_DIR` 指定自定义数据目录（默认使用系统用户配置目录下的 `veyra/`）。

---

## Roadmap（Milestone 2）

- 订阅链接自动拉取、定时更新与 `subscription-userinfo` 流量配额展示
- 并发节点延迟测试（URLTest）与吞吐测速
- 实时连接明细表与单连接关闭
- TUN 虚拟网卡模式与 Kill Switch
- 可视化路由规则 / IPList 编辑器
- macOS / Linux 原生系统代理实机适配与打包发布流程
