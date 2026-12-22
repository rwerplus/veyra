package settings

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"vthrone/internal/storage"
	"vthrone/internal/store"
	vcomp "vthrone/internal/ui/components"
	"vthrone/internal/ui/theme"
)

// Actions defines callbacks invoked when user preferences change.
type Actions struct {
	OnSaveSettings func(storage.GlobalSettings)
	OnSetTheme     func(string)
	OnToggleExpert func(bool)
}

// State tracks editable text inputs and bound switch fields for Settings.
type State struct {
	MixedPortText string
	SyncedPort    int
	ExpertVal     bool
	AllowLANVal   bool
	AutoProxyVal  bool
	MinToTrayVal  bool
}

// View renders the Settings page (Appearance, Inbound & System Proxy, Cross-Platform Architecture).
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	cfg := snap.Settings
	if state.SyncedPort != cfg.MixedPort || state.MixedPortText == "" {
		state.MixedPortText = strconv.Itoa(cfg.MixedPort)
		state.SyncedPort = cfg.MixedPort
	}

	ui.Column().FillWidth().Gap(16).Children(func() {
		// 1. Appearance & Workspace
		vcomp.SectionCard(
			"Appearance & Workspace",
			"Switch between Dark, Light, or System theme and choose Simple or Advanced mode",
			t,
			nil,
			func() {
				vcomp.SettingsRow(
					"Color Theme",
					"High-contrast Linear/Raycast inspired surfaces across Windows, macOS, and Linux",
					t,
					func() {
						ui.Row().Gap(6).Children(func() {
							for _, opt := range []struct {
								id, label string
							}{
								{"dark", "Dark"},
								{"light", "Light"},
								{"system", "System"},
							} {
								optCopy := opt
								ui.Key("theme-" + optCopy.id)
								btn := ui.Button(optCopy.label).Small()
								if strings.EqualFold(cfg.ThemeMode, optCopy.id) {
									btn = btn.Primary()
								} else {
									btn = btn.Outline()
								}
								if btn.Clicked() && act.OnSetTheme != nil {
									act.OnSetTheme(optCopy.id)
								}
							}
						})
					},
				)

				vcomp.HairlineH(t)

				vcomp.SettingsRow(
					"Advanced Workspace Mode",
					"Unlock Routing & DNS rules, Live Logs console, and sing-box JSON inspector",
					t,
					func() {
						state.ExpertVal = cfg.ExpertMode
						ui.Switch(&state.ExpertVal, "Advanced Mode")
						if state.ExpertVal != cfg.ExpertMode && act.OnToggleExpert != nil {
							act.OnToggleExpert(state.ExpertVal)
						}
					},
				)
			},
		)

		// 2. Inbound, System Proxy & Tray
		vcomp.SectionCard(
			"Proxy & Tray Behavior",
			"Configure local HTTP/SOCKS5 mixed inbound and OS proxy automation",
			t,
			nil,
			func() {
				vcomp.SettingsRow(
					"Mixed Inbound Port",
					"Single local port serving both HTTP and SOCKS5 clients (default 2080)",
					t,
					func() {
						ui.Row().Gap(8).Items(ui.Center).Children(func() {
							ui.TextField(&state.MixedPortText, "Mixed Port", "2080").Width(100)
							if ui.Button("Apply Port").Outline().Small().Clicked() {
								if port, err := strconv.Atoi(strings.TrimSpace(state.MixedPortText)); err == nil && port >= 1024 && port <= 65535 {
									next := cfg
									next.MixedPort = port
									state.SyncedPort = port
									if act.OnSaveSettings != nil {
										act.OnSaveSettings(next)
									}
								}
							}
						})
					},
				)

				vcomp.HairlineH(t)

				vcomp.SettingsRow(
					"Allow LAN Connections",
					"Bind mixed inbound to 0.0.0.0 so devices on your local network can share this proxy",
					t,
					func() {
						state.AllowLANVal = cfg.AllowLAN
						ui.Switch(&state.AllowLANVal, "Allow LAN")
						if state.AllowLANVal != cfg.AllowLAN && act.OnSaveSettings != nil {
							next := cfg
							next.AllowLAN = state.AllowLANVal
							act.OnSaveSettings(next)
						}
					},
				)

				vcomp.HairlineH(t)

				vcomp.SettingsRow(
					"Auto-Configure System Proxy",
					"Automatically apply OS system proxy on Connect and restore original proxy on Disconnect",
					t,
					func() {
						state.AutoProxyVal = cfg.AutoSetSystemProxy
						ui.Switch(&state.AutoProxyVal, "Auto Proxy")
						if state.AutoProxyVal != cfg.AutoSetSystemProxy && act.OnSaveSettings != nil {
							next := cfg
							next.AutoSetSystemProxy = state.AutoProxyVal
							act.OnSaveSettings(next)
						}
					},
				)

				vcomp.HairlineH(t)

				vcomp.SettingsRow(
					"Minimize to Tray on Close",
					"Keep isolated Core Daemon active in background with 0% idle GUI CPU when window closes",
					t,
					func() {
						state.MinToTrayVal = cfg.MinimizeToTrayOnClose
						ui.Switch(&state.MinToTrayVal, "Minimize to Tray")
						if state.MinToTrayVal != cfg.MinimizeToTrayOnClose && act.OnSaveSettings != nil {
							next := cfg
							next.MinimizeToTrayOnClose = state.MinToTrayVal
							act.OnSaveSettings(next)
						}
					},
				)
			},
		)

		// 3. Cross-Platform Unified Architecture Diagnostics
		vcomp.SectionCard(
			"Unified Cross-Platform Architecture",
			"Single Go codebase targeting Windows (primary), macOS, and Linux with strict GUI/Core isolation",
			t,
			func() {
				vcomp.StatusPill(fmt.Sprintf("%s / %s", runtime.GOOS, runtime.GOARCH), t.Info, t.InfoSoft, true)
			},
			func() {
				ipcDesc := "Unix Domain Socket (0600) + 256-bit Bearer Token"
				proxyDriver := "gsettings (GNOME / Linux)"
				switch runtime.GOOS {
				case "windows":
					ipcDesc = `Windows Named Pipe (\\.\pipe\vthrone-daemon) + 256-bit Bearer Token`
					proxyDriver = "WinINET Registry + InternetSetOptionW Live Refresh"
				case "darwin":
					ipcDesc = "Unix Domain Socket (0600) + 256-bit Bearer Token"
					proxyDriver = "macOS networksetup"
				}

				ui.Column().FillWidth().Gap(8).Children(func() {
					infoLine("IPC Transport", ipcDesc, t)
					infoLine("System Proxy Driver", proxyDriver, t)
					infoLine("Embedded Core", "sing-box (isolated `vthrone daemon` process)", t)
					infoLine("Storage Engine", "Pure-Go SQLite (modernc.org/sqlite, WAL mode, zero CGO)", t)
				})
			},
		)
	})
}

func infoLine(label, value string, t theme.Tokens) {
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(8).PadX(12).Radius(8).Background(t.BgSubtle).Children(func() {
		ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(t.TextSecondary)
		ui.Text(value).FontSize(12).Color(t.TextPrimary)
	})
}
