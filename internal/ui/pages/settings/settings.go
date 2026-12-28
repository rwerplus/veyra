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
	OnUpdatePage   func()
	OnBackupPage   func()
	OnToggleTUN    func(bool)
	TUNPending     bool
}

// State holds persistent form & switch bindings for 系统设置.
type State struct {
	MixedPortText                                               string
	Loaded                                                      bool
	Tab                                                         string
	TestURL, TestConcurrency, TestTimeout, SubAgent, SubTimeout string

	AdBlockLoaded                                     bool
	AdBlockText, AdBlockError                         string
	LANLoaded, LANReveal, LANConfirm                  bool
	LANAddress, LANPort, LANUser, LANSecret, LANError string
	AutoSysProxySwitch                                bool
	MinToTraySwitch                                   bool
}

// View renders the Chinese 系统设置 page with 6 theme accents, appearance mode,
// core engine details, local mixed port, TUN stack, and system tray behavior.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	s := snap.Settings
	if !state.Loaded {
		state.MixedPortText = strconv.Itoa(s.MixedPort)
		state.TestURL = s.TestURL
		state.TestConcurrency = strconv.Itoa(s.TestConcurrency)
		state.TestTimeout = strconv.Itoa(s.TestTimeoutSec)
		state.SubAgent = s.SubscriptionUserAgent
		state.SubTimeout = strconv.Itoa(s.SubscriptionTimeoutSec)
		state.Loaded = true
	}

	if state.Tab == "" {
		state.Tab = "appearance"
	}
	tabs := []struct{ id, label string }{{"appearance", "外观"}, {"general", "常规"}, {"connection", "连接"}, {"test", "测试"}, {"subscription", "订阅"}, {"update", "更新"}, {"logs", "日志"}, {"diagnostics", "诊断"}, {"backup", "备份"}}
	count := len(tabs)
	if storage.NormalizeTextScale(s.TextScalePercent) >= 140 {
		count = 5
	}
	for start := 0; start < len(tabs); start += count {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			for _, tab := range tabs[start:min(start+count, len(tabs))] {
				vcomp.ModeChoice(tab.label, state.Tab == tab.id, false, t, func() { state.Tab = tab.id })
			}
		})
	}

	switch state.Tab {
	case "backup":
		if act.OnBackupPage != nil {
			act.OnBackupPage()
		}
		return
	case "update":
		if act.OnUpdatePage != nil {
			act.OnUpdatePage()
		}
		return
	case "general":
		renderGeneral(state, s, t, act)
		return
	case "logs":
		renderLogSettings(s, t, act)
		return
	case "test":
		renderTestSettings(state, s, t, act)
		return
	case "subscription":
		renderSubscriptionSettings(state, s, t, act)
		return
	case "diagnostics":
		renderDiagnostics(snap, t)
		return
	case "connection":
		renderConnection(state, s, snap, t, act)
		return
	}
	// 1. Theme Mode & 6 Accent Swatches
	vcomp.SectionCard(
		"外观与主题强调色",
		"",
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
					ui.Text("视觉风格").Weight(gfx.WeightSemibold).Color(t.TextPrimary)
					ui.Row().FillWidth().Gap(8).Children(func() {
						for _, style := range []string{"classic", "modern", "glass"} {
							choice := style
							vcomp.ModeChoice(theme.StyleLabel(choice), string(theme.NormalizeStyle(s.VisualStyle)) == choice, false, t, func() {
								if act.OnSaveSettings != nil {
									next := s
									next.VisualStyle = choice
									act.OnSaveSettings(next)
								}
							})
						}
					})
					ui.Text(theme.MaterialStatus(s.VisualStyle, t.MaterialActive)).Color(t.TextMuted)
				})
				vcomp.HairlineH(t)
				vcomp.SettingsRow("减少动效", "", t, func() {
					reduced := s.ReduceMotion
					if vcomp.Switch(&reduced, "减少动效", t) && act.OnSaveSettings != nil {
						next := s
						next.ReduceMotion = reduced
						act.OnSaveSettings(next)
					}
				})
				vcomp.HairlineH(t)
				vcomp.SettingsRow("界面字号", "全局文字大小，保存后立即生效", t, func() {
					percent := storage.NormalizeTextScale(s.TextScalePercent)
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						if vcomp.Button("减小字号").Small().Secondary().Disabled(percent <= 100).Clicked() && act.OnSaveSettings != nil {
							next := s
							next.TextScalePercent = storage.NormalizeTextScale(percent - 10)
							act.OnSaveSettings(next)
						}
						ui.Text(fmt.Sprintf("%d%%", percent)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
						if vcomp.Button("放大字号").Small().Secondary().Disabled(percent >= 150).Clicked() && act.OnSaveSettings != nil {
							next := s
							next.TextScalePercent = storage.NormalizeTextScale(percent + 10)
							act.OnSaveSettings(next)
						}
						if vcomp.Button("恢复默认").Small().Ghost().Disabled(percent == 100).Clicked() && act.OnSaveSettings != nil {
							next := s
							next.TextScalePercent = 100
							act.OnSaveSettings(next)
						}
					})
				})
				vcomp.HairlineH(t)
				vcomp.SettingsRow("界面字体", "默认使用系统字体（在 React 版本可选择已安装字体）", t, func() {
					label := "系统默认"
					if s.UIFontMode == "custom" && s.UIFontFamily != "" {
						label = s.UIFontFamily
					}
					ui.Row().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(label).Color(t.TextPrimary)
						if vcomp.Button("恢复系统默认").Small().Secondary().Disabled(s.UIFontMode != "custom").Clicked() && act.OnSaveSettings != nil {
							next := s
							next.UIFontMode = "system"
							next.UIFontFamily = ""
							act.OnSaveSettings(next)
						}
					})
				})
				vcomp.HairlineH(t)
				vcomp.SettingsRow("炫彩 Logo", "同步窗口、侧栏与托盘", t, func() {
					colorful := s.ColorfulLogo
					if vcomp.Switch(&colorful, "炫彩 Logo", t) && act.OnSaveSettings != nil {
						next := s
						next.ColorfulLogo = colorful
						act.OnSaveSettings(next)
					}
				})
				vcomp.HairlineH(t)

				ui.Column().FillWidth().Gap(8).Children(func() {
					ui.Text("主题强调色（6 款预设）").FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightMedium).Color(t.TextPrimary)
					for start := 0; start < len(theme.AccentPresets); start += 3 {
						ui.Row().FillWidth().Gap(10).Children(func() {
							for _, preset := range theme.AccentPresets[start:min(start+3, len(theme.AccentPresets))] {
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
									ui.Text(pCopy.Name).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
								})
							}
						})
					}
				})
			})
		},
	)

}

