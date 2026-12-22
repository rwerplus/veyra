package theme

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Mode represents the user-selected appearance mode.
type Mode string

const (
	ModeDark   Mode = "dark"
	ModeLight  Mode = "light"
	ModeSystem Mode = "system"
)

// AccentPreset defines one of the 6 selectable Veyra theme accent colors.
type AccentPreset struct {
	ID         string
	Name       string
	Hex        string
	Color      gfx.Color
	LightColor gfx.Color
	Strong     gfx.Color
	OnAccent   gfx.Color
}

// AccentPresets lists all 6 preset accent themes from the prototype.
var AccentPresets = []AccentPreset{
	{
		ID:         "cyan",
		Name:       "赛博青",
		Hex:        "#22D3EE",
		Color:      gfx.RGB(34, 211, 238),
		LightColor: gfx.RGB(8, 145, 178),
		Strong:     gfx.RGB(103, 232, 249),
		OnAccent:   gfx.RGB(11, 15, 22),
	},
	{
		ID:         "emerald",
		Name:       "翡翠绿",
		Hex:        "#10B981",
		Color:      gfx.RGB(16, 185, 129),
		LightColor: gfx.RGB(5, 150, 105),
		Strong:     gfx.RGB(52, 211, 153),
		OnAccent:   gfx.RGB(11, 15, 22),
	},
	{
		ID:         "violet",
		Name:       "极光紫",
		Hex:        "#8B5CF6",
		Color:      gfx.RGB(139, 92, 246),
		LightColor: gfx.RGB(124, 58, 237),
		Strong:     gfx.RGB(167, 139, 250),
		OnAccent:   gfx.RGB(255, 255, 255),
	},
	{
		ID:         "amber",
		Name:       "琥珀橙",
		Hex:        "#F59E0B",
		Color:      gfx.RGB(245, 158, 11),
		LightColor: gfx.RGB(217, 119, 6),
		Strong:     gfx.RGB(251, 191, 36),
		OnAccent:   gfx.RGB(18, 18, 22),
	},
	{
		ID:         "rose",
		Name:       "珊瑚红",
		Hex:        "#F43F5E",
		Color:      gfx.RGB(244, 63, 94),
		LightColor: gfx.RGB(225, 29, 72),
		Strong:     gfx.RGB(251, 113, 133),
		OnAccent:   gfx.RGB(255, 255, 255),
	},
	{
		ID:         "blue",
		Name:       "深海蓝",
		Hex:        "#3B82F6",
		Color:      gfx.RGB(59, 130, 246),
		LightColor: gfx.RGB(37, 99, 235),
		Strong:     gfx.RGB(96, 165, 250),
		OnAccent:   gfx.RGB(255, 255, 255),
	},
}

// FindAccent returns the matching AccentPreset or defaults to Cyan.
func FindAccent(id string) AccentPreset {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, p := range AccentPresets {
		if p.ID == key || strings.EqualFold(p.Hex, key) {
			return p
		}
	}
	return AccentPresets[0]
}

// NextAccentID cycles to the next accent preset ID.
func NextAccentID(current string) string {
	key := strings.ToLower(strings.TrimSpace(current))
	for i, p := range AccentPresets {
		if p.ID == key {
			return AccentPresets[(i+1)%len(AccentPresets)].ID
		}
	}
	return AccentPresets[1].ID
}

