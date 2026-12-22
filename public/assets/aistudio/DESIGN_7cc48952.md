# VThrone 系统架构与详细设计文档

> **项目定位**：基于 **Viva**（纯 Go、GPU 原生、无 WebView、事件驱动桌面 GUI 框架）重构并现代化升级 **Throne**（原 NekoRay / NekoBox 继任者）的全部功能。  
> **目标对标**：100% 覆盖 Throne v1.4.x 全量能力，提供原生极速、空闲 0% CPU、现代化 UI/UX 的跨平台代理与网络管理客户端。

---

## 目录

1. [项目愿景与设计目标](#1-项目愿景与设计目标)
2. [总体系统架构](#2-总体系统架构)
3. [全功能规格矩阵（100% 对标 Throne）](#3-全功能规格矩阵100-对标-throne)
4. [核心模块详细设计](#4-核心模块详细设计)
   - [4.1 数据模型与 SQLite Schema](#41-数据模型与-sqlite-schema)
   - [4.2 IPC 通信与 Throne API 契约](#42-ipc-通信与-throne-api-契约)
   - [4.3 多核引擎与 ConfigBuilder 架构](#43-多核引擎与-configbuilder-架构)
   - [4.4 跨平台系统适配层（Platform HAL）](#44-跨平台系统适配层platform-hal)
5. [现代化 UI / UX 设计规范（基于 Viva）](#5-现代化-ui--ux-设计规范基于-viva)
6. [工程目录结构](#6-工程目录结构)
7. [测试、安全与打包分发策略](#7-测试安全与打包分发策略)
8. [分阶段实施路线图](#8-分阶段实施路线图)

---

## 1. 项目愿景与设计目标

### 1.1 为什么选择 Go + Viva 重构 Throne
原版 Throne 采用 `C++/Qt 6 GUI + Go (ThroneCore)` 双语言架构，存在双构建链维护成本高、Qt 运行时分发体积大、跨语言 Protobuf 同步繁琐以及传统桌面控件视觉陈旧等问题。使用 **Go + Viva** 重构可获得以下结构性优势：
- **全栈单语言（Pure Go）**：GUI、状态管理、协议解析、订阅管理、核心引擎全部使用 Go，共享强类型领域模型，彻底消除 C++/Go 边界割裂。
- **GPU 原生与极低资源占用**：基于 Viva 的 Metal / Direct3D 11 / Vulkan 原生渲染与事件驱动保留场景（Retained Scene），彻底告别 Electron/WebView 的内存黑洞，后台托盘驻留时 GUI 进程实现 **~0% CPU 占用**。
- **现代化原生视觉**：充分利用 Viva 内置的 116+ 个 shadcn 风格源码级组件、Flexbox 排版、原生字体排印与 CJK IME 输入体验，打造媲美 Linear / Raycast 的现代桌面体验。

### 1.2 非功能性指标（NFR）
| 维度 | 目标指标 |
| :--- | :--- |
| **交付形态** | 单文件多角色二进制（GUI / Daemon / CLI 三合一），支持安装版与便携模式（Portable） |
| **渲染性能** | 千级节点列表虚拟滚动稳定 60/120fps；窗口隐藏/托盘驻留时 GUI CPU 占用 ≈ 0% |
| **安全隔离** | GUI 始终以普通用户权限运行；仅 Daemon 按需提权处理 TUN、DNS 与防火墙规则 |
| **生态兼容** | 暴露兼容 `thronectl` 的远程控制 API；支持 Headless/Docker 运行；兼容 Throne 备份格式 |
| **可维护性** | 核心交互路径由 `viva/headless` 提供无窗口自动化 UI 测试覆盖 |

---

## 2. 总体系统架构

### 2.1 单二进制、双进程权限隔离模型
尽管前端与核心同为 Go，但 **严禁将 GUI 与特权代理核心合并在同一个 `root`/Administrator 进程中**（避免 Linux Wayland/X11/输入法权限冲突、系统安全面扩大及内核异常拖垮界面）。

本方案采用 **Multi-Call Single Binary（单二进制多入口）**：
- `vthrone`（默认）：启动 **Viva 原生 GUI 进程**（普通用户权限）。
- `vthrone daemon`：启动 **Core Daemon 守护进程**（系统服务或按需提权，托管代理核心与特权网络栈）。
- `vthrone ctl <cmd>`：内置 CLI 控制客户端（兼容 `thronectl` 操作习惯）。

```text
+-------------------------------------------------------------------------+
|                    Viva 原生 GUI 进程 (普通用户权限)                       |
|  +--------------------+  +---------------------+  +------------------+  |
|  | 现代化 UI 页面层    |  | 响应式 Store / 状态 |  | 系统托盘/热键     |  |
|  | (flex / components)|<-| (可见性感知 + 节流)  |  | Keystore/自动更新 |  |
|  +--------------------+  +----------+----------+  +------------------+  |
+-------------------------------------|-----------------------------------+
                                      | Local IPC (Unix Socket / Named Pipe)
                                      | Token 鉴权 + 双向事件流 (Throne API)
+-------------------------------------v-----------------------------------+
|                 Core Daemon 守护进程 (系统服务 / 按需提权)                 |
|  +--------------------+  +---------------------+  +------------------+  |
|  | API Server         |  | ConfigBuilder       |  | TaskScheduler    |  |
|  | (IPC + 可选远程TLS) |  | (Model -> Core JSON)|  | (测速/扫描/订阅)  |  |
|  +---------+----------+  +----------+----------+  +--------+---------+  |
|            |                        |                      |            |
|  +---------v------------------------v----------------------v---------+  |
|  |                     多核执行引擎 (Core Manager)                     |  |
|  |   [ sing-box 内嵌 ]     [ Xray-core 内嵌 ]     [ Extra Core 托管 ]  |  |
|  +----------------------------------+--------------------------------+  |
|                                     |                                   |
|  +----------------------------------v--------------------------------+  |
|  |                  跨平台网络抽象层 (Platform HAL)                    |  |
|  |   System Proxy   |   Go TUN & DNS 接管   |   Kill Switch 防火墙    |  |
|  +-------------------------------------------------------------------+  |
+-------------------------------------------------------------------------+
                                      |
                        +-------------v--------------+
                        | SQLite (纯Go) + WebDAV 同步 |
                        +----------------------------+
```

---

## 3. 全功能规格矩阵（100% 对标 Throne）

### 3.1 多核与协议支持（25+ 协议）
| 分类 | 支持协议与特性 | 实现方式 |
| :--- | :--- | :--- |
| **主流代理协议** | SOCKS4/5、HTTP(S)、Shadowsocks、Trojan、VMess、VLESS、TUIC、Hysteria、Hysteria2、AnyTLS、ShadowTLS | `sing-box` 内嵌核心直出 |
| **Xray 专享能力** | VLESS（REALITY / Vision / XHTTP / XDRIVE）、Custom Xray Outbound、Full Custom Xray Config | `Xray-core` 内嵌核心，支持与 `sing-box` 路由/入站本地桥接 |
| **VPN 与现代隧道** | WireGuard、AmneziaWG（含自动 I-values 参数生成器）、MASQUE / MASQUE IP (RFC 9484)、SSH、Mieru、Snell、NaïveProxy、TrustTunnel、OpenVPN/OpenConnect、IKEv2、SSTP | 纯 Go 协议库直连 + 外部二进制通过 `Extra Core` 统一拉起与生命周期托管 |
| **DNS 隧道** | DNSTT / VayDNS、MasterDNS / StormDNS、XDNS | 集成 Go 实现或 Extra Core，支持绑定 IP Lists 解析器 |
| **Cloudflare WARP** | 零配置免费 WARP、WireGuard / AmneziaWG / MASQUE 三模式切换、WARP 作为额外链式出口、端点自动优选 | 内置账号注册、凭据安全存储与自动端点探测 |
| **高级编排与抗审查** | 代理链（Outbound Chaining）、TLS Fragment / Record Fragment、uTLS 指纹、Mux 多路复用、自定义 sing-box Outbound / Config | `ConfigBuilder` 动态编译，内置拓扑环路检测 |

### 3.2 节点、分组与订阅管理
- **多源导入**：分享链接（`vless://`, `vmess://`, `ss://`, `trojan://`, `hy2://`, `tuic://`, `wg://` 等）、`sing-box` JSON、v2rayN、Shadowsocks/Clash YAML；支持剪贴板自动识别、文件拖拽、Deep Link（`throne://`）、**屏幕选区截屏二维码识别**及本地图片二维码解码。
- **分组与订阅**：多分组管理、拖拽排序、批量去重/克隆/导出链接与二维码；支持定时自动更新订阅（可选走代理更新）、解析 `Subscription-Userinfo` 展示已用/总流量与到期日。
- **分组级路由**：每个分组可独立绑定默认路由方案，并支持导入订阅中附带的路由配置。

### 3.3 连接模式、网络共享与防泄漏
- **System Proxy**：Windows WinINET/注册表、macOS `networksetup`/SystemConfiguration、Linux GNOME/KDE/环境变量，支持自定义 Bypass 列表。
- **TUN 模式**：Go TUN 协议栈，支持 `Auto Route`、`Strict Route`、FakeIP、MTU、地址段排除、按进程绕过，以及针对 macOS 的独立 TUN DNS 接管与异常还原机制。
- **局域网共享**：开放本地 Mixed / SOCKS / HTTP 入站给局域网设备，并支持 **向局域网设备提供 DNS 解析服务（Serve DNS to LAN）**。
- **Kill Switch（断网锁）**：开启后系统级阻断一切未经代理的出站流量（仅放行代理进程自身、Loopback 及局域网/发现流量），防止代理闪断导致真实 IP 泄漏。

### 3.4 路由规则引擎、规则集、DNS 与 IP 列表
- **可视化规则模型**：
  - **严格语义**：单个条件框内为 `OR`，不同条件框之间为 `AND`；每条规则支持 `Invert`（反转匹配）与独立启用/禁用开关。
  - **条件维度**：Domain（精确/后缀/关键词/正则）、IP/CIDR、Rule-set（`ruleset:`）、目标端口、源 IP、源端口、进程名、进程路径（内置系统已安装应用选择器）、入站接口、Wi-Fi SSID。
  - **动作维度**：`Proxy`、`Direct`、`Block`、`Proxy without WARP`、指定节点出站，以及底部全局兜底 `Final Outbound`。
  - **实时联动**：规则编辑底部实时预览编译后的 `sing-box` 路由 JSON。
- **Rule-sets 与区域预设**：
  - 内置 2000+ `geosite-*` / `geoip-*` 索引支持模糊补全，支持自定义 `.srs` / `.json` 规则集与 **镜像源加速地址（Remote Rule-set Mirror）**。
  - 内置可下载与自动更新的预设路由方案（Bypass China、Proxy China Blocked、Iran、Russia Antizapret/Refilter 等）。
- **路由级 DNS 与 IP Lists**：
  - 每个路由方案可独立配置 Remote / Direct / Final DNS（DoH / DoT / DoQ / UDP）、FakeIP 策略与域名解析策略。
  - 内置 IP Lists 管理器（手动 / URL 定时更新），默认预置 Cloudflare WARP WG/MASQUE 端点列表及公共 DNS 解析器列表，供节点与隧道直接引用。

### 3.5 测速、自动优选与 IP 扫描器
- **三级串联测试**：支持 URL 延迟测试、服务可用性检测（流媒体/AI 解锁等）、真实下载/上传测速，支持链式执行（仅对上一级通过的节点进行下一级测试）。
- **多分组自动选择器（Auto Selector）**：跨分组自动选优与故障切换，支持国家/地区代码排除语法（如 `!CN`、`!RU`），禁止非法链式嵌套。
- **IP Scanner**：并发扫描 IP/CIDR 段，支持原生 TLS 握手测试或经由指定 Profile 执行 URL 探测，快速筛选优质 CDN / WARP 节点 IP。

### 3.6 监控、日志、无头控制与备份
- **连接与流量监控**：实时活跃连接表（目标地址、进程、命中规则、出站、实时速率、累计流量、时长），支持搜索过滤与单条/一键断开连接。
- **诊断日志**：分级过滤、关键词检索跳转、环形缓存防爆内存、导出诊断包与崩溃转储（Crash Dump）收集。
- **Headless 与远程控制**：支持无界面守护进程模式（Linux 服务器 / Docker / 软路由），暴露兼容 `thronectl` 的 HTTP/RPC API（支持 Key 鉴权与可选 Web UI）。
- **备份与恢复**：支持本地加密归档与 **WebDAV 自动/手动加密备份**，导入导出格式兼容 Throne 桌面端及 Android 端。

---

## 4. 核心模块详细设计

### 4.1 数据模型与 SQLite Schema
使用纯 Go SQLite 驱动（`modernc.org/sqlite`，零 CGO 交叉编译友好），开启 `WAL` 模式与外键约束。敏感凭据（如 WebDAV 密码、API Key、WARP Private Key）优先通过 Viva `app` 模块写入操作系统原生密钥库（macOS Keychain / Windows Credential Manager / Linux Secret Service），在便携模式下使用主密钥加密落盘。

```sql
-- 1. 节点分组表
CREATE TABLE groups (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    type                TEXT NOT NULL DEFAULT 'normal', -- 'normal' | 'subscription'
    sort_order          INTEGER NOT NULL DEFAULT 0,
    sub_url             TEXT DEFAULT '',
    sub_auto_update_min INTEGER DEFAULT 0,
    sub_use_proxy       INTEGER DEFAULT 0,
    sub_userinfo_raw    TEXT DEFAULT '',                -- upload/download/total/expire
    sub_last_updated_at INTEGER DEFAULT 0,
    routing_profile_id  INTEGER DEFAULT NULL,           -- 分组级独立路由方案
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);

-- 2. 节点配置表
CREATE TABLE profiles (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id            INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    name                TEXT NOT NULL,
    protocol            TEXT NOT NULL,                  -- 'vless'|'vmess'|'hy2'|'wg'|'awg'|'warp'|'chain'|'auto'|'custom'...
    core_type           TEXT NOT NULL DEFAULT 'singbox',-- 'singbox' | 'xray' | 'extra'
    address             TEXT DEFAULT '',
    port                INTEGER DEFAULT 0,
    config_json         TEXT NOT NULL,                  -- 协议完整结构化参数 JSON
    latency_ms          INTEGER DEFAULT -1,             -- -1 未测, 0 超时, >0 延迟
    speed_dl_bps        INTEGER DEFAULT 0,
    speed_ul_bps        INTEGER DEFAULT 0,
    country_code        TEXT DEFAULT '',
    sort_order          INTEGER NOT NULL DEFAULT 0,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);
CREATE INDEX idx_profiles_group_sort ON profiles(group_id, sort_order);

-- 3. 路由方案表（含路由级 DNS 配置）
CREATE TABLE routing_profiles (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    is_preset           INTEGER NOT NULL DEFAULT 0,
    preset_source_url   TEXT DEFAULT '',
    final_outbound      TEXT NOT NULL DEFAULT 'proxy',  -- 'proxy'|'direct'|'block'|'profile:<id>'
    dns_config_json     TEXT NOT NULL DEFAULT '{}',     -- Remote/Direct/Final DNS, FakeIP, Strategy
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);

-- 4. 路由规则表
CREATE TABLE routing_rules (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    routing_profile_id  INTEGER NOT NULL REFERENCES routing_profiles(id) ON DELETE CASCADE,
    name                TEXT DEFAULT '',
    enabled             INTEGER NOT NULL DEFAULT 1,
    invert              INTEGER NOT NULL DEFAULT 0,
    sort_order          INTEGER NOT NULL DEFAULT 0,
    conditions_json     TEXT NOT NULL,                  -- {domains, ips, rulesets, ports, processes, ssids...}
    action              TEXT NOT NULL                   -- 'proxy'|'direct'|'block'|'proxy_no_warp'|'profile:<id>'
);
CREATE INDEX idx_rules_profile_sort ON routing_rules(routing_profile_id, sort_order);

-- 5. IP 列表管理表
CREATE TABLE ip_lists (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL UNIQUE,
    source_type         TEXT NOT NULL DEFAULT 'manual', -- 'manual' | 'url'
    source_url          TEXT DEFAULT '',
    auto_update_hours   INTEGER DEFAULT 24,
    entries_text        TEXT NOT NULL DEFAULT '',       -- 每行一条 IP/CIDR/Endpoint
    last_updated_at     INTEGER DEFAULT 0
);

-- 6. 全局设置键值表
CREATE TABLE settings (
    key                 TEXT PRIMARY KEY,
    value_json          TEXT NOT NULL,
    updated_at          INTEGER NOT NULL
);
```

### 4.2 IPC 通信与 Throne API 契约
GUI 与 Daemon 之间采用统一 API 层，本地默认监听 **Unix Domain Socket**（macOS/Linux）或 **Named Pipe**（Windows），按需开启远程 **HTTPS / gRPC + Bearer Key** 服务以兼容 `thronectl` 和 Web UI。

```go
// internal/api/service.go (核心契约抽象)
type DaemonService interface {
    // 生命周期与连接控制
    StartProfile(ctx context.Context, req StartProfileReq) (*RuntimeStatus, error)
    StopCore(ctx context.Context) error
    GetStatus(ctx context.Context) (*RuntimeStatus, error)
    SetProxyMode(ctx context.Context, req ProxyModeReq) error // SystemProxy / TUN / KillSwitch / LAN

    // 节点、分组、路由与 IP 列表 CRUD
    ListProfiles(ctx context.Context, groupID int64) ([]ProfileSummary, error)
    ImportContent(ctx context.Context, req ImportReq) (*ImportResult, error)
    UpdateSubscription(ctx context.Context, groupID int64) (*SubUpdateResult, error)
    PreviewRoutingJSON(ctx context.Context, routingProfileID int64) (string, error)

    // 测试与扫描任务（异步 TaskID + 流式进度）
    StartBatchTest(ctx context.Context, req BatchTestReq) (taskID string, err error)
    StartIPScan(ctx context.Context, req IPScanReq) (taskID string, err error)
    CancelTask(ctx context.Context, taskID string) error

    // 连接管理
    CloseConnection(ctx context.Context, connID string) error
    CloseAllConnections(ctx context.Context) error

    // 可见性感知的实时事件流（GUI 按需开启/关闭高频通道）
    SubscribeEvents(ctx context.Context, req EventSubReq) (<-chan DaemonEvent, error)
}

type EventSubReq struct {
    IncludeTrafficStats bool // 窗口隐藏到托盘时置为 false，保障 GUI 0% CPU
    IncludeConnections  bool // 仅在用户打开「连接监控」页时置为 true
    IncludeLogs         bool // 仅在用户打开「日志」页时置为 true
    StatsIntervalMs     int  // 服务端聚合周期，默认 1000ms
}
```

### 4.3 多核引擎与 ConfigBuilder 架构
`ConfigBuilder` 负责将领域模型安全、确定性地编译为底层内核配置：

```text
[Profile + Group + RoutingProfile + GlobalSettings + IPLists]
                             |
                             v
                   +-------------------+
                   |   DAG 拓扑校验器   |  <-- 检测代理链循环引用、非法嵌套 AutoSelector
                   +---------+---------+
                             |
             +---------------+---------------+
             |                               |
             v                               v
  [ sing-box ConfigCompiler ]     [ Xray / ExtraCore Bridge ]
  - 生成 Inbounds (Mixed/TUN/DNS) - 当节点需 Xray (XHTTP/XDRIVE) 或
  - 编排 Outbounds & Detour 链      ExtraCore 时，分配本地回环端口并
  - 编译 Rules & Rule-set 镜像源    自动在 sing-box 中注入桥接 Outbound
  - 生成 FakeIP 与路由级 DNS 规则
             |                               |
             +---------------+---------------+
                             v
                   +-------------------+
                   |   Core Manager    |  <-- 原子热切换、健康检查、内存 Watchdog
                   +-------------------+
```

**关键工程保障**：
1. **双核无缝协同**：`sing-box` 始终作为主路由与入站中枢（负责 TUN、DNS、分流规则、连接统计）；当某出站为 Xray 专属协议或 Extra Core 协议时，`CoreManager` 先在随机可用本地回环端口拉起对应子核心，再将其作为 `socks` 出站无缝接入 `sing-box` 的规则或代理链中。
2. **内存 Watchdog**：Daemon 内置轻量监控器（读取 `runtime.MemStats`），若超过用户设定的阈值上限，自动记录堆摘要日志并执行平滑重启，同时确保 Kill Switch 与系统代理状态不丢失。

### 4.4 跨平台系统适配层（Platform HAL）
通过 Go Build Tags（`*_windows.go`、`*_darwin.go`、`*_linux.go`）严格隔离平台差异：

| 能力 | Windows | macOS | Linux |
| :--- | :--- | :--- | :--- |
| **提权 / 后台服务** | 安装版注册 Windows Service；便携版按需 UAC 提权运行 Daemon | 优先使用 `SMAppService` / `LaunchDaemon` 后台特权助手；便携模式回退授权提权 | `systemd` 服务 + `polkit`；优先通过 `cap_net_admin,cap_net_bind_service` 跑 TUN |
| **System Proxy** | WinINET Registry + `InternetSetOption` 广播刷新 | `networksetup` / SystemConfiguration 监听网络接口变化 | GNOME (`gsettings`) / KDE (`kwriteconfig`) / 环境变量 |
| **TUN & DNS** | Wintun + Go TUN 栈 | `utun` + 独立 TUN DNS 接管器（进程退出时强制恢复原始 DNS） | `tun` + `systemd-resolved` / `resolv.conf` 安全托管 |
| **Kill Switch** | Windows Filtering Platform (WFP) 动态会话（进程异常退出由内核自动卸载过滤器） | `pf` 独立 Anchor 规则 + 守护看门狗 + GUI 应急解锁命令 | `nftables` 独立 Table（低版本回退 `iptables`） |
| **进程/应用选择器** | 枚举已安装软件与运行进程，提取 EXE 图标 | 扫描 `/Applications` `.app` Bundle 信息 | 解析 `.desktop` 文件与 `/proc` 进程路径 |
| **截屏二维码识别** | 原生屏幕选区叠加层捕获 + 纯 Go QR 解码 | CoreGraphics 截屏 + 权限引导 + QR 解码 | X11/Wayland Portal 截屏 + QR 解码 |

> **Kill Switch 防锁死安全铁律**：所有平台的 Kill Switch 规则均使用独立命名空间（WFP Dynamic Session / `pf` Anchor / `nft` Table），并绑定生命周期看门狗；Daemon 正常退出、崩溃或用户点击「紧急恢复网络」时，保证毫秒级清空规则并恢复宿主机联网能力。

---

## 5. 现代化 UI / UX 设计规范（基于 Viva）

### 5.1 设计原则与双模式切换
1. **极简模式（Simple Mode，默认）**：面向日常用户，隐藏底层传输参数、规则集镜像、Custom JSON 等复杂选项，主界面突出「一键连接、当前状态、路由预设切换、流量波形与免费 WARP」，底层所有高级字段保持默认值不破坏。
2. **专家模式（Advanced Mode）**：左下角一键切换，立即解锁完整 25+ 协议表单、代理链编排、可视化路由与 DNS 编辑器、IP Scanner、连接诊断与自定义内核配置。
3. **Design Tokens 主题体系**：
   - 支持 `Light` / `Dark` / `Follow System` 与自定义强调色（Accent）。
   - 语义色彩统一规范：连接成功/低延迟（`<100ms`）翠绿、中延迟（`100~300ms`）琥珀、高延迟/断连/阻断珊瑚红、TUN 激活靛蓝、Kill Switch 警报橙。

### 5.2 主窗口空间布局
采用 **三段式现代工作台 + 右侧滑出抽屉**（最大程度消除繁琐的嵌套模态弹窗）：

```text
+-----------------------------------------------------------------------------+
| [V] ◉ 已连接 · HK IEPL-01 (38ms)    [系统代理][TUN][KillSwitch]   [ ⌘K 搜索 ] | <- 顶栏 (48px)
+--------------+--------------------------------------------+-----------------+
| ◉ 概览仪表盘  |                                            |                 |
| ▤ 节点与分组  |             主内容工作区 (Flex)             |   右侧滑出抽屉   |
| ↻ 订阅管理    |                                            |  (节点编辑器 /   |
| ⇄ 路由与DNS   |  · 仪表盘：大状态卡 + 速率曲线 + 快速切换   |   规则编辑器 /   |
| ⛓ 连接监控    |  · 节点页：分组Tabs + 卡片/表格虚拟滚动     |   实时JSON预览)  |
| ⌖ IP 扫描器   |  · 路由页：拖拽规则流 + 条件胶囊芯片        |                 |
| ☰ 日志诊断    |  · 连接页：实时检索表 + 一键断开            |  [可拖拽改宽]    |
| ------------ |                                            |                 |
| ✦ 专家模式    |                                            |                 |
| ⚙ 系统设置    |                                            |                 |
+--------------+--------------------------------------------+-----------------+
| ↑ 1.4 MB/s  ↓ 22.8 MB/s | 活跃连接: 41 | 路由: Bypass China | Core: sing-box | <- 微状态栏 (28px)
+-----------------------------------------------------------------------------+
```

### 5.3 核心页面与 Viva 组件映射
| 页面 / 浮层 | 核心交互与现代化细节 | 依托 Viva 能力 |
| :--- | :--- | :--- |
| **概览仪表盘** | 中心连接状态卡片（含出口国家/延迟/IP）、实时上/下行平滑折线图、今日/本月流量统计、预设路由快捷胶囊、WARP 一键开关 | `flex` 网格布局、`components` Card / Switch / Chart |
| **节点与分组** | 顶部 Pill Tabs 分组栏（显示订阅剩余流量细进度条）；支持**卡片网格 / 高密度表格**切换；右键上下文菜单；拖拽排序与跨组移动；批量选中测速/删除 | 虚拟列表/表格、拖拽交互、Popover/Menu、语义 Badge |
| **节点编辑器（抽屉）** | 顶部协议与核心选择器；按基础/传输层/TLS/抗审查分区折叠；顶部支持切换「表单模式 / 实时 JSON 视图」并做实时字段校验 | Tabs、Accordion、强类型表单组件、等宽代码视图 |
| **路由编排器** | 每条规则为横向卡片：拖拽把手 + 条件胶囊（如 `[RuleSet: geosite-cn] AND [Port: 443]`）+ 动作徽章 + 启用开关；抽屉内内置 2000+ `geosite`/`geoip` 模糊补全与「选择本机应用」弹窗 | Drag-and-drop 列表、Combobox 自动补全、Chip/Tag |
| **全局命令面板 (`Ctrl+K`/`Cmd+K`)** | 居中浮层，支持中英文模糊匹配：秒切节点、切路由方案、切系统代理/TUN/Kill Switch、触发全组测速、跳转任意设置项 | Command Palette 组件、全局快捷键注册 |
| **系统托盘** | 动态图标直观区分 5 种状态（空闲 / 系统代理 / TUN / Kill Switch 激活 / 异常）；原生右键菜单支持快速切节点、切模式、复制代理环境变量 | Viva `app` 原生托盘与菜单服务 |

### 5.4 守住 Viva 性能红线（0% 空闲 CPU）
1. **窗口可见性感知**：窗口隐藏或最小化至托盘时，自动向 Daemon 发送 `EventSubReq{IncludeTrafficStats: false, IncludeConnections: false, IncludeLogs: false}`，彻底停止高频 UI 刷新；仅保留连接状态变更、异常告警等低频事件。
2. **页面级按需订阅**：`Connections` 和 `Logs` 流仅在用户切入对应页面时订阅，离开页面立即退订。
3. **局部脏节点更新**：Store 接收 1s 聚合快照后，按领域分片（TrafficSlice / ProfileSlice / RouteSlice）通知订阅组件，利用 Viva 保留场景的增量 Diff 避免整树重建。
4. **有界内存数据结构**：日志视图与图表历史点均采用固定容量 Ring Buffer（如日志 5,000 行、速率曲线 120 个采样点）。

---

## 6. 工程目录结构

```text
vthrone/
├── go.mod
├── cmd/
│   └── vthrone/
│       └── main.go                 # 单二进制入口：分发 gui / daemon / ctl 子命令
├── internal/
│   ├── app/                        # Viva 应用生命周期、单实例锁、原生托盘、全局热键、自动更新
│   ├── ui/
│   │   ├── theme/                  # Design Tokens、明暗主题、强调色与语义调色板
│   │   ├── components/             # 业务复合组件（延迟胶囊、规则芯片、速率曲线、JSON预览框）
│   │   ├── layout/                 # 主框架、顶栏状态胶囊、侧边栏、右侧滑出抽屉、Cmd+K 面板
│   │   └── pages/
│   │       ├── dashboard/          # 概览仪表盘（含极简模式主视图）
│   │       ├── profiles/           # 节点列表（卡片/表格）、分组管理、协议表单抽屉
│   │       ├── subscriptions/      # 订阅管理、流量与到期展示
│   │       ├── routing/            # 规则编排器、Rule-sets 镜像、预设路由、DNS 与 IP Lists
│   │       ├── connections/        # 活跃连接监控表
│   │       ├── scanner/            # IP Scanner 交互界面
│   │       ├── logs/               # 增强型分级日志检索视图
│   │       └── settings/           # 常规、入站、TUN、Kill Switch、WebDAV 备份、权限与关于
│   ├── store/                      # 前端状态树、节流合并、Simple/Advanced 视图策略
│   ├── api/                        # IPC/RPC 契约、鉴权中间件、兼容 thronectl 的协议适配
│   ├── ctl/                        # `vthrone ctl` CLI 实现（与 thronectl 语义对齐）
│   ├── daemon/                     # 守护进程管理器、IPC Server、Memory Watchdog、定时任务
│   ├── core/
│   │   ├── manager.go              # 多核统一编排与原子重载
│   │   ├── builder/                # ConfigBuilder（DAG 校验 + sing-box/Xray 编译）
│   │   ├── singbox/                # sing-box 内嵌封装与运行时统计 Hook
│   │   ├── xray/                   # Xray-core 内嵌封装与本地桥接
│   │   ├── extracore/              # 外部协议核心进程托管
│   │   └── warp/                   # Cloudflare WARP 注册、模式切换与端点优选
│   ├── parser/                     # 分享链接、Clash/v2rayN/sing-box 订阅与二维码解析器
│   ├── routing/                    # 2000+ Rule-set 索引管理、预设下载与 IP Lists 同步
│   ├── tester/                     # URL/Service/Speed 三级串联测速、AutoSelector、IP Scanner
│   ├── platform/                   # OS 适配层（_windows.go / _darwin.go / _linux.go）
│   │   ├── elevation/              # Service / SMAppService / Polkit 提权安装
│   │   ├── sysproxy/               # 系统代理控制
│   │   ├── tun/                    # TUN 路由与 macOS DNS 接管
│   │   ├── killswitch/             # WFP / pf / nftables 防泄漏与看门狗恢复
│   │   ├── appfinder/              # 本机应用/进程枚举
│   │   └── screenqr/               # 屏幕选区截图与二维码识别
│   └── storage/                    # 纯 Go SQLite 仓库、迁移器、WebDAV 加密备份与 Throne 互导
├── assets/                         # 应用图标、动态托盘图标、内置规则预设索引、多语言 i18n JSON
├── tests/
│   ├── integration/                # Core 编译、代理链、路由匹配、IPC 集成测试
│   └── headless_ui/                # 基于 viva/headless 的无窗口端到端 GUI 测试
└── packaging/                      # viva package 打包配置、systemd/LaunchDaemon 模板、Dockerfile
```

---

## 7. 测试、安全与打包分发策略

### 7.1 自动化测试体系
- **核心与协议单测**：覆盖 25+ 协议解析器（正向解析与畸形链接容错）、`ConfigBuilder` 生成 JSON 的 Schema 合法性检验、代理链循环检测、AND/OR/Invert 路由编译准确性。
- **无头 UI 自动化测试（`viva/headless`）**：无需显示服务器，在 CI 中直接执行 `go test ./tests/headless_ui/...`，验证完整用户旅程：
  - 首次启动处于 Simple Mode -> 导入节点 -> 点击连接 -> 状态更新；
  - 切换 Advanced Mode -> 编辑路由规则并断言实时 JSON 预览；
  - 触发 `Ctrl+K` 面板模糊搜索并切换节点；
  - 验证窗口隐藏后取消高频流量订阅。
- **并发与泄漏压测**：开启 `-race` 测试千级节点并发测速及中途 `CancelTask`，验证零 Goroutine 泄漏与零数据竞争。

### 7.2 安全设计
- **本地 IPC 鉴权**：Daemon 启动时生成随机高熵 Token（写入仅当前用户可读的权限文件），拒绝本机其他非授权进程调用 API。
- **密钥与备份加密**：WebDAV 备份在客户端采用 `Argon2id + AES-256-GCM` 端到端加密后再上传；本地敏感密钥托管至 Viva `app` 原生系统密钥库。
- **可信自动更新**：集成 Viva `update` 模块，发布包经 Ed25519 私钥签名，客户端下载前校验版本清单与二进制签名。

### 7.3 开发与打包发布
- **开发期**：使用 `viva dev` 启用保留状态的热重载，大幅提升 25+ 协议编辑器与路由页面开发效率。
- **跨平台分发**：通过 `viva package` + GitHub Actions CI 自动构建并签名：
  - **Windows**：NSIS/MSI 安装包（含服务注册）+ 单文件 Portable ZIP（x64 / arm64）。
  - **macOS**：Universal `.dmg` + Homebrew Cask（含签名与公证）。
  - **Linux**：`.deb` / `.rpm` / AppImage / AUR（附带 `systemd` 与 `polkit` 配置）。
  - **Headless / Server**：极简 Scratch/Alpine Docker 镜像（仅运行 `vthrone daemon`）。

---

## 8. 分阶段实施路线图

### Milestone 1：架构底座与主通路（MVP）
- [ ] 完成单二进制 `gui / daemon / ctl` 启动分发与本地 IPC（UDS / Named Pipe + Token）通信。
- [ ] 完成 SQLite Schema 初始化、纯 Go 仓库层与全局配置管理。
- [ ] 内嵌 `sing-box`，实现基础协议（VLESS / VMess / SS / Trojan / HY2 / TUIC / SOCKS / HTTP）的 `ConfigBuilder` 与系统代理。
- [ ] 搭建 Viva 现代主工作台（侧边栏、顶栏状态胶囊、仪表盘、节点列表、明暗主题与动态系统托盘）。
- **验收标准**：导入分享链接可稳定代理上网；最小化到托盘后 GUI CPU 占用 ≈ 0%。

### Milestone 2：全协议、双核与高阶网络控制
- [ ] 内嵌 `Xray-core`（完整支持 VLESS XHTTP / XDRIVE / REALITY / Vision）及 `Extra Core` 进程托管。
- [ ] 补齐 WireGuard、AmneziaWG（自动 I-values）、MASQUE/IP、DNS 隧道、代理链与免费 Cloudflare WARP 集成。
- [ ] 实现跨平台 Go TUN、提权安装助手（Windows Service / macOS SMAppService / Linux Polkit）、局域网共享与 Serve DNS。
- [ ] 实现三平台 Kill Switch 及崩溃/退出自动恢复看门狗。
- **验收标准**：协议完整度对标 Throne v1.4；开启 Kill Switch 后强杀 Core 可阻断泄漏且可通过 UI 一键安全解锁网络。

### Milestone 3：可视化路由、三级测速与 IP Scanner
- [ ] 实现卡片化路由编排器（AND/OR/Invert、本机应用选择器、2000+ `geosite`/`geoip` 自动补全、实时 JSON 预览）。
- [ ] 实现 Rule-set 镜像源加速、区域预设自动更新、路由级 DNS 与 IP Lists 管理器。
- [ ] 实现 URL / Service / Speed 三级串联测速、多分组 Auto Selector（支持 `!XX` 排除）与并发 IP Scanner。
- **验收标准**：规则编排准确生成合法 `sing-box` 路由 JSON；千级节点测速不卡顿且支持随时取消。

### Milestone 4：现代体验打磨与可观测性
- [ ] 完整落地 Simple Mode / Advanced Mode 双界面模式无缝切换。
- [ ] 实现全局 `Ctrl+K` / `Cmd+K` 命令面板、虚拟滚动大列表、屏幕选区二维码扫描与文件拖拽导入。
- [ ] 完善实时活跃连接表（检索与断连）、速率折线图表与环形缓存分级日志诊断。
- [ ] 补全 `viva/headless` 端到端 UI 测试与多语言（i18n）支持。
- **验收标准**：核心页面在 120Hz 屏幕流畅无掉帧；无头 UI 自动化测试在 CI 全绿通过。

### Milestone 5：生态兼容、云同步与正式发布
- [ ] 实现兼容 `thronectl` 的远程 API 与 CLI，支持 Headless Docker 运行及可选 Web UI。
- [ ] 实现本地加密备份、WebDAV 自动加密同步以及 Throne 桌面/Android 备份互导。
- [ ] 接入 Viva Ed25519 自动更新与全平台 `viva package` CI/CD 发布流水线。
- **验收标准**：产出 Windows / macOS / Linux 签名安装包、便携版及 Docker 镜像，具备正式版发布质量。