package theme

import (
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Style is independent of color accent and appearance (light/dark/system).
type Style string

const (
	StyleClassic Style = "classic"
	StyleGlass   Style = "glass"
	StyleModern  Style = "modern"
)

func NormalizeStyle(raw string) Style {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "glass", "frosted", "aurora":
		return StyleGlass
	case "modern", "soft", "mica":
		return StyleModern
	default:
		return StyleClassic
	}
}

func StyleLabel(style string) string {
	switch NormalizeStyle(style) {
	case StyleGlass:
		return "通透玻璃"
	case StyleModern:
		return "柔和现代"
	default:
		return "经典清晰"
	}
}

// NativeBackdrop selects a real material exposed by Viva v0.7.1. The host
// configures a WindowBackdrop callback at creation and receives
// OnBackdropChange on Windows. Never assume this request was activated.
func NativeBackdrop(material string, dark bool) app.BackdropStyle {
	kind := app.BackdropNone
	switch strings.ToLower(strings.TrimSpace(material)) {
	case "acrylic":
		kind = app.BackdropAcrylic
	case "mica":
		kind = app.BackdropMica
	case "mica-alt":
		kind = app.BackdropMicaAlt
	}
	return app.BackdropStyle{Kind: kind, Dark: dark}
}

func BackdropForStyle(style string, dark bool) app.BackdropStyle {
	switch NormalizeStyle(style) {
	case StyleGlass:
		return NativeBackdrop("acrylic", dark)
	case StyleModern:
		return NativeBackdrop("mica-alt", dark)
	default:
		return NativeBackdrop("", dark)
	}
}

// MaterialStatus reports the API feedback honestly. Windows can substitute a
// solid background even on successful activation; macOS/Linux don't emit
// OnBackdropChange. Those clients use polished opaque surfaces by default.
func MaterialStatus(style string, active bool) string {
	switch NormalizeStyle(style) {
	case StyleClassic:
		return "不透明"
	case StyleGlass:
		if active {
			return "Acrylic 系统材质已启用"
		}
		return "实色玻璃风格（透明效果不可用或已关闭）"
	case StyleModern:
		if active {
			return "Mica Alt 系统材质已启用"
		}
		return "柔和实色风格"
	}
	return "不透明"
}

// BlendOpaque interpolates the normalized display RGB channels used by Viva.
// Selected
// pills and table cells are opaque; contrast does not depend on wallpaper.
func BlendOpaque(a, b gfx.Color, amount float32) gfx.Color {
	if amount < 0 {
		amount = 0
	} else if amount > 1 {
		amount = 1
	}
	return gfx.Color{
		Red:   a.Red + (b.Red-a.Red)*amount,
		Green: a.Green + (b.Green-a.Green)*amount,
		Blue:  a.Blue + (b.Blue-a.Blue)*amount,
		Alpha: 1,
	}
}