// Tokens defines the unified Veyra design system across Windows, macOS, and Linux.
type Tokens struct {
	IsDark         bool
	AccentID       string
	Style          Style
	MaterialActive bool
	ReduceMotion   bool

	// Window material is intentionally limited to the shell/navigation chrome.
	// BgCanvas and data surfaces stay opaque for readability.
	BgRoot             gfx.Color
	ShellBorder        gfx.Color
	EdgeHighlight      gfx.Color
	NavSelected        gfx.Color
	NavSelectedBorder  gfx.Color
	NavSelectedText    gfx.Color
	NavSelectedHover   gfx.Color
	NavSelectedPressed gfx.Color
	NavHover           gfx.Color
	NavPressed         gfx.Color
	CardRadius         float32
	ControlRadius      float32
	NavRadius          float32
	SidebarRadius      float32
	SidebarInset       float32
	SidebarGap         float32
	NavPaddingX        float32
	NavPaddingY        float32
	NavIconSize        float32
	CardShadow         gfx.ShadowLevel
	ControlShadow      gfx.ShadowLevel
	SidebarShadow      gfx.ShadowLevel
	SelectedShadow     gfx.ShadowLevel
	NavIndicator       bool

	// Surfaces
	BgCanvas       gfx.Color // App window backdrop (#0E1015)
	BgTitlebar     gfx.Color // Custom frameless titlebar (#12151C)
	BgSidebar      gfx.Color // Left navigation rail (#101319)
	BgTopBar       gfx.Color // Persistent top action bar (#12151C)
	BgStatusBar    gfx.Color // Bottom micro bar (#0C0E14)
	BgCard         gfx.Color // Primary card surface (#14171F)
	BgCardElevated gfx.Color // Elevated/hovered card surface (#171B24)
	BgSubtle       gfx.Color // Muted pill / badge / input inset surface
	BgInput        gfx.Color // Dark inset input (#0B0D12)
	BgHeroStart    gfx.Color // Hero connection banner idle surface
	BgHeroActive   gfx.Color // Hero connection banner active tint

	// Borders
	Border       gfx.Color
	BorderSubtle gfx.Color
	BorderStrong gfx.Color

	// Text
	TextPrimary   gfx.Color
	TextSecondary gfx.Color
	TextMuted     gfx.Color
	TextOnAccent  gfx.Color

	// Brand & semantic colors
	Accent       gfx.Color
	AccentSoft   gfx.Color
	AccentStrong gfx.Color
	Success      gfx.Color
	SuccessSoft  gfx.Color
	Warning      gfx.Color
	WarningSoft  gfx.Color
	Danger       gfx.Color
	DangerSoft   gfx.Color
	Info         gfx.Color
	InfoSoft     gfx.Color
	Violet       gfx.Color
	VioletSoft   gfx.Color

	// Chart palette
	ChartDownload gfx.Color
	ChartUpload   gfx.Color

	// Interactive states
	Hover   gfx.Color
	Pressed gfx.Color
	Ring    gfx.Color
}

// Resolve builds both the Viva ui.Theme and extended Veyra design tokens.
func Resolve(mode, accentID string, systemDark bool) (ui.Theme, Tokens) {
	return ResolveStyled(mode, accentID, string(StyleClassic), systemDark, false, false)
}

// ResolveStyled changes depth, chrome, corners, interaction treatments and
// motion independently of the selected dark/light mode and accent color.
func ResolveStyled(mode, accentID, style string, systemDark, materialActive, reduceMotion bool) (ui.Theme, Tokens) {
	isDark := true
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		isDark = false
	case "system":
		isDark = systemDark
	}
	preset := FindAccent(accentID)
	var base ui.Theme
	var tokens Tokens
	if isDark {
		base, tokens = buildDark(preset)
	} else {
		base, tokens = buildLight(preset)
	}
	return applyStyle(base, tokens, NormalizeStyle(style), materialActive, reduceMotion)
}

