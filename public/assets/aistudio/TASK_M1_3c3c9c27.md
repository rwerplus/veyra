# 开发任务单：VThrone — Milestone 1（MVP 架构底座与主通路）

## 任务目标
严格参照同目录下的 `DESIGN.md`，使用 Go 和 Viva GUI 框架（`https://atomgit.com/t8y2/viva`）从零初始化并构建 **VThrone** 的 Milestone 1 可运行版本，最终产出可编译、通过单元测试与无头 UI 测试的单二进制程序 `vthrone`。

---

## 执行前必做（防止 API 幻觉）
1. **先探测 Viva 真实源码与示例**：在编写任何 UI 代码前，先获取或克隆 `https://atomgit.com/t8y2/viva`，检查其 `go.mod` 模块路径、公开包结构（`app` / `ui` / `flex` / `components` / `headless`）以及 `examples/` 目录中的真实用法。
2. **禁止猜测不存在的 Viva API**：所有 UI 控件、布局、主题、托盘、无头测试调用必须以实测到的 Viva 源码签名为准。
3. **检查本地环境**：确认 `go version`、`git` 及当前操作系统（Windows / macOS / Linux），确保编译命令在当前平台可直接运行。

---

## 硬性架构约束
1. **单二进制多角色**：`cmd/vthrone/main.go` 支持默认启动 GUI、`vthrone daemon` 启动核心守护进程、`vthrone ctl` 启动 CLI。
2. **进程与权限隔离**：GUI 与 Daemon 严禁共享核心运行状态内存，必须通过本地 IPC（Unix Domain Socket / Windows Named Pipe + 本地随机 Token 鉴权）通信。
3. **无 CGO 数据库**：使用纯 Go SQLite（`modernc.org/sqlite`）实现持久化，启用 WAL 模式与外键约束。
4. **守住 0% 空闲 CPU**：GUI 窗口最小化/隐藏到托盘时，必须取消 Daemon 的高频流量事件订阅；前台展示时按 1000ms 节流聚合刷新。
5. **代码洁癖**：严禁引入 WebView/Electron/Qt 依赖；所有异步任务必须接入 `context.Context` 可取消链路。

---

## 分步开发清单（请按顺序逐项完成并自测）

### Step 1：初始化项目骨架与存储层
- 初始化 `go.mod` 和 `DESIGN.md` 第 6 节规定的目录结构。
- 在 `internal/storage` 中实现 SQLite 初始化、Schema 迁移（`groups`, `profiles`, `routing_profiles`, `routing_rules`, `ip_lists`, `settings`）及基础 CRUD Repository。
- **验证**：编写并运行 `go test ./internal/storage/...` 全部通过。

### Step 2：实现协议解析器与 sing-box 配置编译器
- 在 `internal/parser` 中实现常用分享链接解析器：至少支持 `vless://`、`vmess://`、`ss://`、`trojan://`、`hy2://`、`tuic://`、`socks://`、`http://` 以及剪贴板多行批量解析。
- 在 `internal/core/builder` 中实现 `ConfigBuilder`：将 `Profile` + `RoutingProfile` + 本地 Mixed 入站配置编译为合法的 `sing-box` JSON。
- 在 `internal/core/singbox` 中内嵌 `github.com/sagernet/sing-box`，实现原子启动、停止、平滑重载与基础流量统计 Hook。
- **验证**：编写单测验证各协议解析准确、生成 JSON 可被 `sing-box` 校验通过，运行 `go test ./internal/parser/... ./internal/core/...`。

### Step 3：实现跨平台 System Proxy 与 Daemon IPC 服务
- 在 `internal/platform/sysproxy` 中使用 build tags（`_windows.go` / `_darwin.go` / `_linux.go`）实现系统代理的开启、关闭与 Bypass 列表设置（含程序退出自动还原）。
- 在 `internal/api` 与 `internal/daemon` 中实现本地 IPC Server & Client（UDS / Named Pipe + Token 文件鉴权），实现 `StartProfile`、`StopCore`、`GetStatus`、`SetProxyMode`、`ListProfiles`、`ImportContent` 以及带 `EventSubReq` 可见性参数的事件流推送。
- 在 `internal/ctl` 中实现基础 `vthrone ctl status / start / stop / import` 子命令。
- **验证**：编写 Daemon + Client 集成测试，运行 `go test -race ./internal/api/... ./internal/daemon/...`。

### Step 4：基于 Viva 构建现代化桌面 UI（Simple / Advanced 骨架）
- 在 `internal/ui/theme` 中定义 Design Tokens（Light / Dark / Follow System 主题与延迟语义色）。
- 在 `internal/ui/layout` 中搭建三段式现代主工作台：
  - 顶部状态栏（当前节点状态、系统代理开关、`Ctrl+K`/`Cmd+K` 命令面板入口）；
  - 左侧可折叠导航栏（仪表盘、节点与分组、路由、日志、设置 + 简易/专家模式切换开关）；
  - 主内容区 + 右侧滑出抽屉（用于节点编辑与 JSON 预览，避免嵌套弹窗）。
- 实现核心页面：
  - `dashboard`：极简模式默认首屏（大连接开关卡片、当前节点/延迟、实时速率曲线、快速切换节点）；
  - `profiles`：分组 Tabs、节点列表（卡片/表格双视图）、剪贴板一键导入、删除与双击/点击连接、右侧编辑抽屉；
  - `logs`：固定容量 Ring Buffer 日志查看器（按级别过滤）；
  - `settings`：端口设置、主题切换、Simple/Advanced 模式开关。
- 接入 Viva 原生系统托盘（显示连接状态、右键快速连接/断开/退出），并在窗口隐藏时自动关闭高频流量事件订阅。

### Step 5：无头 UI 测试与构建交付
- 在 `tests/headless_ui` 中基于 Viva 的无头测试能力编写至少 3 条端到端 UI 测试：
  1. 启动后默认进入仪表盘并成功切换 Light/Dark 主题；
  2. 导入测试分享链接后节点列表正确渲染；
  3. 切换 Simple/Advanced 模式及触发 `Ctrl+K` 命令面板响应正确。
- 执行全量构建与检查：
  - `go test -race ./...`
  - `go build -o dist/vthrone ./cmd/vthrone`
- 在终端输出构建产物路径、实测运行方法及已知待办项（供进入 Milestone 2）。

---

## 验收标准（Definition of Done）
- [ ] `go build ./cmd/vthrone` 零错误、零警告产出单二进制可执行文件。
- [ ] `go test -race ./...` 全部通过（含 storage、parser、builder、IPC 与 headless UI 测试）。
- [ ] 运行 `./dist/vthrone` 可正常拉起现代化 Viva 原生界面、自动连接或拉起本地 Daemon、导入分享链接并切换系统代理。