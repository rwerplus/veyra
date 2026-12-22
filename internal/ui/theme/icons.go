package theme

import "github.com/vivaui/viva/gfx"

func strokeIcon(cmds ...gfx.PathCommand) gfx.Icon {
	return gfx.Icon{
		ViewBox:  24,
		Stroke:   1.85,
		Cap:      gfx.CapRound,
		Join:     gfx.JoinRound,
		Commands: cmds,
	}
}

// Crisp 24x24 vector icons rendered GPU-natively by Viva (zero raster icon bloat).
var (
	IconLogo = strokeIcon(
		gfx.MoveTo(12, 3),
		gfx.LineTo(20, 7),
		gfx.LineTo(18, 17),
		gfx.LineTo(12, 21),
		gfx.LineTo(6, 17),
		gfx.LineTo(4, 7),
		gfx.ClosePath(),
		gfx.MoveTo(8.5, 9.5),
		gfx.LineTo(12, 16),
		gfx.LineTo(15.5, 9.5),
	)

	IconDashboard = strokeIcon(
		gfx.MoveTo(4, 4), gfx.LineTo(10, 4), gfx.LineTo(10, 11), gfx.LineTo(4, 11), gfx.ClosePath(),
		gfx.MoveTo(14, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 8), gfx.LineTo(14, 8), gfx.ClosePath(),
		gfx.MoveTo(14, 12), gfx.LineTo(20, 12), gfx.LineTo(20, 20), gfx.LineTo(14, 20), gfx.ClosePath(),
		gfx.MoveTo(4, 15), gfx.LineTo(10, 15), gfx.LineTo(10, 20), gfx.LineTo(4, 20), gfx.ClosePath(),
	)

	IconProfiles = strokeIcon(
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6), gfx.LineTo(20, 10), gfx.LineTo(4, 10), gfx.ClosePath(),
		gfx.MoveTo(4, 14), gfx.LineTo(20, 14), gfx.LineTo(20, 18), gfx.LineTo(4, 18), gfx.ClosePath(),
		gfx.MoveTo(7, 8), gfx.LineTo(8, 8),
		gfx.MoveTo(7, 16), gfx.LineTo(8, 16),
	)

	IconSubscriptions = strokeIcon(
		gfx.MoveTo(12, 4), gfx.LineTo(20, 8), gfx.LineTo(12, 12), gfx.LineTo(4, 8), gfx.ClosePath(),
		gfx.MoveTo(4, 12.5), gfx.LineTo(12, 16.5), gfx.LineTo(20, 12.5),
		gfx.MoveTo(4, 16.5), gfx.LineTo(12, 20.5), gfx.LineTo(20, 16.5),
	)

	IconRouting = strokeIcon(
		gfx.MoveTo(4, 7), gfx.LineTo(10, 7), gfx.LineTo(14, 17), gfx.LineTo(20, 17),
		gfx.MoveTo(17, 14), gfx.LineTo(20, 17), gfx.LineTo(17, 20),
		gfx.MoveTo(4, 17), gfx.LineTo(9, 17),
		gfx.MoveTo(14, 7), gfx.LineTo(20, 7),
		gfx.MoveTo(17, 4), gfx.LineTo(20, 7), gfx.LineTo(17, 10),
	)

	IconConnections = strokeIcon(
		gfx.MoveTo(3, 12), gfx.LineTo(7, 12), gfx.LineTo(10, 5), gfx.LineTo(14, 19), gfx.LineTo(17, 12), gfx.LineTo(21, 12),
	)

	IconLogs = strokeIcon(
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(8, 10), gfx.LineTo(11, 12.5), gfx.LineTo(8, 15),
		gfx.MoveTo(13, 15), gfx.LineTo(17, 15),
	)

	IconTools = strokeIcon(
		gfx.MoveTo(14.5, 6.5), gfx.LineTo(17.5, 9.5),
		gfx.MoveTo(4.5, 19.5), gfx.LineTo(13, 11),
		gfx.MoveTo(13, 11), gfx.QuadTo(12, 6.5, 16, 4.5),
		gfx.MoveTo(19.5, 8), gfx.QuadTo(17.5, 12, 13, 11),
	)

	IconSettings = strokeIcon(
		gfx.MoveTo(12, 3), gfx.LineTo(12, 6),
		gfx.MoveTo(12, 18), gfx.LineTo(12, 21),
		gfx.MoveTo(3, 12), gfx.LineTo(6, 12),
		gfx.MoveTo(18, 12), gfx.LineTo(21, 12),
		gfx.MoveTo(5.6, 5.6), gfx.LineTo(7.8, 7.8),
		gfx.MoveTo(16.2, 16.2), gfx.LineTo(18.4, 18.4),
		gfx.MoveTo(18.4, 5.6), gfx.LineTo(16.2, 7.8),
		gfx.MoveTo(7.8, 16.2), gfx.LineTo(5.6, 18.4),
		gfx.MoveTo(15, 12),
		gfx.QuadTo(15, 15, 12, 15),
		gfx.QuadTo(9, 15, 9, 12),
		gfx.QuadTo(9, 9, 12, 9),
		gfx.QuadTo(15, 9, 15, 12),
	)

	IconPower = strokeIcon(
		gfx.MoveTo(12, 3), gfx.LineTo(12, 11),
		gfx.MoveTo(7.2, 6.8),
		gfx.QuadTo(3.5, 11, 6, 16.2),
		gfx.QuadTo(9, 20.5, 12, 20.5),
		gfx.QuadTo(15, 20.5, 18, 16.2),
		gfx.QuadTo(20.5, 11, 16.8, 6.8),
	)

	IconSearch = strokeIcon(
		gfx.MoveTo(16, 10.5),
		gfx.QuadTo(16, 16, 10.5, 16),
		gfx.QuadTo(5, 16, 5, 10.5),
		gfx.QuadTo(5, 5, 10.5, 5),
		gfx.QuadTo(16, 5, 16, 10.5),
		gfx.MoveTo(14.8, 14.8), gfx.LineTo(20, 20),
	)

	IconPalette = strokeIcon(
		gfx.MoveTo(12, 3.5),
		gfx.QuadTo(20, 3.5, 20, 11),
		gfx.QuadTo(20, 15, 16.5, 15),
		gfx.LineTo(14.5, 15),
		gfx.QuadTo(13, 15, 13, 16.5),
		gfx.QuadTo(13, 20.5, 10.5, 20.5),
		gfx.QuadTo(4, 20.5, 4, 12),
		gfx.QuadTo(4, 3.5, 12, 3.5),
	)

	IconSun = strokeIcon(
		gfx.MoveTo(12, 2.5), gfx.LineTo(12, 5),
		gfx.MoveTo(12, 19), gfx.LineTo(12, 21.5),
		gfx.MoveTo(2.5, 12), gfx.LineTo(5, 12),
		gfx.MoveTo(19, 12), gfx.LineTo(21.5, 12),
		gfx.MoveTo(5.3, 5.3), gfx.LineTo(7.1, 7.1),
		gfx.MoveTo(16.9, 16.9), gfx.LineTo(18.7, 18.7),
		gfx.MoveTo(18.7, 5.3), gfx.LineTo(16.9, 7.1),
		gfx.MoveTo(7.1, 16.9), gfx.LineTo(5.3, 18.7),
		gfx.MoveTo(15.5, 12),
		gfx.QuadTo(15.5, 15.5, 12, 15.5),
		gfx.QuadTo(8.5, 15.5, 8.5, 12),
		gfx.QuadTo(8.5, 8.5, 12, 8.5),
		gfx.QuadTo(15.5, 8.5, 15.5, 12),
	)

	IconMoon = strokeIcon(
		gfx.MoveTo(19, 14.5),
		gfx.QuadTo(17, 19.5, 11.5, 19.5),
		gfx.QuadTo(5.5, 19.5, 5.5, 13),
		gfx.QuadTo(5.5, 7, 11, 5),
		gfx.QuadTo(8.5, 9.5, 11.5, 12.8),
		gfx.QuadTo(14.5, 16, 19, 14.5),
	)

	IconImport = strokeIcon(
		gfx.MoveTo(12, 4), gfx.LineTo(12, 15),
		gfx.MoveTo(8, 11), gfx.LineTo(12, 15), gfx.LineTo(16, 11),
		gfx.MoveTo(4, 17), gfx.LineTo(4, 20), gfx.LineTo(20, 20), gfx.LineTo(20, 17),
	)

	IconRefresh = strokeIcon(
		gfx.MoveTo(19, 8), gfx.QuadTo(16.5, 4, 12, 4), gfx.QuadTo(6, 4, 5, 10),
		gfx.MoveTo(19, 4), gfx.LineTo(19, 8), gfx.LineTo(15, 8),
		gfx.MoveTo(5, 16), gfx.QuadTo(7.5, 20, 12, 20), gfx.QuadTo(18, 20, 19, 14),
		gfx.MoveTo(5, 20), gfx.LineTo(5, 16), gfx.LineTo(9, 16),
	)

	IconSidebar = strokeIcon(
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(9.5, 5), gfx.LineTo(9.5, 19),
	)

	IconGrid = strokeIcon(
		gfx.MoveTo(4, 4), gfx.LineTo(10, 4), gfx.LineTo(10, 10), gfx.LineTo(4, 10), gfx.ClosePath(),
		gfx.MoveTo(14, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 10), gfx.LineTo(14, 10), gfx.ClosePath(),
		gfx.MoveTo(4, 14), gfx.LineTo(10, 14), gfx.LineTo(10, 20), gfx.LineTo(4, 20), gfx.ClosePath(),
		gfx.MoveTo(14, 14), gfx.LineTo(20, 14), gfx.LineTo(20, 20), gfx.LineTo(14, 20), gfx.ClosePath(),
	)

	IconTable = strokeIcon(
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6),
		gfx.MoveTo(4, 12), gfx.LineTo(20, 12),
		gfx.MoveTo(4, 18), gfx.LineTo(20, 18),
	)

	IconSpark = strokeIcon(
		gfx.MoveTo(13, 3), gfx.LineTo(5, 13.5), gfx.LineTo(12, 13.5), gfx.LineTo(11, 21), gfx.LineTo(19, 10.5), gfx.LineTo(12, 10.5), gfx.ClosePath(),
	)
)