func buildDark(preset AccentPreset) (ui.Theme, Tokens) {
	tok := Tokens{
		IsDark:   true,
		AccentID: preset.ID,

		BgCanvas:       gfx.RGB(14, 16, 21), // #0E1015 prototype canvas
		BgTitlebar:     gfx.RGB(18, 21, 28), // #12151C custom titlebar
		BgSidebar:      gfx.RGB(16, 19, 25), // #101319 navigation rail
		BgTopBar:       gfx.RGB(18, 21, 28), // #12151C top strip
		BgStatusBar:    gfx.RGB(12, 14, 19), // #0C0E13 bottom strip
		BgCard:         gfx.RGB(20, 23, 31), // #14171F panel card
		BgCardElevated: gfx.RGB(23, 27, 36), // #171B24 elevated card
		BgSubtle:       gfx.RGB(26, 30, 40), // #1A1E28 inset pill/chip
		BgInput:        gfx.RGB(11, 13, 18), // #0B0D12 inset input
		BgHeroStart:    gfx.RGB(20, 24, 34), // idle hero surface
		BgHeroActive:   gfx.RGB(16, 33, 34), // connected subtle cyan/emerald wash

		Border:       gfx.RGB(36, 42, 56), // #242A38 1px crisp hairline
		BorderSubtle: gfx.RGB(28, 33, 44), // #1C212C inner divider
		BorderStrong: gfx.RGB(52, 60, 78), // #343C4E active hairline

		TextPrimary:   gfx.RGB(241, 245, 249), // #F1F5F9
		TextSecondary: gfx.RGB(156, 168, 188), // #9CA8BC
		TextMuted:     gfx.RGB(102, 113, 134), // #667186
		TextOnAccent:  preset.OnAccent,

		Accent:       preset.Color,
		AccentSoft:   preset.Color.WithAlpha(0.15),
		AccentStrong: preset.Strong,
		Success:      gfx.RGB(16, 185, 129), // #10B981
		SuccessSoft:  gfx.RGBA(16, 185, 129, 0.16),
		Warning:      gfx.RGB(245, 158, 11), // #F59E0B
		WarningSoft:  gfx.RGBA(245, 158, 11, 0.16),
		Danger:       gfx.RGB(244, 63, 94), // #F43F5E
		DangerSoft:   gfx.RGBA(244, 63, 94, 0.16),
		Info:         gfx.RGB(56, 189, 248), // #38BDF8
		InfoSoft:     gfx.RGBA(56, 189, 248, 0.16),
		Violet:       gfx.RGB(167, 139, 250), // #A78BFA
		VioletSoft:   gfx.RGBA(167, 139, 250, 0.16),

		ChartDownload: preset.Color,
		ChartUpload:   gfx.RGB(167, 139, 250), // violet-400

		Hover:   gfx.RGB(29, 34, 46),
		Pressed: gfx.RGB(38, 44, 59),
		Ring:    preset.Color,
	}

	baseTheme := ui.DarkTheme()
	baseTheme.Background = tok.BgCanvas
	baseTheme.Foreground = tok.TextPrimary
	baseTheme.Card = tok.BgCard
	baseTheme.CardForeground = tok.TextPrimary
	baseTheme.CardElevated = tok.BgCardElevated
	baseTheme.Popover = tok.BgCardElevated
	baseTheme.PopoverForeground = tok.TextPrimary
	baseTheme.Muted = tok.BgSubtle
	baseTheme.MutedForeground = tok.TextSecondary
	baseTheme.Border = tok.Border
	baseTheme.Hover = tok.Hover
	baseTheme.Input = tok.BgInput
	baseTheme.Primary = tok.Accent
	baseTheme.PrimaryForeground = tok.TextOnAccent
	baseTheme.Secondary = tok.BgSubtle
	baseTheme.SecondaryForeground = tok.TextPrimary
	baseTheme.Accent = tok.AccentSoft
	baseTheme.AccentForeground = tok.AccentStrong
	baseTheme.Ring = tok.Ring
	baseTheme.Success = tok.Success
	baseTheme.Warning = tok.Warning
	baseTheme.Danger = tok.Danger
	baseTheme.DangerForeground = gfx.RGB(255, 255, 255)
	baseTheme.Info = tok.Info
	baseTheme.Chart = [5]gfx.Color{
		tok.ChartDownload,
		tok.ChartUpload,
		tok.Success,
		tok.Warning,
		tok.Danger,
	}
	baseTheme.Metrics.RadiusControl = 8
	baseTheme.Metrics.RadiusSurface = 12
	baseTheme.TooltipDelay = 300 * time.Millisecond
	return baseTheme, tok
}

func buildLight(preset AccentPreset) (ui.Theme, Tokens) {
	tok := Tokens{
		IsDark:   false,
		AccentID: preset.ID,

		BgCanvas:       gfx.RGB(245, 247, 250), // #F5F7FA
		BgTitlebar:     gfx.RGB(255, 255, 255),
		BgSidebar:      gfx.RGB(255, 255, 255),
		BgTopBar:       gfx.RGB(255, 255, 255),
		BgStatusBar:    gfx.RGB(240, 243, 248),
		BgCard:         gfx.RGB(255, 255, 255),
		BgCardElevated: gfx.RGB(249, 250, 252),
		BgSubtle:       gfx.RGB(241, 244, 249),
		BgInput:        gfx.RGB(255, 255, 255),
		BgHeroStart:    gfx.RGB(248, 250, 255),
		BgHeroActive:   gfx.RGB(236, 253, 245),

		Border:       gfx.RGB(226, 232, 240),
		BorderSubtle: gfx.RGB(238, 242, 247),
		BorderStrong: gfx.RGB(203, 213, 225),

		TextPrimary:   gfx.RGB(15, 23, 42),
		TextSecondary: gfx.RGB(71, 85, 105),
		TextMuted:     gfx.RGB(148, 163, 184),
		TextOnAccent:  gfx.RGB(255, 255, 255),

		Accent:       preset.LightColor,
		AccentSoft:   preset.LightColor.WithAlpha(0.11),
		AccentStrong: preset.LightColor,
		Success:      gfx.RGB(5, 150, 105),
		SuccessSoft:  gfx.RGBA(5, 150, 105, 0.12),
		Warning:      gfx.RGB(217, 119, 6),
		WarningSoft:  gfx.RGBA(217, 119, 6, 0.12),
		Danger:       gfx.RGB(225, 29, 72),
		DangerSoft:   gfx.RGBA(225, 29, 72, 0.12),
		Info:         gfx.RGB(2, 132, 199),
		InfoSoft:     gfx.RGBA(2, 132, 199, 0.12),
		Violet:       gfx.RGB(124, 58, 237),
		VioletSoft:   gfx.RGBA(124, 58, 237, 0.12),

		ChartDownload: preset.LightColor,
		ChartUpload:   gfx.RGB(124, 58, 237),

		Hover:   gfx.RGB(241, 245, 249),
		Pressed: gfx.RGB(226, 232, 240),
		Ring:    preset.LightColor,
	}

	baseTheme := ui.LightTheme()
	baseTheme.Background = tok.BgCanvas
	baseTheme.Foreground = tok.TextPrimary
	baseTheme.Card = tok.BgCard
	baseTheme.CardForeground = tok.TextPrimary
	baseTheme.CardElevated = tok.BgCardElevated
	baseTheme.Popover = tok.BgCard
	baseTheme.PopoverForeground = tok.TextPrimary
	baseTheme.Muted = tok.BgSubtle
	baseTheme.MutedForeground = tok.TextSecondary
	baseTheme.Border = tok.Border
	baseTheme.Hover = tok.Hover
	baseTheme.Input = tok.BgInput
	baseTheme.Primary = tok.Accent
	baseTheme.PrimaryForeground = tok.TextOnAccent
	baseTheme.Secondary = tok.BgSubtle
	baseTheme.SecondaryForeground = tok.TextPrimary
	baseTheme.Accent = tok.AccentSoft
	baseTheme.AccentForeground = tok.AccentStrong
	baseTheme.Ring = tok.Ring
	baseTheme.Success = tok.Success
	baseTheme.Warning = tok.Warning
	baseTheme.Danger = tok.Danger
	baseTheme.DangerForeground = gfx.RGB(255, 255, 255)
	baseTheme.Info = tok.Info
	baseTheme.Chart = [5]gfx.Color{
		tok.ChartDownload,
		tok.ChartUpload,
		tok.Success,
		tok.Warning,
		tok.Danger,
	}
	baseTheme.Metrics.RadiusControl = 8
	baseTheme.Metrics.RadiusSurface = 12
	baseTheme.TooltipDelay = 300 * time.Millisecond
	return baseTheme, tok
}

