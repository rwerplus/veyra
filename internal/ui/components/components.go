package components

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"vthrone/internal/ui/theme"
)

// Interactive decorates a clickable Viva box with a deterministic hit ID,
// hover/pressed states, focus ring, smooth transitions, and immediate-mode click dispatch.
func Interactive(b ui.Box, label string, t theme.Tokens, onClick func()) ui.Box {
	ui.Key(label)
	box := b.
		Hit(ui.ID(), label).
		Transition().
		Hover(ui.Look{}.Background(t.Hover)).
		Pressed(ui.Look{}.Background(t.Pressed)).
		Focus(ui.Look{}.Ring(2, t.Ring.WithAlpha(0.55)))
	if box.Clicked() && onClick != nil {
		onClick()
	}
	return box
}

// HairlineH draws a crisp 1px horizontal divider.
func HairlineH(t theme.Tokens) ui.Box {
	return ui.Row().FillWidth().Height(1).Background(t.Border).Shrink(0)
}

// HairlineV draws a crisp 1px vertical divider.
func HairlineV(t theme.Tokens) ui.Box {
	return ui.Column().Width(1).FillHeight().Background(t.Border).Shrink(0)
}

// StatusPill renders a compact semantic pill with an optional leading dot.
func StatusPill(label string, fg, bg gfx.Color, showDot bool) ui.Box {
	return ui.Row().Gap(6).Items(ui.Center).PadY(4).PadX(10).Radius(999).Background(bg).Shrink(0).Children(func() {
		if showDot {
			ui.Row().Size(6, 6).Radius(999).Background(fg)
		}
		ui.Text(label).FontSize(11).Weight(gfx.WeightSemibold).Color(fg)
	})
}

// ProtocolBadge renders a high-contrast uppercase protocol tag (VLESS, HY2, TUIC, etc.).
func ProtocolBadge(proto string, t theme.Tokens) ui.Box {
	fg, bg := t.ProtocolStyle(proto)
	return ui.Row().Items(ui.Center).PadY(3).PadX(8).Radius(6).Background(bg).Shrink(0).Children(func() {
		ui.Text(strings.ToUpper(proto)).FontSize(10).Weight(gfx.WeightBold).Color(fg)
	})
}

// LatencyBadge renders a color-coded latency tag (<120ms green, <260ms amber, else red/muted).
func LatencyBadge(ms int, t theme.Tokens) ui.Box {
	label, fg, bg := t.LatencyColor(ms)
	return ui.Row().Items(ui.Center).PadY(3).PadX(8).Radius(6).Background(bg).Shrink(0).Children(func() {
		ui.Text(label).FontSize(11).Weight(gfx.WeightSemibold).Color(fg)
	})
}

// StatCard renders a clean KPI telemetry card for the Dashboard.
func StatCard(title, value, subtitle string, accent gfx.Color, t theme.Tokens) ui.Box {
	return ui.Column().Grow(1).Gap(6).PadY(14).PadX(16).Radius(12).
		Background(t.BgCard).Border(1, t.Border).Children(func() {
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
			ui.Text(title).FontSize(11).Weight(gfx.WeightMedium).Color(t.TextSecondary)
			ui.Row().Size(8, 8).Radius(999).Background(accent)
		})
		ui.Text(value).FontSize(20).Weight(gfx.WeightBold).Color(t.TextPrimary)
		ui.Text(subtitle).FontSize(11).Color(t.TextMuted)
	})
}

// SectionCard wraps a titled content block with consistent VThrone card framing.
func SectionCard(title, subtitle string, t theme.Tokens, headerRight func(), body func()) ui.Box {
	return ui.Column().FillWidth().Gap(14).PadY(18).PadX(20).Radius(14).
		Background(t.BgCard).Border(1, t.Border).Children(func() {
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(12).Children(func() {
			ui.Column().Gap(3).Grow(1).Children(func() {
				ui.Text(title).FontSize(14).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
				if subtitle != "" {
					ui.Text(subtitle).FontSize(12).Color(t.TextSecondary)
				}
			})
			if headerRight != nil {
				headerRight()
			}
		})
		if body != nil {
			body()
		}
	})
}

// SettingsRow renders a two-column preference row with title, description, and trailing control.
func SettingsRow(title, description string, t theme.Tokens, control func()) ui.Box {
	return ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(16).PadY(10).Children(func() {
		ui.Column().Gap(2).Grow(1).Children(func() {
			ui.Text(title).FontSize(13).Weight(gfx.WeightMedium).Color(t.TextPrimary)
			if description != "" {
				ui.Text(description).FontSize(12).Color(t.TextSecondary)
			}
		})
		if control != nil {
			control()
		}
	})
}

// NavButton renders a sidebar navigation entry with active accent indicator and collapsed icon mode.
func NavButton(label string, icon gfx.Icon, active, collapsed bool, t theme.Tokens, onClick func()) ui.Box {
	bg := gfx.Color{}
	fg := t.TextSecondary
	weight := gfx.WeightMedium
	if active {
		bg = t.AccentSoft
		fg = t.AccentStrong
		weight = gfx.WeightSemibold
	}

	b := ui.Row().FillWidth().Items(ui.Center).Gap(10).Radius(9).Background(bg)
	if collapsed {
		b = b.Justify(ui.Center).PadY(10).PadX(8)
	} else {
		b = b.PadY(9).PadX(12)
	}

	return Interactive(b, label, t, onClick).Children(func() {
		if active && !collapsed {
			ui.Row().Size(3, 16).Radius(999).Background(t.Accent).Shrink(0)
		}
		ui.Icon(icon).Size(17, 17).Color(fg).Shrink(0)
		if !collapsed {
			ui.Text(label).FontSize(13).Weight(weight).Color(fg)
		}
	})
}

// IconButton renders a compact square/pill button with a vector icon and optional label.
func IconButton(label string, icon gfx.Icon, showLabel bool, t theme.Tokens, onClick func()) ui.Box {
	b := ui.Row().Items(ui.Center).Gap(6).PadY(7).PadX(10).Radius(8).
		Background(t.BgSubtle).Border(1, t.Border).Shrink(0)
	return Interactive(b, label, t, onClick).Children(func() {
		ui.Icon(icon).Size(15, 15).Color(t.TextSecondary).Shrink(0)
		if showLabel {
			ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(t.TextPrimary)
		}
	})
}

// EmptyState renders a centered placeholder card when no records exist yet.
func EmptyState(title, desc string, t theme.Tokens, action func()) ui.Box {
	return ui.Column().FillWidth().Items(ui.Center).Gap(10).PadY(36).PadX(24).Radius(14).
		Background(t.BgCard).Border(1, t.Border).Children(func() {
		ui.Row().Size(44, 44).Radius(12).Center().
			Background(t.AccentSoft).Children(func() {
			ui.Icon(theme.IconProfiles).Size(20, 20).Color(t.AccentStrong)
		})
		ui.Text(title).FontSize(15).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
		ui.Text(desc).FontSize(12).Color(t.TextSecondary)
		if action != nil {
			ui.Row().PadY(6).Children(action)
		}
	})
}
