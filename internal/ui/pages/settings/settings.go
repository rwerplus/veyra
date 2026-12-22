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
}

// State holds persistent form & switch bindings for 系统设置.
type State struct {
	MixedPortText string
	Loaded        bool
	Tab           string

	AutoSysProxySwitch bool
	MinToTraySwitch    bool
}

// View renders the Chinese 系统设置 page with 6 theme accents, appearance mode,
// core engine details, local mixed port, TUN stack, and system tray behavior.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	s := snap.Settings
	if !state.Loaded {
		state.MixedPortText = strconv.Itoa(s.MixedPort)
		state.Loaded = true
	}

	if state.Tab == "" {
		state.Tab = "appearance"
	}
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		for _, tab := range []struct{ id, label string }{{"appearance", "外观"}, {"general", "常规"}, {"connection", "连接"}, {"update", "更新"}, {"logs", "日志"}, {"diagnostics", "诊断"}} {
			vcomp.ModeChoice(tab.label, state.Tab == tab.id, false, t, func() { state.Tab = tab.id })
		}
	})
	switch state.Tab {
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
	case "diagnostics":
		renderDiagnostics(snap, t)
		return
	case "connection":
		renderConnection(state, s, t, act)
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
						if vcomp.Button("恢复默认").Small().Ghost().Disabled(percent == 120).Clicked() && act.OnSaveSettings != nil {
							next := s
							next.TextScalePercent = 120
							act.OnSaveSettings(next)
						}
					})
				})
				vcomp.HairlineH(t)
				vcomp.SettingsRow("界面字体", "中文优先使用本机优质无衬线字体", t, func() {
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						for _, choice := range []struct{ mode, label string }{{"cjk", "中文优先"}, {"system", "系统默认"}} {
							vcomp.ModeChoice(choice.label, s.UIFontMode == choice.mode || s.UIFontMode == "" && choice.mode == "cjk", false, t, func() {
								if act.OnSaveSettings != nil {
									next := s
									next.UIFontMode = choice.mode
									act.OnSaveSettings(next)
								}
							})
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

func renderConnection(state *State, s storage.GlobalSettings, t theme.Tokens, act Actions) {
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
				vcomp.HairlineH(t)
				vcomp.SettingsRow("局域网共享", "暂不支持，避免暴露未经身份验证的代理端口", t, nil)
			})
		},
	)

	vcomp.SectionCard("网络接管", "", t, nil, func() {
		vcomp.SettingsRow("TUN 模式", "尚未完成路由、DNS 与权限验收", t, func() { vcomp.TogglePill("TUN（未开放）", false, false, false, t, func() {}) })
	})
}

func renderGeneral(state *State, s storage.GlobalSettings, t theme.Tokens, act Actions) {
	vcomp.SectionCard("窗口与托盘", "", t, nil, func() {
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
	})
}

func renderModeButton(label, mode, active string, onSet func(string)) {
	if strings.EqualFold(active, mode) {
		vcomp.Button(label).Small()
	} else if vcomp.Button(label).Secondary().Small().Clicked() && onSet != nil {
		onSet(mode)
	}
}