// ProtocolStyle returns a distinct semantic foreground & soft background for each protocol.
func (t Tokens) ProtocolStyle(proto string) (fg, bg gfx.Color) {
	switch strings.ToLower(proto) {
	case "vless":
		return t.AccentStrong, t.AccentSoft
	case "vmess":
		return t.Violet, t.VioletSoft
	case "trojan":
		return t.Danger, t.DangerSoft
	case "ss":
		return t.Warning, t.WarningSoft
	case "hy2", "tuic":
		return t.Success, t.SuccessSoft
	default:
		return t.TextSecondary, t.BgSubtle
	}
}

// LatencyColor maps latency milliseconds to semantic Chinese status colors.
func (t Tokens) LatencyColor(ms int) (label string, fg, bg gfx.Color) {
	switch {
	case ms < 0:
		return "未测速", t.TextMuted, t.BgSubtle
	case ms == 0:
		return "超时", t.Danger, t.DangerSoft
	case ms < 120:
		return fmt.Sprintf("%d ms", ms), t.Success, t.SuccessSoft
	case ms < 260:
		return fmt.Sprintf("%d ms", ms), t.Warning, t.WarningSoft
	default:
		return fmt.Sprintf("%d ms", ms), t.Danger, t.DangerSoft
	}
}

// ActionStyle maps a routing action ("proxy"|"direct"|"block") to Chinese label and semantic colors.
func (t Tokens) ActionStyle(action string) (label string, fg, bg gfx.Color) {
	switch strings.ToLower(action) {
	case "proxy":
		return "代理", t.AccentStrong, t.AccentSoft
	case "direct":
		return "直连", t.Success, t.SuccessSoft
	case "block":
		return "拦截", t.Danger, t.DangerSoft
	default:
		return action, t.Violet, t.VioletSoft
	}
}

// FormatBytes formats a byte count into human-readable units.
func FormatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		KB = 1024.0
		MB = KB * 1024
		GB = MB * 1024
	)
	v := float64(n)
	switch {
	case v >= GB:
		return fmt.Sprintf("%.2f GB", v/GB)
	case v >= MB:
		return fmt.Sprintf("%.1f MB", v/MB)
	case v >= KB:
		return fmt.Sprintf("%.1f KB", v/KB)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// FormatRate formats bytes/sec into a compact speed label.
func FormatRate(bps int64) string {
	return FormatBytes(bps) + "/s"
}

// FormatUptime formats a unix start timestamp into a compact uptime string.
func FormatUptime(startedAt int64) string {
	if startedAt <= 0 {
		return "00:00:00"
	}
	d := time.Since(time.Unix(startedAt, 0)).Truncate(time.Second)
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}
