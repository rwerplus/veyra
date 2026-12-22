package dashboard

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"vthrone/internal/storage"
	"vthrone/internal/store"
	vcomp "vthrone/internal/ui/components"
	"vthrone/internal/ui/theme"
)

// Actions defines callbacks triggered from the Dashboard view.
type Actions struct {
	OnToggleConnect     func()
	OnToggleSystemProxy func(bool)
	OnToggleAllowLAN    func(bool)
	OnSelectProfile     func(int64)
	OnSelectRouting     func(int64)
	OnGoToProfiles      func()
	OnOpenCommand       func()
}

// State holds persistent Viva control state (chart state and bound switch backing fields).
type State struct {
	TrafficChart chart.AreaChartView
	SysProxyVal  bool
	AllowLANVal  bool
}

// View renders the main VThrone Dashboard page.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	st := snap.Status

	ui.Column().FillWidth().Gap(18).Children(func() {
		// 1. Hero Connection Card
		heroBg := t.BgHeroStart
		heroBorder := t.Border
		statusLabel := "Standby"
		statusFg := t.TextSecondary
		statusBg := t.BgSubtle
		if st.Running {
			heroBg = t.BgHeroActive
			heroBorder = t.Success.WithAlpha(0.45)
			statusLabel = "Connected"
			statusFg = t.Success
			statusBg = t.SuccessSoft
		}

		ui.Column().FillWidth().Gap(16).PadY(22).PadX(24).Radius(16).
			Background(heroBg).Border(1, heroBorder).Children(func() {
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(16).Children(func() {
				ui.Column().Gap(8).Grow(1).Children(func() {
					ui.Row().Gap(10).Items(ui.Center).Children(func() {
						vcomp.StatusPill(statusLabel, statusFg, statusBg, true)
						if st.ActiveProtocol != "" {
							vcomp.ProtocolBadge(st.ActiveProtocol, t)
						}
						if st.Running {
							vcomp.StatusPill("Uptime "+theme.FormatUptime(st.StartedAt), t.TextSecondary, t.BgSubtle, false)
						}
					})

					title := "Ready to Connect"
					subtitle := "Select a profile or import share links to start the isolated sing-box core."
					if st.ActiveName != "" {
						title = st.ActiveName
						subtitle = fmt.Sprintf("%s  •  Local Mixed Proxy 127.0.0.1:%d  •  Engine %s", st.ActiveAddress, st.MixedPort, st.CoreType)
					} else if len(snap.Profiles) > 0 {
						first := snap.Profiles[0]
						title = first.Name
						subtitle = fmt.Sprintf("Next up: %s (%s:%d)  •  Local Mixed Proxy 127.0.0.1:%d", strings.ToUpper(first.Protocol), first.Address, first.Port, st.MixedPort)
					}

					ui.Text(title).FontSize(22).Weight(gfx.WeightBold).Color(t.TextPrimary)
					ui.Text(subtitle).FontSize(12).Color(t.TextSecondary)
				})

				ui.Row().Gap(10).Items(ui.Center).Shrink(0).Children(func() {
					if st.Running {
						if ui.Button("Disconnect").Danger().Large().Clicked() && act.OnToggleConnect != nil {
							act.OnToggleConnect()
						}
					} else {
						if ui.Button("Connect").Primary().Large().Clicked() && act.OnToggleConnect != nil {
							act.OnToggleConnect()
						}
					}
				})
			})

			vcomp.HairlineH(t)

			// Quick Mode Switches Strip
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(16).Children(func() {
				ui.Row().Gap(20).Items(ui.Center).Children(func() {
					state.SysProxyVal = st.SystemProxy
					ui.Switch(&state.SysProxyVal, "System Proxy")
					if state.SysProxyVal != st.SystemProxy && act.OnToggleSystemProxy != nil {
						act.OnToggleSystemProxy(state.SysProxyVal)
					}

					state.AllowLANVal = st.AllowLAN
					ui.Switch(&state.AllowLANVal, "Allow LAN")
					if state.AllowLANVal != st.AllowLAN && act.OnToggleAllowLAN != nil {
						act.OnToggleAllowLAN(state.AllowLANVal)
					}
				})

				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					if st.RoutingName != "" {
						vcomp.StatusPill("Rule: "+st.RoutingName, t.AccentStrong, t.AccentSoft, false)
					}
					vcomp.IconButton("Quick Search", theme.IconSearch, true, t, func() {
						if act.OnOpenCommand != nil {
							act.OnOpenCommand()
						}
					})
				})
			})
		})

		// 2. Four KPI Telemetry Cards
		ui.Row().FillWidth().Gap(12).Children(func() {
			vcomp.StatCard(
				"DOWNLOAD",
				theme.FormatRate(st.DownloadRateBps),
				"Session "+theme.FormatBytes(st.DownloadBytes),
				t.ChartDownload,
				t,
			)
			vcomp.StatCard(
				"UPLOAD",
				theme.FormatRate(st.UploadRateBps),
				"Session "+theme.FormatBytes(st.UploadBytes),
				t.ChartUpload,
				t,
			)
			routingTitle := st.RoutingName
			if routingTitle == "" {
				routingTitle = "Default"
			}
			vcomp.StatCard(
				"ROUTING MODE",
				routingTitle,
				fmt.Sprintf("Mixed Port :%d", st.MixedPort),
				t.Accent,
				t,
			)
			vcomp.StatCard(
				"PROFILES & CONNS",
				fmt.Sprintf("%d Nodes", len(snap.Profiles)),
				fmt.Sprintf("%d active connections", st.ActiveConns),
				t.Success,
				t,
			)
		})

		// 3. Real-Time Throughput Chart (GPU-native Viva ui/chart)
		vcomp.SectionCard(
			"Live Throughput",
			"Real-time download & upload speed (KB/s) throttled at 1000ms in foreground, paused in tray",
			t,
			func() {
				ui.Row().Gap(10).Items(ui.Center).Children(func() {
					vcomp.StatusPill("DL "+theme.FormatRate(st.DownloadRateBps), t.ChartDownload, t.InfoSoft, true)
					vcomp.StatusPill("UL "+theme.FormatRate(st.UploadRateBps), t.ChartUpload, t.AccentSoft, true)
				})
			},
			func() {
				state.TrafficChart.Chart = components.AreaChart{
					Series: []components.ChartSeries{
						{Key: "download", Label: "Download (KB/s)", Color: t.ChartDownload},
						{Key: "upload", Label: "Upload (KB/s)", Color: t.ChartUpload},
					},
					Values: [][]float32{
						snap.DownloadSeries,
						snap.UploadSeries,
					},
					Curve:       components.ChartCurveMonotone,
					Fill:        components.ChartFillGradient,
					StrokeWidth: 2,
				}
				chart.View("Traffic Throughput", &state.TrafficChart).FillWidth().Height(190)
			},
		)

		// 4. Quick Routing Presets + Quick Node Switcher
		ui.Row().FillWidth().Gap(14).Children(func() {
			// Routing Presets column
			ui.Column().Grow(1).Children(func() {
				vcomp.SectionCard("Routing Presets", "Switch outbound rules with instant hot-reload", t, nil, func() {
					ui.Column().FillWidth().Gap(8).Children(func() {
						for _, rp := range snap.RoutingProfiles {
							rpCopy := rp
							isActive := rpCopy.ID == snap.Settings.ActiveRoutingID
							bg := t.BgSubtle
							border := t.Border
							if isActive {
								bg = t.AccentSoft
								border = t.Accent.WithAlpha(0.6)
							}
							row := ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).
								PadY(10).PadX(12).Radius(10).Background(bg).Border(1, border)
							vcomp.Interactive(row, "Preset "+rpCopy.Name, t, func() {
								if act.OnSelectRouting != nil {
									act.OnSelectRouting(rpCopy.ID)
								}
							}).Children(func() {
								ui.Column().Gap(2).Children(func() {
									ui.Text(rpCopy.Name).FontSize(13).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
									ui.Text("Default outbound: "+strings.ToUpper(rpCopy.FinalOutbound)).FontSize(11).Color(t.TextSecondary)
								})
								if isActive {
									vcomp.StatusPill("Active", t.AccentStrong, t.BgCard, true)
								}
							})
						}
					})
				})
			})

			// Quick Node Switcher column
			ui.Column().Grow(1).Children(func() {
				vcomp.SectionCard(
					"Quick Nodes",
					"Click any profile to connect immediately",
					t,
					func() {
						if ui.Button("Manage All").Ghost().Small().Clicked() && act.OnGoToProfiles != nil {
							act.OnGoToProfiles()
						}
					},
					func() {
						if len(snap.Profiles) == 0 {
							ui.Column().FillWidth().Items(ui.Center).Gap(8).PadY(20).PadX(12).Children(func() {
								ui.Text("No profiles imported yet").FontSize(13).Weight(gfx.WeightMedium).Color(t.TextSecondary)
								if ui.Button("Import Profiles").Outline().Clicked() && act.OnGoToProfiles != nil {
									act.OnGoToProfiles()
								}
							})
							return
						}
						limit := len(snap.Profiles)
						if limit > 4 {
							limit = 4
						}
						ui.Column().FillWidth().Gap(8).Children(func() {
							for i := 0; i < limit; i++ {
								p := snap.Profiles[i]
								renderQuickNodeRow(p, st.Running && st.ActiveProfileID == p.ID, t, act.OnSelectProfile)
							}
						})
					},
				)
			})
		})
	})
}

func renderQuickNodeRow(p storage.Profile, active bool, t theme.Tokens, onSelect func(int64)) {
	bg := t.BgSubtle
	border := t.Border
	if active {
		bg = t.SuccessSoft
		border = t.Success.WithAlpha(0.55)
	}
	row := ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).
		PadY(10).PadX(12).Radius(10).Background(bg).Border(1, border)
	vcomp.Interactive(row, "Quick Connect "+p.Name, t, func() {
		if onSelect != nil {
			onSelect(p.ID)
		}
	}).Children(func() {
		ui.Row().Gap(10).Items(ui.Center).Grow(1).Children(func() {
			vcomp.ProtocolBadge(p.Protocol, t)
			ui.Column().Gap(2).Children(func() {
				ui.Text(p.Name).FontSize(13).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
				ui.Text(fmt.Sprintf("%s:%d", p.Address, p.Port)).FontSize(11).Color(t.TextSecondary)
			})
		})
		if active {
			vcomp.StatusPill("Live", t.Success, t.BgCard, true)
		} else {
			vcomp.LatencyBadge(p.LatencyMs, t)
		}
	})
}
