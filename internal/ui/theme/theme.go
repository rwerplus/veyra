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

// Tokens defines the unified VThrone design system across Windows, macOS, and Linux.
// Inspired by Linear, Raycast, and Clash Verge Rev: high-contrast typography, subtle
// 1px hairlines, and crisp semantic states.
type Tokens struct {
	IsDark bool

	// Surfaces
	BgCanvas       gfx.Color // App window backdrop
	BgSidebar      gfx.Color // Left navigation rail
	BgTopBar       gfx.Color // Top command/status header
	BgStatusBar    gfx.Color // Bottom 30px micro status bar
	BgCard         gfx.Color // Primary card surface
	BgCardElevated gfx.Color // Elevated/hovered card surface
	BgSubtle       gfx.Color // Muted pill / badge / input inset surface
	BgHeroStart    gfx.Color // Hero connection banner surface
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

	// Chart palette
	ChartDownload gfx.Color
	ChartUpload   gfx.Color

	// Interactive states
	Hover   gfx.Color
	Pressed gfx.Color
	Ring    gfx.Color
}

// Resolve builds both the Viva ui.Theme and extended VThrone design tokens.
func Resolve(mode string, systemDark bool) (ui.Theme, Tokens) {
	isDark := true
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		isDark = false
	case "system":
		isDark = systemDark
	default:
		isDark = true
	}

	if isDark {
		return buildDark()
	}
	return buildLight()
}