func applyStyle(base ui.Theme, t Tokens, style Style, active, reduceMotion bool) (ui.Theme, Tokens) {
	t.Style, t.MaterialActive, t.ReduceMotion = style, active && style != StyleClassic, reduceMotion
	t.BgRoot = t.BgCanvas
	t.ShellBorder = t.Border
	t.EdgeHighlight = t.BorderSubtle
	t.NavSelected = t.AccentSoft
	t.NavSelectedBorder = t.Accent.WithAlpha(0.55)
	t.NavSelectedText = t.AccentStrong
	t.NavSelectedHover = BlendOpaque(t.BgSidebar, t.Accent, 0.18)
	t.NavSelectedPressed = BlendOpaque(t.BgSidebar, t.Accent, 0.25)
	t.NavHover, t.NavPressed = t.Hover, t.Pressed
	t.CardRadius, t.ControlRadius, t.NavRadius = 12, 8, 9
	t.SidebarRadius, t.SidebarInset, t.SidebarGap = 0, 0, 0
	t.NavPaddingX, t.NavPaddingY, t.NavIconSize = 12, 9, 16
	t.NavIndicator = true

	switch style {
	case StyleGlass:
		// Warm neutral glass with a bright edge, floating selected capsule,
		// a clearly separated navigation rail and denser opaque content.
		t.CardRadius, t.ControlRadius, t.NavRadius = 16, 12, 14
		t.SidebarRadius, t.SidebarInset, t.SidebarGap = 18, 9, 10
		t.NavPaddingX, t.NavPaddingY, t.NavIconSize = 12, 10, 17
		t.CardShadow, t.ControlShadow, t.SidebarShadow, t.SelectedShadow = gfx.ShadowXS, gfx.ShadowXS, gfx.ShadowMD, gfx.ShadowSM
		t.NavIndicator = false
		if t.IsDark {
			t.BgRoot = gfx.RGB(19, 24, 33)
			t.BgCanvas = gfx.RGB(23, 28, 37)
			t.BgSidebar = gfx.RGB(34, 40, 51)
			t.BgTopBar = gfx.RGB(34, 40, 51)
			t.BgTitlebar = t.BgTopBar
			t.BgStatusBar = gfx.RGB(21, 26, 35)
			t.BgCard = gfx.RGB(30, 36, 46)
			t.BgCardElevated = gfx.RGB(39, 46, 58)
			t.BgSubtle = gfx.RGB(41, 48, 59)
			t.BgInput = gfx.RGB(20, 25, 34)
			t.BgHeroStart = gfx.RGB(31, 38, 50)
			t.BgHeroActive = gfx.RGB(24, 47, 47)
			t.Border = gfx.RGB(61, 69, 83)
			t.BorderSubtle = gfx.RGB(47, 55, 67)
			t.BorderStrong = gfx.RGB(89, 101, 119)
			t.ShellBorder = gfx.RGBA(255, 255, 255, 0.30)
			t.EdgeHighlight = gfx.RGBA(104, 120, 142, 0.17)
			t.TextPrimary = gfx.RGB(244, 247, 252)
			t.TextSecondary = gfx.RGB(228, 235, 245)
			t.TextMuted = gfx.RGB(202, 215, 232)
			t.Hover = gfx.RGB(46, 55, 69)
			t.Pressed = gfx.RGB(57, 66, 81)
			t.NavSelected = BlendOpaque(gfx.RGB(55, 66, 82), t.Accent, 0.12)
			t.NavSelectedText = gfx.RGB(248, 251, 255)
			t.NavSelectedBorder = gfx.RGBA(255, 255, 255, 0.45)
			if t.MaterialActive {
				t.BgRoot = gfx.Color{}
				t.BgSidebar = t.BgSidebar.WithAlpha(0.93)
				t.BgTopBar = t.BgTopBar.WithAlpha(0.94)
				t.BgTitlebar = t.BgTopBar
				t.BgStatusBar = t.BgStatusBar.WithAlpha(0.94)
			}
		} else {
			t.BgRoot = gfx.RGB(229, 222, 211)
			t.BgCanvas = gfx.RGB(247, 245, 241)
			t.BgSidebar = gfx.RGB(249, 246, 240)
			t.BgTopBar = gfx.RGB(252, 249, 244)
			t.BgTitlebar = t.BgTopBar
			t.BgStatusBar = gfx.RGB(237, 232, 224)
			t.BgCard = gfx.RGB(255, 254, 251)
			t.BgCardElevated = gfx.RGB(255, 255, 255)
			t.BgSubtle = gfx.RGB(239, 235, 228)
			t.BgInput = gfx.RGB(255, 255, 253)
			t.BgHeroStart = gfx.RGB(253, 251, 246)
			t.BgHeroActive = gfx.RGB(233, 248, 240)
			t.Border = gfx.RGB(215, 210, 202)
			t.BorderSubtle = gfx.RGB(229, 224, 216)
			t.BorderStrong = gfx.RGB(190, 185, 178)
			t.ShellBorder = gfx.RGBA(255, 255, 255, 0.90)
			t.EdgeHighlight = gfx.RGBA(255, 255, 255, 0.64)
			t.TextPrimary = gfx.RGB(30, 38, 50)
			t.TextSecondary = gfx.RGB(60, 71, 87)
			t.TextMuted = gfx.RGB(73, 83, 97)
			t.Hover = gfx.RGB(235, 231, 224)
			t.Pressed = gfx.RGB(226, 220, 211)
			t.NavSelected = gfx.RGB(255, 255, 255)
			t.NavSelectedText = BlendOpaque(t.TextPrimary, t.Accent, 0.24)
			t.NavSelectedBorder = gfx.RGB(255, 255, 255)
			if t.MaterialActive {
				t.BgRoot = gfx.Color{}
				t.BgSidebar = t.BgSidebar.WithAlpha(0.88)
				t.BgTopBar = t.BgTopBar.WithAlpha(0.89)
				t.BgTitlebar = t.BgTopBar
				t.BgStatusBar = t.BgStatusBar.WithAlpha(0.91)
			}
		}
		t.NavHover, t.NavPressed = t.Hover, t.Pressed
		t.NavSelectedHover = BlendOpaque(t.NavSelected, t.Accent, 0.10)
		t.NavSelectedPressed = BlendOpaque(t.NavSelected, t.Accent, 0.16)
	case StyleModern:
		// Material-like softly rounded blocks with crisp stable separators.
		// No fake blur on unsupported systems; an optional native wallpaper
		// tint is visible only through an activated shell.
		t.CardRadius, t.ControlRadius, t.NavRadius = 14, 10, 12
		t.SidebarRadius, t.SidebarInset, t.SidebarGap = 14, 5, 8
		t.NavPaddingX, t.NavPaddingY, t.NavIconSize = 11, 9, 17
		t.CardShadow, t.ControlShadow, t.SidebarShadow, t.SelectedShadow = gfx.ShadowXS, gfx.ShadowNone, gfx.ShadowXS, gfx.ShadowXS
		t.NavIndicator = false
		if t.IsDark {
			t.BgRoot = gfx.RGB(18, 25, 37)
			t.BgCanvas = gfx.RGB(23, 31, 44)
			t.BgSidebar = gfx.RGB(28, 38, 53)
			t.BgTopBar = gfx.RGB(28, 38, 53)
			t.BgTitlebar = t.BgTopBar
			t.BgStatusBar = gfx.RGB(19, 27, 40)
			t.BgCard = gfx.RGB(32, 42, 58)
			t.BgCardElevated = gfx.RGB(40, 52, 69)
			t.BgSubtle = gfx.RGB(42, 55, 73)
			t.BgInput = gfx.RGB(21, 29, 42)
			t.BgHeroStart = gfx.RGB(33, 44, 61)
			t.BgHeroActive = gfx.RGB(22, 48, 48)
			t.Border = gfx.RGB(59, 73, 92)
			t.BorderSubtle = gfx.RGB(46, 59, 77)
			t.BorderStrong = gfx.RGB(84, 101, 125)
			t.TextPrimary = gfx.RGB(244, 248, 254)
			t.TextSecondary = gfx.RGB(214, 227, 243)
			t.TextMuted = gfx.RGB(189, 205, 226)
			t.Hover = gfx.RGB(43, 57, 77)
			t.Pressed = gfx.RGB(54, 70, 91)
			t.ShellBorder = gfx.RGB(57, 71, 90)
			t.EdgeHighlight = gfx.RGB(67, 83, 103)
		} else {
			t.BgRoot = gfx.RGB(225, 234, 244)
			t.BgCanvas = gfx.RGB(239, 245, 252)
			t.BgSidebar = gfx.RGB(229, 238, 249)
			t.BgTopBar = gfx.RGB(244, 249, 254)
			t.BgTitlebar = t.BgTopBar
			t.BgStatusBar = gfx.RGB(228, 238, 249)
			t.BgCard = gfx.RGB(251, 253, 255)
			t.BgCardElevated = gfx.RGB(255, 255, 255)
			t.BgSubtle = gfx.RGB(224, 234, 245)
			t.BgInput = gfx.RGB(255, 255, 255)
			t.BgHeroStart = gfx.RGB(244, 249, 255)
			t.BgHeroActive = gfx.RGB(234, 249, 242)
			t.Border = gfx.RGB(205, 218, 234)
			t.BorderSubtle = gfx.RGB(222, 233, 246)
			t.BorderStrong = gfx.RGB(184, 201, 222)
			t.TextPrimary = gfx.RGB(21, 36, 57)
			t.TextSecondary = gfx.RGB(57, 76, 99)
			t.TextMuted = gfx.RGB(70, 87, 107)
			t.Hover = gfx.RGB(222, 233, 247)
			t.Pressed = gfx.RGB(207, 221, 240)
			t.ShellBorder = gfx.RGB(206, 219, 236)
			t.EdgeHighlight = gfx.RGB(247, 251, 255)
		}
		t.NavSelected = BlendOpaque(t.BgCard, t.Accent, 0.14)
		t.NavSelectedBorder = BlendOpaque(t.Border, t.Accent, 0.27)
		t.NavSelectedText = t.TextPrimary
		t.NavSelectedHover = BlendOpaque(t.NavSelected, t.Accent, 0.10)
		t.NavSelectedPressed = BlendOpaque(t.NavSelected, t.Accent, 0.18)
		t.NavHover, t.NavPressed = t.Hover, t.Pressed
		if t.MaterialActive {
			t.BgRoot = gfx.Color{}
			t.BgSidebar = t.BgSidebar.WithAlpha(0.94)
			t.BgTopBar = t.BgTopBar.WithAlpha(0.95)
			t.BgTitlebar = t.BgTopBar
		}
	}

	// Keep the framework's built-in controls and popovers on the same
	// material-specific colors/radii, including opaque table/input fills.
	base.Background = t.BgCanvas
	base.Foreground = t.TextPrimary
	base.Card = t.BgCard
	base.CardForeground = t.TextPrimary
	base.CardElevated = t.BgCardElevated
	base.Popover = t.BgCardElevated
	base.PopoverForeground = t.TextPrimary
	base.Muted = t.BgSubtle
	base.MutedForeground = t.TextSecondary
	base.Border = t.Border
	base.Hover = t.Hover
	base.Input = t.BgInput
	base.Secondary = t.BgSubtle
	base.SecondaryForeground = t.TextPrimary
	base.Metrics.RadiusControl = t.ControlRadius
	base.Metrics.RadiusSurface = t.CardRadius
	return base, t
}

// HoverMotion is short and deterministic. Omitting motion entirely when
// ReduceMotion is set keeps hover/focus feedback but eliminates interpolation.
func (t Tokens) HoverMotion() gfx.Motion {
	if t.ReduceMotion {
		return gfx.Motion{}
	}
	d := 140 * time.Millisecond
	if t.Style == StyleGlass {
		d = 170 * time.Millisecond
	}
	if t.Style == StyleModern {
		d = 155 * time.Millisecond
	}
	return gfx.Motion{Duration: d, Easing: gfx.EaseOut}
}
func (t Tokens) SpringMotion() gfx.Motion {
	if t.ReduceMotion {
		return gfx.Motion{}
	}
	return gfx.SpringMotion(175*time.Millisecond, 0.12)
}
