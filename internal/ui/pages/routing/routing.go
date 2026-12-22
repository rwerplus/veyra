package routing

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"vthrone/internal/store"
	vcomp "vthrone/internal/ui/components"
	"vthrone/internal/ui/theme"
)

// Actions defines callbacks from the Routing page.
type Actions struct {
	OnSelectRouting func(int64)
}

// View renders the Routing & DNS rules workspace.
func View(snap store.Snapshot, t theme.Tokens, act Actions) {
	ui.Column().FillWidth().Gap(16).Children(func() {
		vcomp.SectionCard(
			"Routing & DNS Presets",
			"Select how VThrone routes traffic through sing-box. Changes hot-reload automatically when connected.",
			t,
			func() {
				vcomp.StatusPill(fmt.Sprintf("%d Presets", len(snap.RoutingProfiles)), t.AccentStrong, t.AccentSoft, false)
			},
			func() {
				ui.Grid(260).FillWidth().Gap(12).Children(func() {
					for _, rp := range snap.RoutingProfiles {
						rpCopy := rp
						ui.Key(fmt.Sprintf("rp-%d", rpCopy.ID))
						active := rpCopy.ID == snap.Settings.ActiveRoutingID
						bg := t.BgSubtle
						border := t.Border
						if active {
							bg = t.AccentSoft
							border = t.Accent.WithAlpha(0.65)
						}

						ui.Column().Gap(10).PadY(16).PadX(18).Radius(12).Background(bg).Border(1, border).Children(func() {
							ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
								ui.Text(rpCopy.Name).FontSize(15).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
								if active {
									vcomp.StatusPill("Active", t.AccentStrong, t.BgCard, true)
								}
							})

							ui.Text(presetDescription(rpCopy.Name, rpCopy.FinalOutbound)).FontSize(12).Color(t.TextSecondary)

							ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
								vcomp.StatusPill("Final: "+strings.ToUpper(rpCopy.FinalOutbound), t.TextSecondary, t.BgCard, false)
								if !active {
									if ui.Button("Activate").Primary().Small().Clicked() && act.OnSelectRouting != nil {
										act.OnSelectRouting(rpCopy.ID)
									}
								}
							})
						})
					}
				})
			},
		)

		vcomp.SectionCard(
			"Packet Routing Pipeline",
			"Deterministic rule evaluation order compiled directly into sing-box JSON",
			t,
			nil,
			func() {
				ui.Row().FillWidth().Gap(10).Children(func() {
					pipelineStep("1. Mixed Inbound", fmt.Sprintf("127.0.0.1:%d (HTTP + SOCKS5)", snap.Settings.MixedPort), t)
					pipelineStep("2. Protocol Sniff", "Inspect TLS SNI / HTTP Host", t)
					pipelineStep("3. Rule Engine", "Private IP → Custom Rules → Final", t)
					pipelineStep("4. Outbound", "Active Node / Direct / Block", t)
				})
			},
		)
	})
}

func pipelineStep(title, desc string, t theme.Tokens) {
	ui.Column().Grow(1).Gap(4).PadY(12).PadX(14).Radius(10).Background(t.BgSubtle).Border(1, t.Border).Children(func() {
		ui.Text(title).FontSize(12).Weight(gfx.WeightSemibold).Color(t.AccentStrong)
		ui.Text(desc).FontSize(11).Color(t.TextSecondary)
	})
}

func presetDescription(name, finalOutbound string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "bypass"):
		return "Private LAN & local domains go direct; external traffic routes through the active proxy node."
	case strings.Contains(lower, "global"):
		return "All external destinations route through the active proxy node; local loopback stays direct."
	case strings.Contains(lower, "direct"):
		return "Bypass proxy outbound for diagnostics while keeping local inbound active."
	default:
		return fmt.Sprintf("Custom routing profile with final outbound %q.", finalOutbound)
	}
}