func buildDark() (ui.Theme, Tokens) {
	tok := Tokens{
		IsDark: true,

		BgCanvas:       gfx.RGB(11, 13, 18),   // #0B0D12 deep obsidian canvas
		BgSidebar:      gfx.RGB(15, 17, 23),   // #0F1117 navigation rail
		BgTopBar:       gfx.RGB(15, 17, 23),   // #0F1117 top strip
		BgStatusBar:    gfx.RGB(12, 14, 20),   // #0C0E14 bottom micro bar
		BgCard:         gfx.RGB(20, 23, 31),   // #14171F crisp card
		BgCardElevated: gfx.RGB(26, 30, 41),   // #1A1E29 elevated card
		BgSubtle:       gfx.RGB(28, 32, 44),   // #1C202C inset pill/chip
		BgHeroStart:    gfx.RGB(22, 26, 38),   // #161A26 idle hero surface
		BgHeroActive:   gfx.RGB(18, 35, 32),   // #122320 connected emerald tint

		Border:       gfx.RGB(38, 43, 56),     // #262B38 1px crisp hairline
		BorderSubtle: gfx.RGB(30, 34, 46),     // #1E222E inner divider
		BorderStrong: gfx.RGB(56, 64, 84),     // #384054 active hairline

		TextPrimary:   gfx.RGB(241, 245, 249), // #F1F5F9
		TextSecondary: gfx.RGB(161, 171, 190), // #A1ABBE
		TextMuted:     gfx.RGB(108, 118, 138), // #6C768A
		TextOnAccent:  gfx.RGB(255, 255, 255),

		Accent:       gfx.RGB(99, 102, 241),   // #6366F1 indigo-500
		AccentSoft:   gfx.RGBA(99, 102, 241, 0.16),
		AccentStrong: gfx.RGB(129, 140, 248),  // #818CF8 indigo-400
		Success:      gfx.RGB(16, 185, 129),   // #10B981 emerald-500
		SuccessSoft:  gfx.RGBA(16, 185, 129, 0.16),
		Warning:      gfx.RGB(245, 158, 11),   // #F59E0B amber-500
		WarningSoft:  gfx.RGBA(245, 158, 11, 0.16),
		Danger:       gfx.RGB(244, 63, 94),    // #F43F5E rose-500
		DangerSoft:   gfx.RGBA(244, 63, 94, 0.16),
		Info:         gfx.RGB(56, 189, 248),   // #38BDF8 sky-400
		InfoSoft:     gfx.RGBA(56, 189, 248, 0.16),

		ChartDownload: gfx.RGB(56, 189, 248),  // sky-400
		ChartUpload:   gfx.RGB(129, 140, 248), // indigo-400

		Hover:   gfx.RGB(32, 37, 50),
		Pressed: gfx.RGB(40, 46, 62),
		Ring:    gfx.RGB(99, 102, 241),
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
	baseTheme.Input = tok.BgSubtle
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
	baseTheme.DangerForeground = tok.TextOnAccent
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
	baseTheme.TooltipDelay = 350 * time.Millisecond
	return baseTheme, tok
}

func buildLight() (ui.Theme, Tokens) {
	tok := Tokens{
		IsDark: false,

		BgCanvas:       gfx.RGB(246, 247, 250), // #F6F7FA cool alabaster
		BgSidebar:      gfx.RGB(255, 255, 255), // #FFFFFF crisp white rail
		BgTopBar:       gfx.RGB(255, 255, 255), // #FFFFFF top strip
		BgStatusBar:    gfx.RGB(241, 243, 248), // #F1F3F8 bottom micro bar
		BgCard:         gfx.RGB(255, 255, 255), // #FFFFFF elevated card
		BgCardElevated: gfx.RGB(249, 250, 252), // #F9FAFC
		BgSubtle:       gfx.RGB(241, 244, 249), // #F1F4F9 inset chip
		BgHeroStart:    gfx.RGB(248, 250, 255), // subtle indigo wash
		BgHeroActive:   gfx.RGB(236, 253, 245), // emerald-50

		Border:       gfx.RGB(226, 232, 240),   // #E2E8F0 slate-200
		BorderSubtle: gfx.RGB(238, 242, 247),   // #EEF2F7
		BorderStrong: gfx.RGB(203, 213, 225),   // #CBD5E1 slate-300

		TextPrimary:   gfx.RGB(15, 23, 42),     // #0F172A slate-900
		TextSecondary: gfx.RGB(71, 85, 105),    // #475569 slate-600
		TextMuted:     gfx.RGB(148, 163, 184),  // #94A3B8 slate-400
		TextOnAccent:  gfx.RGB(255, 255, 255),

		Accent:       gfx.RGB(79, 70, 229),     // #4F46E5 indigo-600
		AccentSoft:   gfx.RGBA(79, 70, 229, 0.11),
		AccentStrong: gfx.RGB(67, 56, 202),     // #4338CA indigo-700
		Success:      gfx.RGB(5, 150, 105),     // #059669 emerald-600
		SuccessSoft:  gfx.RGBA(5, 150, 105, 0.12),
		Warning:      gfx.RGB(217, 119, 6),     // #D97706 amber-600
		WarningSoft:  gfx.RGBA(217, 119, 6, 0.12),
		Danger:       gfx.RGB(225, 29, 72),     // #E11D48 rose-600
		DangerSoft:   gfx.RGBA(225, 29, 72, 0.12),
		Info:         gfx.RGB(2, 132, 199),     // #0284C7 sky-600
		InfoSoft:     gfx.RGBA(2, 132, 199, 0.12),

		ChartDownload: gfx.RGB(2, 132, 199),
		ChartUpload:   gfx.RGB(79, 70, 229),

		Hover:   gfx.RGB(241, 245, 249),
		Pressed: gfx.RGB(226, 232, 240),
		Ring:    gfx.RGB(79, 70, 229),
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
	baseTheme.Input = tok.BgCard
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
	baseTheme.DangerForeground = tok.TextOnAccent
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
	baseTheme.TooltipDelay = 350 * time.Millisecond
	return baseTheme, tok
}

// ProtocolStyle returns a distinct semantic foreground & soft background for each protocol.
func (t Tokens) ProtocolStyle(proto string) (fg, bg gfx.Color) {
	switch strings.ToLower(proto) {
	case "vless":
		return t.AccentStrong, t.AccentSoft
	case "vmess":
		return t.Info, t.InfoSoft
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

// LatencyColor maps latency milliseconds to semantic status colors.
func (t Tokens) LatencyColor(ms int) (label string, fg, bg gfx.Color) {
	switch {
	case ms < 0:
		return "Untested", t.TextMuted, t.BgSubtle
	case ms == 0:
		return "Timeout", t.Danger, t.DangerSoft
	case ms < 120:
		return fmt.Sprintf("%d ms", ms), t.Success, t.SuccessSoft
	case ms < 260:
		return fmt.Sprintf("%d ms", ms), t.Warning, t.WarningSoft
	default:
		return fmt.Sprintf("%d ms", ms), t.Danger, t.DangerSoft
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
