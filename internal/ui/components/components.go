package components

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/api"
	"veyra/internal/ui/theme"
)

// Interactive decorates a clickable Viva box with a deterministic hit ID,
// hover/pressed states, focus ring, smooth transitions, and immediate-mode click dispatch.
func Interactive(b ui.Box, label string, t theme.Tokens, onClick func()) ui.Box {
	return interactive(b, label, t, gfx.HitOptions{Role: gfx.RoleButton}, onClick)
}

func interactive(b ui.Box, label string, t theme.Tokens, options gfx.HitOptions, onClick func()) ui.Box {
	ui.Key(label)
	if !options.Disabled {
		options.Cursor = gfx.PointerCursorHand
	}
	box := b.HitWith(ui.ID(), label, options)
	if !reducedMotion(t) {
		box = box.TransitionWith(t.HoverMotion())
	}
	if !options.Disabled {
		box = box.Hover(ui.Look{}.Background(t.Hover)).Pressed(ui.Look{}.Background(t.Pressed)).
			Focus(ui.Look{}.Ring(2, t.Ring.WithAlpha(0.55)))
		if box.Clicked() && onClick != nil {
			onClick()
		}
	}
	return box
}

// Button preserves Viva's own control identity and adds the hand pointer.
func Button(label string) ui.Box {
	b := ui.Button(label)
	return b.HitWith(b.N().ID, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand})
}

// ModeChoice shows the current routing mode unambiguously and exposes the
// selection to native accessibility. The checked mode remains visible while
// a new mode is being applied; a failed change never selects it optimistically.
func ModeChoice(label string, selected, disabled bool, t theme.Tokens, onSelect func()) ui.Box {
	bg, border, fg := t.BgSubtle, t.BorderSubtle, t.TextSecondary
	if selected {
		bg, border, fg = t.AccentSoft, t.Accent.WithAlpha(0.7), t.AccentStrong
	}
	if disabled && !selected {
		fg = t.TextMuted
	}
	if selected && t.Style != theme.StyleClassic {
		bg, border, fg = t.NavSelected, t.NavSelectedBorder, t.NavSelectedText
	}
	b := ui.Row().Items(ui.Center).PadY(6).PadX(12).Radius(t.ControlRadius).Shrink(0).
		Background(bg).Border(1, border)
	if selected {
		b = b.Shadow(t.SelectedShadow)
	}
	b = interactive(b, label, t, gfx.HitOptions{Role: gfx.RoleRadio, Checked: selected, Disabled: disabled}, onSelect)
	if selected && !disabled && t.Style != theme.StyleClassic {
		b = b.Hover(ui.Look{}.Background(t.NavSelectedHover)).Pressed(ui.Look{}.Background(t.NavSelectedPressed))
	}
	// The checked state is supplied by the daemon readback, never by an
	// optimistic click. Its existing hit ID keeps the elastic transition.
	if !reducedMotion(t) && t.Style != theme.StyleClassic {
		pose := gfx.Pose{Scale: 1}
		if selected {
			pose.Scale = 1.02
			pose.Offset.Y = -0.5
		}
		b = b.Pose(pose, t.SpringMotion())
	}
	return b.Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(fg)
	})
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
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(fg)
	})
}

// TopTogglePill renders a prototype-style header toggle pill with track + sliding thumb.
func TopTogglePill(label string, active bool, danger bool, t theme.Tokens, onToggle func()) ui.Box {
	return TogglePill(label, active, danger, true, t, onToggle)
}

func TogglePill(label string, active, danger, enabled bool, t theme.Tokens, onToggle func()) ui.Box {
	activeColor := t.Accent
	activeBg := t.AccentSoft
	if danger {
		activeColor = t.Danger
		activeBg = t.DangerSoft
	}
	bg := t.BgCard
	border := t.Border
	fg := t.TextSecondary
	trackBg := t.BgSubtle
	if active {
		bg = activeBg
		border = activeColor.WithAlpha(0.5)
		fg = t.TextPrimary
		trackBg = activeColor
	}

	b := ui.Row().Items(ui.Center).Gap(7).PadY(5).PadX(10).Radius(t.ControlRadius).
		Background(bg).Border(1, border).Shadow(t.ControlShadow).Shrink(0)
	if !enabled {
		fg = t.TextMuted
	}
	return interactive(b, label, t, gfx.HitOptions{Role: gfx.RoleSwitch, Checked: active, Disabled: !enabled}, onToggle).Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightMedium).Color(fg)
		track := ui.Row().Size(24, 14).Radius(999).Pad(2).Items(ui.Center).Background(trackBg).Shrink(0)
		// Keep the thumb's layout identity fixed; animate only its rendered
		// offset. In reduced-motion mode position it directly.
		animated := !reducedMotion(t)
		if active && !animated {
			track = track.Justify(ui.End)
		} else {
			track = track.Justify(ui.Start)
		}
		track.Children(func() {
			thumbColor := t.TextMuted
			if active {
				thumbColor = gfx.RGB(255, 255, 255)
			}
			ui.Key("toggle-thumb")
			thumb := ui.Row().Size(10, 10).Radius(999).Background(thumbColor)
			if animated {
				offset := float32(0)
				if active {
					offset = 10
				}
				thumb.Pose(gfx.Pose{Offset: gfx.Point{X: offset}}, t.SpringMotion())
			}
		})
	})
}

