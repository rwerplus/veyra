# Veyra 品牌图标

设计来源：项目所有者提供的 Proxy Cat 统一轮廓 SVG Logo 套件。保留猫咪主轮廓、表情和设计色，主程序仍称 Veyra；未引入设计预览页的 HTML 或 JavaScript。

- 主程序、侧栏和任务栏使用「极速稳定」翡翠青渐变标识作为固定品牌图案；这不表示运行速度。
- 资源目录 `internal/brand/assets` 保留全部六种主图标 SVG 与浅／深色托盘 SVG，程序嵌入 PNG。实际托盘按照已知连接状态与最近一次 TCP 延迟选择未连接、快、正常或偏慢；没有延迟样本时显示正常连接，不把测不到的延迟称为快速或异常。连接中与异常图案已保留，待准确的状态事件接入。
- Windows 在 CI 以固定版本 go-winres 生成 PE 图标资源并提取验证；macOS DMG 包含 ICNS，Linux DEB 安装标准 launcher 图标与 SVG，便携包附 PNG/SVG。所有平台最终显示细节仍需实际桌面验证。
