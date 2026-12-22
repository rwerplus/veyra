package logs

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"vthrone/internal/api"
	"vthrone/internal/store"
	vcomp "vthrone/internal/ui/components"
	"vthrone/internal/ui/theme"
)

// Actions defines callbacks for the Logs page.
type Actions struct {
	OnClear func()
}

// State holds transient filter/pause state for the log viewer.
type State struct {
	LevelFilter string // "all" | "info" | "warn" | "error" | "debug"
	Query       string
	Paused      bool
	Frozen      []api.LogEntry
}

// View renders the 5000-line Ring Buffer Log Console.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	if state.LevelFilter == "" {
		state.LevelFilter = "all"
	}

	entries := snap.Logs
	if state.Paused {
		entries = state.Frozen
	}

	filtered := make([]api.LogEntry, 0, len(entries))
	q := strings.ToLower(strings.TrimSpace(state.Query))
	for _, e := range entries {
		if state.LevelFilter != "all" && !strings.EqualFold(e.Level, state.LevelFilter) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(e.Source + " " + e.Message + " " + e.Level)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, e)
	}

	ui.Column().FillWidth().Gap(14).Children(func() {
		vcomp.SectionCard(
			"Core & Daemon Logs",
			"Isolated sing-box and daemon telemetry ring buffer (max 5,000 lines)",
			t,
			func() {
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					vcomp.StatusPill(fmt.Sprintf("%d / %d", len(filtered), len(entries)), t.TextSecondary, t.BgSubtle, false)
					pauseLabel := "Pause"
					if state.Paused {
						pauseLabel = "Resume"
					}
					if ui.Button(pauseLabel).Outline().Small().Clicked() {
						if !state.Paused {
							frozen := make([]api.LogEntry, len(snap.Logs))
							copy(frozen, snap.Logs)
							state.Frozen = frozen
							state.Paused = true
						} else {
							state.Paused = false
							state.Frozen = nil
						}
					}
					if ui.Button("Clear").Ghost().Small().Clicked() {
						state.Frozen = nil
						if act.OnClear != nil {
							act.OnClear()
						}
					}
				})
			},
			func() {
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).Children(func() {
					ui.Row().Gap(6).Children(func() {
						for _, lvl := range []string{"all", "info", "warn", "error", "debug"} {
							lvlCopy := lvl
							active := state.LevelFilter == lvlCopy
							bg := t.BgSubtle
							fg := t.TextSecondary
							if active {
								bg = t.AccentSoft
								fg = t.AccentStrong
							}
							pill := ui.Row().PadY(5).PadX(11).Radius(999).Background(bg)
							vcomp.Interactive(pill, "Log Level "+strings.ToUpper(lvlCopy), t, func() {
								state.LevelFilter = lvlCopy
							}).Children(func() {
								ui.Text(strings.ToUpper(lvlCopy)).FontSize(11).Weight(gfx.WeightSemibold).Color(fg)
							})
						}
					})
					ui.TextField(&state.Query, "Search Logs", "Search message or source...").Width(240)
				})
			},
		)

		// Log console surface (most recent lines first, capped to 150 painted rows for silky 60fps)
		ui.Column().FillWidth().Gap(4).PadY(14).PadX(16).Radius(13).
			Background(t.BgCard).Border(1, t.Border).Children(func() {
			if len(filtered) == 0 {
				ui.Text("No log entries match the current filter.").FontSize(12).Color(t.TextMuted).PadY(16)
				return
			}
			start := len(filtered) - 1
			minIdx := 0
			if start > 150 {
				minIdx = start - 150
			}
			for i := start; i >= minIdx; i-- {
				e := filtered[i]
				lvlFg, lvlBg := levelColors(e.Level, t)
				ts := time.Unix(e.Timestamp, 0).Format("15:04:05")
				ui.Row().FillWidth().Items(ui.Center).Gap(10).PadY(5).PadX(8).Radius(7).Background(t.BgSubtle).Children(func() {
					ui.Text(ts).FontSize(11).Mono().Color(t.TextMuted).Width(64).Shrink(0)
					ui.Row().Center().Width(52).PadY(2).PadX(6).Radius(5).Background(lvlBg).Shrink(0).Children(func() {
						ui.Text(strings.ToUpper(e.Level)).FontSize(10).Weight(gfx.WeightBold).Color(lvlFg)
					})
					ui.Text("["+e.Source+"]").FontSize(11).Mono().Weight(gfx.WeightMedium).Color(t.TextSecondary).Width(84).Shrink(0)
					ui.Text(e.Message).FontSize(12).Color(t.TextPrimary).Grow(1)
				})
			}
		})
	})
}

func levelColors(level string, t theme.Tokens) (gfx.Color, gfx.Color) {
	switch strings.ToLower(level) {
	case "error":
		return t.Danger, t.DangerSoft
	case "warn":
		return t.Warning, t.WarningSoft
	case "debug":
		return t.TextMuted, t.BgCard
	default:
		return t.Info, t.InfoSoft
	}
}