func renderConnection(state *State, s storage.GlobalSettings, snap store.Snapshot, t theme.Tokens, act Actions) {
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
					"HTTP 与 SOCKS5 本机入站；停止核心后修改",
					t,
					func() {
						ui.Row().Gap(8).Items(ui.Center).Children(func() {
							ui.TextField(&state.MixedPortText, "混合端口", "2080").Width(110)
							if vcomp.Button("保存端口").Secondary().Small().Clicked() && act.OnSaveSettings != nil {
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
					"仅在系统支持且能安全恢复时设置",
					t,
					func() {
						state.AutoSysProxySwitch = s.AutoSetSystemProxy
						vcomp.Switch(&state.AutoSysProxySwitch, "自动设置系统代理", t)
						if state.AutoSysProxySwitch != s.AutoSetSystemProxy && act.OnSaveSettings != nil {
							next := s
							next.AutoSetSystemProxy = state.AutoSysProxySwitch
							act.OnSaveSettings(next)
						}
					},
				)
			})
		},
	)

	renderLAN(state, s, snap, t, act)
	renderAdBlock(state, s, snap, t, act)
	vcomp.SectionCard("网络接管", "", t, nil, func() {
		st := snap.Status
		vcomp.SettingsRow("TUN 模式", "实验性；启动内嵌核心后有权限才可启用", t, func() {
			if st.TUNState == "restore_failed" {
				if vcomp.Button("重试路由恢复").Small().Danger().Disabled(act.TUNPending).Clicked() && act.OnToggleTUN != nil {
					act.OnToggleTUN(false)
				}
			} else {
				vcomp.TogglePill("TUN", st.TUNEnabled, false, !act.TUNPending && st.Running && !st.CoreExternal, t, func() {
					if act.OnToggleTUN != nil {
						act.OnToggleTUN(!st.TUNEnabled)
					}
				})
			}
		})
		vcomp.SettingsRow("TUN 域名解析", "关闭 TUN 后可切换。Fake-IP 自动排除内网和 hosts 域名", t, func() {
			locked := act.TUNPending || st.TUNEnabled || (st.TUNState != "" && st.TUNState != "off")
			ui.Row().Gap(6).Children(func() {
				for _, mode := range []string{"真实 IP", "Fake-IP"} {
					fake := mode == "Fake-IP"
					vcomp.ModeChoice(mode, s.TUNFakeIP == fake, locked, t, func() {
						if act.OnSaveSettings != nil {
							next := s
							next.TUNFakeIP = fake
							act.OnSaveSettings(next)
						}
					})
				}
			})
		})
		vcomp.SettingsRow("TUN 协议栈", "停止核心后切换", t, func() {
			ui.Row().Gap(6).Children(func() {
				for _, stack := range []string{"mixed", "system", "gvisor"} {
					vcomp.ModeChoice(stack, s.TUNStack == stack, st.Running || act.TUNPending, t, func() {
						if act.OnSaveSettings != nil {
							next := s
							next.TUNStack = stack
							act.OnSaveSettings(next)
						}
					})
				}
			})
		})
	})
}

