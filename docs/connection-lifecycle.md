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

## Windows 节点连接与 TUN

- 使用新版前先从托盘退出旧版。两个版本共用数据目录和本机 IPC，旧后台仍在运行时，新窗口会提示重新启动。
- 连接时如果本地端口已被占用，点击「调整网络」打开「系统设置 → 常规与外观 → 网络与代理」。选择建议的空闲端口并保存。建议值只代表检查时的状态，开始连接时还会再检查。
- 默认跟随系统路由。其他 VPN 已经接管节点流量、导致 HTTPS 验证失败时，可以主动选择以太网或 Wi-Fi。指定后，VLESS XHTTP 与 TCP REALITY 主节点的连接和 URL 测速使用已安装的官方 Xray 从该网卡发出，可能绕过其他 VPN。其他协议及 TCP 握手测速保持原行为。网卡不可用时会报错，需要断开后重新选择。网卡选择仅保存在本机，不随备份迁移。
- Windows 已内置 Wintun。使用 TUN 前请关闭其他软件的 TUN。普通权限下开启 TUN 或连接已预选 TUN 的节点时，可在弹窗中选择「以管理员身份重启」，再确认 Windows 授权。取消授权时保留当前连接。普通系统代理无需管理员权限。
- 管理员进程核实当前账户、程序和数据目录后，原窗口才会停止自己启动的后台。窗口和 WebView2 保持原权限，授权后台跟随原窗口进程退出。管理外部内核或还原备份前，请先退出再以普通权限打开 Velora。重启会短暂中断网络。新后台会重新验证管理员权限，尝试连接指定节点并检查 TUN。若其他实例正在管理后台，请先退出该实例。
- 断开时可在「首页仪表盘」预选 TUN。预选只保存偏好，点击「连接」、双击节点或从托盘一键连接时才会启用。界面显示「已接管」后，表示程序已核实虚拟网卡和探测路由。连接后也能直接切换 TUN。
- 桌面端会记住预选和连接后成功切换的结果，断开或重启后仍保留。关闭 TUN 开关即可取消。Windows 下使用 TUN 时暂停自动设置系统代理，用户可手动同时启用。预选 TUN 启动失败时会尝试停止本次连接并恢复路由，保留选择供重试。恢复备份后需重新预选。
- Xray 传输由本地内核通过回环 SOCKS5 转发。Windows TUN 只允许固定 IP、绑定物理网卡的受控 Xray 传输，避免上游连接或域名解析再次进入 TUN。独立原生内核仍不启用 TUN。虚拟网卡正在接管探测路由时阻止叠加，出口网卡失效时尝试停止并恢复路由。

## 守护进程异常退出

- 守护进程取得 IPC 端点后，在接受控制请求前检查系统代理恢复记录。Windows 逐项记录 WinINET 注册表值及其类型，Linux 逐项记录 GNOME 代理设置，macOS 按网络服务和代理类型记录。恢复过程中再次中断，下次启动仍会核对当前值。
- Linux 的 `gsettings` 和 macOS 的 `networksetup` 每次执行限时 10 秒。启动恢复时所有命令共用 5 秒预算，给桌面端连接 IPC 留出时间。恢复失败会写入日志，可通过「停止内核」重试。
- Windows 守护进程在首次启动外置内核前加入带有 `KILL_ON_JOB_CLOSE` 的 [Job Object](https://learn.microsoft.com/en-us/windows/win32/procthread/job-objects)，子进程在创建时加入同一作业。Linux 为外置内核设置 [父线程退出信号](https://man7.org/linux/man-pages/man2/PR_SET_PDEATHSIG.2const.html)，创建线程保持到子进程退出。macOS 尚无同等的强杀联动。

## 验收设计

- 基于本地合成 HTTPS 服务及可证明经过的独立 HTTP CONNECT 上游，校验失败、正确连接、竞争监听、错误 TLS、坏节点切换回退、恢复后重测与停止。
- 单独的 GitHub 托管 Windows runner 测试才允许触碰该临时机器的 WinINET 配置；检查原注册表值与类型、真实原生 WinINET PRECONFIG 请求穿过当前代理取得独特 marker、失败时未接管以及退出恢复。默认本机测试不修改 OS 代理。
- 三个平台的模拟代理测试会中断写入、创建新的管理器并检查还原结果。Windows 和 Linux 另用本机测试进程验证强制结束父进程后子进程持有的回环连接会断开。
- CI 渲染测试核对核心运行不自动等于连通性已验证。所有截图和构建不能代替实际 Windows 网络行为。
- 默认检测 URL 为现有配置的 HTTPS 204 地址；如果该目标本身不可达，必须显示失败而不能自动接管。按直连环境/策略配置可达检测目标，不得关闭 TLS 校验掩盖问题。

## Windows 实机抽测

在一台 Windows x64 电脑上，使用已安装并校验的官方 Xray 和指定物理出口，三个固定 IP 节点的混合端口 HTTPS 检测均返回 204。单独启用 Velora TUN 后，直接向 DNS 返回的 Fake-IP 发起 TLS 请求，保留原域名进行 SNI 和证书校验。连接记录中，合成 IPv4、IPv6 对应的海外请求均从 `managed-tun-in` 进入并走 `proxy`，国内直连请求走 `direct`。开启 DNS 分流和并行解析后，命中国内直连域名的查询返回真实地址，海外域名仍返回 Fake-IP。

仅使用 Fake-IP 时，国内站点首次请求可能超时。另一款代理软件接管 TUN 时，本机混合端口的代理请求成功，部分域名直连请求仍超时。指定物理出口只作用于支持的 Xray 节点传输。排查此类问题时，请分别核对混合端口、实际出站及系统当前的 TUN 网卡。

## 边界

本次抽测覆盖单机上的 Windows TUN 流量及正常切换后的路由恢复。真实用户订阅、不同网卡和网络的兼容性，以及崩溃或断电后的真实系统代理恢复仍待验收。当前仅在 develop 构建测试候选，不发布新正式版本。
