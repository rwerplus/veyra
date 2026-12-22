package tools

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 实用工具 page.
type Actions struct {
	OnScanWARP      func()
	OnCheckServices func()
	OnRunAllChecks  func()
	OnSaveSettings  func(next storage.GlobalSettings)
}

// State holds persistent switch & input state for 实用工具.
type State struct {
	TLSFragSwitch bool
	TLSFragRange  string
	Loaded        bool
}

// View renders the Chinese 实用工具 page with real concurrent WARP endpoint scanner,
// AI/Streaming connectivity checks, DPI TLS fragment preset, and one-click diagnostics.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	if !state.Loaded {
		state.TLSFragRange = snap.Settings.TLSFragmentRange
		if state.TLSFragRange == "" {
			state.TLSFragRange = "10-30"
		}
		state.Loaded = true
	}

	// 1. One-click Comprehensive Health Check Banner
	vcomp.SectionCard(
		"一键综合网络体检",
		"并发执行 Cloudflare WARP 端点优选与 AI / 流媒体 / DNS 连通性探测，所有结果均来自真实网络握手。",
		t,
		func() {
			if vcomp.Button("立即开始综合体检").Clicked() && act.OnRunAllChecks != nil {
				act.OnRunAllChecks()
			}
		},
		nil,
	)

	// 2. WARP Endpoint Scanner + Streaming/AI Checker side-by-side
	ui.Row().FillWidth().Gap(14).Children(func() {
		// Left: WARP Endpoint Scanner
		ui.Column().Grow(1).Children(func() {
			vcomp.SectionCard(
				"WARP 端点优选",
				"并发探测 Cloudflare WARP Anycast 节点延迟并按实测 RTT 排序。",
				t,
				func() {
					if vcomp.Button("开始优选").Secondary().Small().Clicked() && act.OnScanWARP != nil {
						act.OnScanWARP()
					}
				},
				func() {
					if len(snap.WARPResults) == 0 {
						ui.Text("点击「开始优选」探测 8 个 Cloudflare 边缘端点延迟。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
						return
					}
					ui.Column().FillWidth().Gap(6).Children(func() {
						for _, item := range snap.WARPResults {
							ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(7).PadX(10).Radius(8).
								Background(t.BgCardElevated).Border(1, t.BorderSubtle).Children(func() {
								ui.Text(item.Endpoint).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextPrimary)
								if item.Reachable {
									vcomp.LatencyBadge(item.LatencyMs, t)
								} else {
									vcomp.StatusPill("不可达", t.Danger, t.DangerSoft, false)
								}
							})
						}
					})
				},
			)
		})

		// Right: Streaming & AI Service Check
		ui.Column().Grow(1).Children(func() {
			vcomp.SectionCard(
				"流媒体 / AI 连通性检测",
				"实测 ChatGPT、Gemini、Claude、Netflix、YouTube、GitHub 与 DoH 节点可达状态。",
				t,
				func() {
					if vcomp.Button("开始检测").Secondary().Small().Clicked() && act.OnCheckServices != nil {
						act.OnCheckServices()
					}
				},
				func() {
					if len(snap.ServiceResults) == 0 {
						ui.Text("点击「开始检测」发起真实 HTTPS 握手并检查各服务响应状态。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
						return
					}
					ui.Column().FillWidth().Gap(6).Children(func() {
						for _, svc := range snap.ServiceResults {
							ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(7).PadX(10).Radius(8).
								Background(t.BgCardElevated).Border(1, t.BorderSubtle).Children(func() {
								ui.Column().Gap(2).Children(func() {
									ui.Text(svc.Name).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
									ui.Text(svc.Category + " · " + svc.Detail).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Color(t.TextMuted)
								})
								switch svc.Status {
								case "ok":
									vcomp.StatusPill(fmt.Sprintf("%d ms", svc.LatencyMs), t.Success, t.SuccessSoft, true)
								case "blocked":
									vcomp.StatusPill("地区受限", t.Warning, t.WarningSoft, true)
								default:
									vcomp.StatusPill("连接失败", t.Danger, t.DangerSoft, true)
								}
							})
						}
					})
				},
			)
		})
	})

	// 3. DPI / TLS Fragment Preset
	vcomp.SectionCard(
		"DPI 抗封锁与 TLS 分片预设",
		"通过将 ClientHello 拆分为小分片降低深度包检测干扰，配置将持久化至本地数据库。",
		t,
		nil,
		func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				vcomp.SettingsRow(
					"启用 TLS ClientHello 分片",
					"适用于存在 SNI 阻断或限速的网络环境",
					t,
					func() {
						state.TLSFragSwitch = snap.Settings.TLSFragmentEnabled
						vcomp.Switch(&state.TLSFragSwitch, "启用 TLS 分片", t)
						if state.TLSFragSwitch != snap.Settings.TLSFragmentEnabled && act.OnSaveSettings != nil {
							next := snap.Settings
							next.TLSFragmentEnabled = state.TLSFragSwitch
							act.OnSaveSettings(next)
						}
					},
				)
				vcomp.HairlineH(t)
				vcomp.SettingsRow(
					"分片字节范围 (字节)",
					"建议保持在 10-30 字节区间以兼顾抗干扰与握手速度",
					t,
					func() {
						ui.Row().Gap(8).Items(ui.Center).Children(func() {
							ui.TextField(&state.TLSFragRange, "分片字节范围", "10-30").Width(120)
							if vcomp.Button("应用参数").Secondary().Small().Clicked() && act.OnSaveSettings != nil {
								next := snap.Settings
								next.TLSFragmentRange = state.TLSFragRange
								act.OnSaveSettings(next)
							}
						})
					},
				)
			})
		},
	)
}