func renderGeneral(state *State, s storage.GlobalSettings, t theme.Tokens, act Actions) {
	vcomp.SectionCard("窗口与托盘", "", t, nil, func() {
		vcomp.SettingsRow("启动时隐藏主窗口", "下次启动且托盘可用时生效", t, func() {
			v := s.StartHidden
			if vcomp.Switch(&v, "启动隐藏", t) && act.OnSaveSettings != nil {
				next := s
				next.StartHidden = v
				act.OnSaveSettings(next)
			}
		})
		vcomp.SettingsRow("禁用系统托盘", "下次启动生效；关闭窗口退出程序", t, func() {
			v := s.DisableTray
			if vcomp.Switch(&v, "禁用托盘", t) && act.OnSaveSettings != nil {
				next := s
				next.DisableTray = v
				act.OnSaveSettings(next)
			}
		})
		vcomp.SettingsRow("删除配置前确认", "建议保留确认以避免误删", t, func() {
			v := !s.SkipDeleteConfirm
			if vcomp.Switch(&v, "删除前确认", t) && act.OnSaveSettings != nil {
				next := s
				next.SkipDeleteConfirm = !v
				act.OnSaveSettings(next)
			}
		})
		vcomp.SettingsRow("关闭窗口时最小化到托盘", "", t, func() {
			state.MinToTraySwitch = s.MinimizeToTrayOnClose
			if vcomp.Switch(&state.MinToTraySwitch, "最小化到托盘", t) && act.OnSaveSettings != nil {
				next := s
				next.MinimizeToTrayOnClose = state.MinToTraySwitch
				act.OnSaveSettings(next)
			}
		})
	})
}
func renderTestSettings(state *State, s storage.GlobalSettings, t theme.Tokens, act Actions) {
	vcomp.SectionCard("节点测试", "", t, nil, func() {
		vcomp.SettingsRow("测试类型", "URL 验证真实代理；TCP 仅端口握手，不适用于 QUIC", t, func() {
			ui.Row().Gap(6).Children(func() {
				for _, x := range []struct{ id, label string }{{"url", "URL 测试"}, {"tcp", "TCP 握手"}} {
					vcomp.ModeChoice(x.label, s.TestMode == x.id, false, t, func() {
						if act.OnSaveSettings != nil {
							next := s
							next.TestMode = x.id
							act.OnSaveSettings(next)
						}
					})
				}
			})
		})
		ui.TextField(&state.TestURL, "HTTPS 测试地址", "https://www.gstatic.com/generate_204").FillWidth()
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ui.TextField(&state.TestConcurrency, "并发数量 (1–16)", "8").Grow(1)
			ui.TextField(&state.TestTimeout, "超时秒数 (3–20)", "7").Grow(1)
		})
		validURL := storage.ValidTestURL(strings.TrimSpace(state.TestURL))
		n, e := strconv.Atoi(state.TestConcurrency)
		timeout, e2 := strconv.Atoi(state.TestTimeout)
		valid := validURL && e == nil && e2 == nil && n >= 1 && n <= 16 && timeout >= 3 && timeout <= 20
		if !valid {
			ui.Text("请输入有效 HTTPS 地址、并发和超时范围").Color(t.Danger)
		}
		if vcomp.Button("保存测试设置").Disabled(!valid).Clicked() && act.OnSaveSettings != nil {
			next := s
			next.TestURL = strings.TrimSpace(state.TestURL)
			next.TestConcurrency = n
			next.TestTimeoutSec = timeout
			act.OnSaveSettings(next)
		}
	})
}
func renderSubscriptionSettings(state *State, s storage.GlobalSettings, t theme.Tokens, act Actions) {
	vcomp.SectionCard("订阅请求", "", t, nil, func() {
		ui.TextField(&state.SubAgent, "User-Agent", "Velora/1.0 sing-box").FillWidth()
		ui.TextField(&state.SubTimeout, "HTTP 超时秒数 (5–60)", "12").Width(200)
		timeout, e := strconv.Atoi(state.SubTimeout)
		valid := storage.ValidSubscriptionAgent(strings.TrimSpace(state.SubAgent)) && e == nil && timeout >= 5 && timeout <= 60
		if !valid {
			ui.Text("请输入有效 User-Agent 及超时").Color(t.Danger)
		}
		if vcomp.Button("保存订阅设置").Disabled(!valid).Clicked() && act.OnSaveSettings != nil {
			next := s
			next.SubscriptionUserAgent = strings.TrimSpace(state.SubAgent)
			next.SubscriptionTimeoutSec = timeout
			act.OnSaveSettings(next)
		}
		ui.Text("每个分组可单独选择定时更新与是否通过当前代理。").Color(t.TextSecondary)
	})
}
func renderLogSettings(s storage.GlobalSettings, t theme.Tokens, act Actions) {
	vcomp.SectionCard("核心日志级别", "下次核心启动或重新应用配置生效", t, nil, func() {
		ui.Row().Gap(6).Children(func() {
			for _, level := range []string{"debug", "info", "warn", "error"} {
				vcomp.ModeChoice(level, s.LogLevel == level, false, t, func() {
					if act.OnSaveSettings != nil {
						next := s
						next.LogLevel = level
						act.OnSaveSettings(next)
					}
				})
			}
		})
	})
}
func renderDiagnostics(snap store.Snapshot, t theme.Tokens) {
	vcomp.SectionCard("运行诊断", "", t, nil, func() {
		vcomp.SettingsRow("当前核心", snap.Status.CoreType+" "+snap.Status.CoreVersion, t, nil)
		vcomp.SettingsRow("运行环境", fmt.Sprintf("%s / %s", runtime.GOOS, runtime.GOARCH), t, nil)
		vcomp.SettingsRow("系统代理", fmt.Sprintf("%v", snap.Status.SystemProxy), t, nil)
		vcomp.SettingsRow("混合代理端口", fmt.Sprintf("%d", snap.Status.MixedPort), t, nil)
		vcomp.SettingsRow("实际核心运行", fmt.Sprintf("%v", snap.Status.Running), t, nil)
		vcomp.SettingsRow("TUN 路由状态", snap.Status.TUNState, t, nil)
	})
}

func renderModeButton(label, mode, active string, onSet func(string)) {
	if strings.EqualFold(active, mode) {
		vcomp.Button(label).Small()
	} else if vcomp.Button(label).Secondary().Small().Clicked() && onSet != nil {
		onSet(mode)
	}
}