func TUNSwitch(st api.RuntimeStatus, allowLAN, pending bool, t theme.Tokens, change func(bool)) {
	checked, preselect := st.TUNSelection()
	label := "TUN"
	if preselect {
		label = "预选 TUN"
	}
	enabled := !pending && !st.CoreExternal && (preselect || st.Running) && (checked || !allowLAN)
	TogglePill(label, checked, false, enabled, t, func() {
		if change != nil {
			change(!checked)
		}
	})
}

// Switch reports changes immediately rather than depending on an end-of-frame
// bound value. It also exposes the same accessibility state and cursor as the top bar.
func Switch(value *bool, label string, t theme.Tokens) bool {
	changed := false
	TogglePill(label, *value, false, true, t, func() { *value = !*value; changed = true })
	return changed
}

// ProtocolBadge renders a high-contrast uppercase protocol tag (VLESS, HY2, TUIC, etc.).
func ProtocolBadge(proto string, t theme.Tokens) ui.Box {
	fg, bg := t.ProtocolStyle(proto)
	return ui.Row().Items(ui.Center).PadY(3).PadX(8).Radius(6).Background(bg).Shrink(0).Children(func() {
		ui.Text(strings.ToUpper(proto)).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Weight(gfx.WeightBold).Color(fg)
	})
}

// LatencyBadge renders a color-coded Chinese latency tag (<120ms green, <260ms amber, else red/muted).
func LatencyBadge(ms int, t theme.Tokens) ui.Box {
	label, fg, bg := t.LatencyColor(ms)
	return ui.Row().Items(ui.Center).PadY(3).PadX(8).Radius(6).Background(bg).Shrink(0).Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(fg)
	})
}

// ActionBadge renders a routing outbound badge (代理 / 直连 / 拦截).
func ActionBadge(action string, t theme.Tokens) ui.Box {
	label, fg, bg := t.ActionStyle(action)
	return ui.Row().Items(ui.Center).PadY(3).PadX(8).Radius(6).Background(bg).Shrink(0).Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(fg)
	})
}

// StatCard renders a clean KPI telemetry card.
func StatCard(title, value, subtitle string, accent gfx.Color, t theme.Tokens) ui.Box {
	return CardSurface(ui.Column().Grow(1).Gap(6).PadY(14).PadX(16), t).Children(func() {
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
			ui.Text(title).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightMedium).Color(t.TextSecondary)
			ui.Row().Size(8, 8).Radius(999).Background(accent)
		})
		// Plain numeric counters can animate safely. Already formatted strings
		// (bytes, durations, labels) keep their exact source representation.
		if number, err := strconv.ParseInt(value, 10, 64); err == nil && number >= 0 && strconv.FormatInt(number, 10) == value {
			AnimatedMetric("stat-"+title, number, t, nil).FontSize(ui.PageTheme().Metrics.ScaledText(20)).Weight(gfx.WeightBold).Color(t.TextPrimary)
		} else {
			ui.Text(value).FontSize(ui.PageTheme().Metrics.ScaledText(20)).Weight(gfx.WeightBold).Color(t.TextPrimary)
		}
		ui.Text(subtitle).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
	})
}

