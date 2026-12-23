# Go 客户端连接管理重构：第一阶段

本候选继续使用 Veyra 自有 Go 守护进程、官方 sing-box 依赖与 React/shadcn + Wails。没有引入 Throne 程序、Qt 或 Throne API。不是 Throne 完整功能移植已完成的声明。

## 源码对照

固定参考 Throne 1.4.7，GPL-3.0。连接管理行为参照 [ConnectionManager.cpp](https://github.com/throneproj/Throne/blob/1.4.7/src/engine/connection/ConnectionManager.cpp)、[StartCoordinator.cpp](https://github.com/throneproj/Throne/blob/1.4.7/src/engine/connection/StartCoordinator.cpp) 与 [ConnectionModes.cpp](https://github.com/throneproj/Throne/blob/1.4.7/src/engine/connection/ConnectionModes.cpp)。独立 Go 实现，不复制 Qt 代码，不引入其 API；原版的完整异常处理与功能覆盖仍需后续逐项比对。

| 模块 | Veyra 第一阶段 |
|---|---|
| Connection Manager | `internal/daemon/connection_manager.go`：候选配置验证、原代理释放、新运行时启动、真实本地握手、目标 HTTPS 回读、持久化、系统代理应用、失败后的原运行时恢复。 |
| Connection Evidence | `internal/core/connection`：独立状态与真实 HTTP CONNECT + TLS 检测，证据绑定运行时世代及测试地址；不读取环境代理，不直接回退。 |
| Windows Network Manager | 继续利用原有 WinINET 事务和回退逻辑；读取实际注册表判断是否仍为已核实的自有配置。 |
| TUN | 继续利用原路由快照、权限及恢复检查；切换前后增加经过混合入站的 HTTPS 探测，但混合入站探测不等于 TUN 数据面流量证明。 |
| 诊断与界面 | 区分本地核心运行、远端检测未执行、目标可达、失败；提供显式重测。服务检测固定经过当前混合代理。 |

## 验收设计

- 基于本地合成 HTTPS 服务及可证明经过的独立 HTTP CONNECT 上游，校验失败、正确连接、竞争监听、错误 TLS、坏节点切换回退、恢复后重测与停止。
- 单独的 GitHub 托管 Windows runner 测试才允许触碰该临时机器的 WinINET 配置；检查原注册表值与类型、真实原生 WinINET PRECONFIG 请求穿过当前代理取得独特 marker、失败时未接管以及退出恢复。默认本机测试不修改 OS 代理。
- CI 渲染测试核对核心运行不自动等于连通性已验证。所有截图和构建不能代替实际 Windows 网络行为。
- 默认检测 URL 为现有配置的 HTTPS 204 地址；如果该目标本身不可达，必须显示失败而不能自动接管。按直连环境/策略配置可达检测目标，不得关闭 TLS 校验掩盖问题。

## 边界

真实用户订阅、Windows TUN 数据面与崩溃/断电后的系统代理恢复尚未验收；不可宣称生产就绪或推荐用户直接替换当前正常工作的代理。内核版本、订阅/路由配置能力，以及 Throne 所有界面功能的逐项兼容是另外的验收项。只在 develop 构建测试候选，不发布新正式版本。
