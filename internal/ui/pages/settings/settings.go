package settings

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 系统设置 page.
type Actions struct {
	OnSaveSettings func(next storage.GlobalSettings)
	OnSetTheme     func(mode string)
	OnSetAccent    func(accentID string)
}

// State holds persistent form & switch bindings for 系统设置.
type State struct {
	MixedPortText string
	Loaded        bool

	AutoSysProxySwitch bool
	AllowLANSwitch     bool
	MinToTraySwitch    bool
	DNSLeakSwitch      bool
	StrictRouteSwitch  bool
}

// View renders the Chinese 系统设置 page with 6 theme accents, appearance mode,
// core engine details, local mixed port, TUN stack, and system tray behavior.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	s := snap.Settings
	if !state.Loaded {
		state.MixedPortText = strconv.Itoa(s.MixedPort)
		state.Loaded = true
	}

	// 1. Theme Mode & 6 Accent Swatches
	vcomp.SectionCard(
		"外观与主题强调色",
		"支持 6 款精选主题色与深色/浅色模式切换，设置将实时生效并持久化保存。",
		t,
		nil,
		func() {
			ui.Column().FillWidth().Gap(14).Children(func() {
				vcomp.SettingsRow(
					"界面色彩模式",
					"自由切换暗夜深色、明亮浅色或自动跟随操作系统外观",
					t,
					func() {
						ui.Row().Gap(8).Children(func() {
							renderModeButton("深色模式", "dark", s.ThemeMode, act.OnSetTheme)
							renderModeButton("浅色模式", "light", s.ThemeMode, act.OnSetTheme)
							renderModeButton("跟随系统", "system", s.ThemeMode, act.OnSetTheme)
						})
					},
				)

				vcomp.HairlineH(t)

				ui.Column().FillWidth().Gap(8).Children(func() {
					ui.Text("主题强调色（6 款预设）").FontSize(13).Weight(gfx.WeightMedium).Color(t.TextPrimary)
					ui.Row().FillWidth().Gap(10).Children(func() {
						for _, preset := range theme.AccentPresets {
							pCopy := preset
							selected := strings.EqualFold(s.AccentColor, pCopy.ID)
							border := t.Border
							bg := t.BgCardElevated
							if selected {
								border = pCopy.Color
								bg = pCopy.Color.WithAlpha(0.14)
							}
							btn := ui.Row().Grow(1).Items(ui.Center).Justify(ui.Center).Gap(7).PadY(9).PadX(10).Radius(9).
								Background(bg).Border(1, border)
							vcomp.Interactive(btn, "accent-"+pCopy.ID, t, func() {
								if act.OnSetAccent != nil {
									act.OnSetAccent(pCopy.ID)
								}
							}).Children(func() {
								ui.Row().Size(12, 12).Radius(999).Background(pCopy.Color).Shrink(0)
								ui.Text(pCopy.Name).FontSize(12).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
							})
						}
					})
				})
			})
		},
	)

	// 2. Inbound & Network Preferences
	vcomp.SectionCard(
		"入站端口与系统代理",
		"配置本地 HTTP/SOCKS5 混合监听端口、局域网共享及启动时自动配置系统代理。",
		t,
		nil,
		func() {
			ui.Column().FillWidth().Gap(6).Children(func() {
				vcomp.SettingsRow(
					"本地混合代理端口 (Mixed Port)",
					"同时承载 HTTP 与 SOCKS5 入站流量，修改后点击保存立即应用",
					t,
					func() {
						ui.Row().Gap(8).Items(ui.Center).Children(func() {
							ui.TextField(&state.MixedPortText, "混合端口", "2080").Width(110)
							if ui.Button("保存端口").Secondary().Small().Clicked() && act.OnSaveSettings != nil {
								p, err := strconv.Atoi(strings.TrimSpace(state.MixedPortText))
								if err == nil && p > 0 && p <= 65535 {
									next := s
									next.MixedPort = p
									act.OnSaveSettings(next)
								}
							}
						})
					},
				)
				vcomp.HairlineH(t)
				vcomp.SettingsRow(
					"连接节点时自动开启系统代理",
					"启动代理核心后自动写入系统代理设置，断开或退出时自动还原",
					t,
					func() {
						state.AutoSysProxySwitch = s.AutoSetSystemProxy
						ui.Switch(&state.AutoSysProxySwitch, "自动设置系统代理")
						if state.AutoSysProxySwitch != s.AutoSetSystemProxy && act.OnSaveSettings != nil {
							next := s
							next.AutoSetSystemProxy = state.AutoSysProxySwitch
							act.OnSaveSettings(next)
						}
					},
				)
				vcomp.HairlineH(t)
				vcomp.SettingsRow(
					"允许局域网设备连接 (Allow LAN)",
					"开启后监听 0.0.0.0，允许同一局域网下的手机或主机共享代理",
					t,
					func() {
						state.AllowLANSwitch = s.AllowLAN
						ui.Switch(&state.AllowLANSwitch, "允许局域网共享")
						if state.AllowLANSwitch != s.AllowLAN && act.OnSaveSettings != nil {
							next := s
							next.AllowLAN = state.AllowLANSwitch
							act.OnSaveSettings(next)
						}
					},
				)
			})
		},
	)

	// 3. TUN Stack & DNS Leak Protection
	vcomp.SectionCard(
		"TUN 虚拟网卡与安全防护",
		"为不支持系统代理的终端、游戏及原生应用提供三层透明接管能力。",
		t,
		nil,
		func() {
			ui.Column().FillWidth().Gap(6).Children(func() {
				vcomp.SettingsRow(
					"TUN 协议栈实现",
					"Mixed 模式兼顾低内存占用与高吞吐稳定性（推荐）",
					t,
					func() {
						ui.Row().Gap(8).Children(func() {
							renderStackButton("Mixed (推荐)", "mixed", s, act.OnSaveSettings)
							renderStackButton("gVisor", "gvisor", s, act.OnSaveSettings)
							renderStackButton("System", "system", s, act.OnSaveSettings)
						})
					},
				)
				vcomp.HairlineH(t)
				vcomp.SettingsRow(
					"DNS 防泄漏保护",
					"强制远程域名经由加密 DoH 隧道解析，避免本地运营商污染",
					t,
					func() {
						state.DNSLeakSwitch = s.DNSLeakProtect
						ui.Switch(&state.DNSLeakSwitch, "开启 DNS 防泄漏")
						if state.DNSLeakSwitch != s.DNSLeakProtect && act.OnSaveSettings != nil {
							next := s
							next.DNSLeakProtect = state.DNSLeakSwitch
							act.OnSaveSettings(next)
						}
					},
				)
				vcomp.HairlineH(t)
				vcomp.SettingsRow(
					"严格路由接管 (Strict Route)",
					"防止部分应用绕过 TUN 网卡直连外网",
					t,
					func() {
						state.StrictRouteSwitch = s.StrictRoute
						ui.Switch(&state.StrictRouteSwitch, "严格路由")
						if state.StrictRouteSwitch != s.StrictRoute && act.OnSaveSettings != nil {
							next := s
							next.StrictRoute = state.StrictRouteSwitch
							act.OnSaveSettings(next)
						}
					},
				)
				vcomp.HairlineH(t)
				vcomp.SettingsRow(
					"关闭窗口时最小化至系统托盘",
					"隐藏主窗口后自动暂停高频遥测流，保持 0% 闲置占用",
					t,
					func() {
						state.MinToTraySwitch = s.MinimizeToTrayOnClose
						ui.Switch(&state.MinToTraySwitch, "最小化到托盘")
						if state.MinToTraySwitch != s.MinimizeToTrayOnClose && act.OnSaveSettings != nil {
							next := s
							next.MinimizeToTrayOnClose = state.MinToTraySwitch
							act.OnSaveSettings(next)
						}
					},
				)
			})
		},
	)

	// 4. Core Engine & Runtime Metadata
	vcomp.SectionCard(
		"核心引擎与跨平台架构信息",
		"Veyra 采用纯 Go 静态单二进制架构：无 Electron/WebView，原生 GPU 渲染 + 独立隔离 sing-box 守护进程。",
		t,
		nil,
		func() {
			ui.Row().FillWidth().Gap(12).Children(func() {
				vcomp.StatCard("内嵌代理核心", "sing-box 1.12", "纯 Go 静态链接 · 零外部依赖", t.Accent, t)
				vcomp.StatCard("图形界面引擎", "Viva 0.7 GPU", "无 WebView · 自定义无边框标题栏", t.Success, t)
				vcomp.StatCard("运行环境", fmt.Sprintf("%s / %s", runtime.GOOS, runtime.GOARCH), "支持 Windows / macOS / Linux 三端统一", t.Violet, t)
			})
		},
	)
}

func renderModeButton(label, mode, active string, onSet func(string)) {
	if strings.EqualFold(active, mode) {
		ui.Button(label).Small()
	} else if ui.Button(label).Secondary().Small().Clicked() && onSet != nil {
		onSet(mode)
	}
}

func renderStackButton(label, stack string, s storage.GlobalSettings, onSave func(storage.GlobalSettings)) {
	cur := s.TUNStack
	if cur == "" {
		cur = "mixed"
	}
	if strings.EqualFold(cur, stack) {
		ui.Button(label).Small()
	} else if ui.Button(label).Secondary().Small().Clicked() && onSave != nil {
		next := s
		next.TUNStack = stack
		onSave(next)
	}
}