// SectionCard wraps a titled content block with consistent Veyra card framing.
func SectionCard(title, subtitle string, t theme.Tokens, headerRight func(), body func()) ui.Box {
	return CardSurface(ui.Column().FillWidth().Gap(14).PadY(16).PadX(18), t).Children(func() {
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(12).Children(func() {
			ui.Column().Gap(2).Grow(1).Children(func() {
				ui.Text(title).FontSize(ui.PageTheme().Metrics.ScaledText(14)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
				if subtitle != "" {
					ui.Text(subtitle).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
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
	return ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(16).PadY(9).Children(func() {
		ui.Column().Gap(2).Grow(1).Children(func() {
			ui.Text(title).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightMedium).Color(t.TextPrimary)
			if description != "" {
				ui.Text(description).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
			}
		})
		if control != nil {
			control()
		}
	})
}

// NavButton renders a sidebar navigation entry with active accent indicator and optional badge count.
func NavButton(label string, icon gfx.Icon, active, collapsed bool, badgeCount int, t theme.Tokens, onClick func()) ui.Box {
	bg := gfx.Color{}
	border := gfx.Color{}
	fg := t.TextSecondary
	weight := gfx.WeightMedium
	if active {
		bg = t.NavSelected
		border = t.NavSelectedBorder
		fg = t.NavSelectedText
		weight = gfx.WeightSemibold
	}

	b := ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Gap(8).Radius(t.NavRadius).Background(bg)
	if t.Style != theme.StyleClassic {
		b = b.Border(1, border)
		if active {
			b = b.Shadow(t.SelectedShadow)
		}
	}
	if collapsed {
		b = b.Justify(ui.Center).PadY(t.NavPaddingY).PadX(8)
	} else {
		b = b.PadY(t.NavPaddingY).PadX(t.NavPaddingX)
	}
	b = interactive(b, label, t, gfx.HitOptions{Role: gfx.RoleButton, Selected: active}, onClick)
	if active {
		b = b.Hover(ui.Look{}.Background(t.NavSelectedHover)).Pressed(ui.Look{}.Background(t.NavSelectedPressed))
	} else {
		b = b.Hover(ui.Look{}.Background(t.NavHover)).Pressed(ui.Look{}.Background(t.NavPressed))
	}
	if collapsed {
		b = b.Tooltip(label)
	}
	state := b.State()
	return b.Children(func() {
		ui.Row().Items(ui.Center).Gap(10).Children(func() {
			if t.NavIndicator && !collapsed {
				indicator := gfx.Color{}
				if active {
					indicator = t.Accent
				}
				// Preserve icon/text alignment across selection changes.
				ui.Row().Size(3, 16).Radius(999).Background(indicator).Shrink(0)
			}
			iconColor := fg
			if active && t.Style != theme.StyleClassic {
				iconColor = t.AccentStrong
			}
			ui.Key("nav-icon")
			glyph := ui.Icon(icon).Size(t.NavIconSize, t.NavIconSize).Color(iconColor).Shrink(0)
			// Move/scale only the decorative icon; the hit target and
			// text layout stay stable when the pointer enters/leaves.
			if !reducedMotion(t) {
				glyph.Pose(navIconPose(state.Hovered, state.Pressed, active, collapsed, t.Style), t.SpringMotion())
			}
			if !collapsed {
				ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(weight).Color(fg)
			}
		})
		if !collapsed && badgeCount > 0 {
			ui.Row().PadY(2).PadX(7).Radius(999).Background(t.BgSubtle).Shrink(0).Children(func() {
				ui.Text(fmt.Sprintf("%d", badgeCount)).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
			})
		}
	})
}

// IconButton renders a compact square/pill button with a vector icon and optional label.
func IconButton(label string, icon gfx.Icon, showLabel bool, t theme.Tokens, onClick func()) ui.Box {
	b := ui.Row().Items(ui.Center).Gap(6).PadY(6).PadX(9).Radius(t.ControlRadius).
		Background(t.BgSubtle).Border(1, t.Border).Shadow(t.ControlShadow).Shrink(0)
	return Interactive(b, label, t, onClick).Children(func() {
		ui.Icon(icon).Size(14, 14).Color(t.TextSecondary).Shrink(0)
		if showLabel {
			ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightMedium).Color(t.TextPrimary)
		}
	})
}

// EmptyState renders a centered placeholder card when no records exist yet.
func EmptyState(title, desc string, t theme.Tokens, action func()) ui.Box {
	return CardSurface(ui.Column().FillWidth().Items(ui.Center).Gap(8).PadY(15).PadX(24), t).Children(func() {
		ui.Row().Size(42, 42).Radius(12).Center().
			Background(t.AccentSoft).Children(func() {
			ui.Icon(theme.IconProfiles).Size(20, 20).Color(t.AccentStrong)
		})
		ui.Text(title).FontSize(ui.PageTheme().Metrics.ScaledText(15)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
		ui.Text(desc).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
		if action != nil {
			ui.Row().PadY(6).Children(action)
		}
	})
}
