# React 桌面界面重构

用户于 2026-12-22 确认采用 React + TypeScript + Tailwind + shadcn/ui 与 Wails；保持现有 Go daemon、内核、IPC 认证、SQLite、配置编译及安全约束不变。当前 Windows x64 小步测试，不提前替换已验证的旧原生壳或发布正式版。

## 界面层次
- 主控制台常驻顶部，连接/断开与当前内核状态在第一行，代理规则／全局／直连与系统代理、TUN 同一层级。任何页面都可找到 TUN，无法启用时展示真实原因；禁止未验证的乐观选中状态。
- 左侧导航按工作台、监控与工具、系统分区。状态只显示一次，流量数据来自守护进程，不在生产包内合成节点、连接或流量。
- 保留原 Veyra 品牌以及彩色图标设置、深浅模式、强调色、经典/柔和/玻璃独立视觉风格、减少动效。系统原生材质能力和 Web CSS 玻璃视觉不可混淆。
- **默认操作系统界面字体**。通过已安装本地字体枚举选择全局字体，具有中文、英文、数字预览、字号 100–150%、恢复系统默认。字体设置独立于主题，跨重启持久化；不下载远程字体，不直接拼接未经验证的 CSS。
- 设计来源： [Clash Verge Rev 官方快速入门](https://www.clashverge.dev/guide/quickstart.html#tun)、[Throne 官方网络接管说明](https://throneproj.github.io/guides/proxy_modes/)、[shadcn/ui 官方 Vite](https://ui.shadcn.com/docs/installation/vite)、[Wails v2 手动构建](https://v2.wails.io/docs/guides/manual-builds/)；交互方式作参考，不复制其他产品界面资产。

## 实现
- `frontend/`是真正产品界面，根目录旧 `src/` 是历史模拟预览，不进入桌面 package。
- Go `reactui,desktop,production` 构建标签将同版本 daemon/worker/ctl 与 React Wails 入口打包至同一个 exe；未启用标签仍保留旧 Viva UI 作为回退。宿主使用嵌入式本地 SPA，禁止远程脚本、网络连接、外部导航和通用命令/任意 HTTP 接口；IPC 令牌仅在 Go。
- 真实桥接覆盖已有节点管理、代理组/覆写、订阅、连接分组和右键规则、日志、更新、备份、内核配置及 TUN。所有操作失败和权限结果需明确反馈。
- Windows 首轮采用独立 React 验收工作流。依赖精确锁定；前端真实渲染交互测试（测试环境专用合成桥接状态）、真实 Go IPC/core/security tests、实际打包 Windows WebView2 进程及首个 React 状态回读。测试图需标注测试合成数据。发布包不包含 mock bridge。Windows 实机 TUN 仍须独立验收。
- 未提交完整全平台 React 环境/系统托盘和签名的验收前，不将 React Windows 版说成正式跨平台发布。
