package tools

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 实用工具 page.
type Actions struct {
	OnScanWARP      func()
	OnCheckServices func()
	OnRunAllChecks  func()
}

// State holds persistent switch & input state for 实用工具.
type State struct{}

// View renders the Chinese 实用工具 page with real concurrent WARP endpoint scanner,
// AI/Streaming connectivity checks, DPI TLS fragment preset, and one-click diagnostics.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {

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

}
