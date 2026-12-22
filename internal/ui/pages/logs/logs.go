package logs

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/api"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 运行日志 page.
type Actions struct {
	OnClear   func()
	OnRefresh func()
}

// State holds filter & pause state for the 运行日志 viewer.
type State struct {
	LevelFilter string // "all" | "info" | "warn" | "error"
	SearchQuery string
	Paused      bool
	FrozenLogs  []api.LogEntry
	Page        int
	export      exportState
}

// View renders the Chinese 5,000-line ring buffer log viewer.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	if state.LevelFilter == "" {
		state.LevelFilter = "all"
	}

	sourceLogs := snap.Logs
	if state.Paused {
		sourceLogs = state.FrozenLogs
	}

	vcomp.SectionCard(
		"核心与守护进程实时日志",
		fmt.Sprintf("环形缓冲区上限 5,000 条，当前已记录 %d 条事件。", len(sourceLogs)),
		t,
		func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				pauseLabel := "暂停实时"
				if state.Paused {
					pauseLabel = "恢复实时"
				}
				if vcomp.Button(pauseLabel).Secondary().Small().Clicked() {
					state.Paused = !state.Paused
					state.Page = 0
					if state.Paused {
						state.FrozenLogs = make([]api.LogEntry, len(snap.Logs))
						copy(state.FrozenLogs, snap.Logs)
					}
				}
				if vcomp.Button("刷新日志").Secondary().Small().Clicked() && act.OnRefresh != nil {
					state.Paused = false
					state.Page = 0
					act.OnRefresh()
				}
				if vcomp.Button("清空当前显示").Ghost().Small().Clicked() {
					state.FrozenLogs = nil
					state.Page = 0
					if act.OnClear != nil {
						act.OnClear()
					}
				}
			})
		},
		func() {
			ui.Column().FillWidth().Gap(12).Children(func() {
				state.export.view(t)
				// Filter pills + search input
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).Children(func() {
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						renderLevelChip(state, "all", "全部", t)
						renderLevelChip(state, "debug", "DEBUG", t)
						renderLevelChip(state, "info", "INFO", t)
						renderLevelChip(state, "warn", "WARN", t)
						renderLevelChip(state, "error", "ERROR", t)
					})
					oldQuery := state.SearchQuery
					ui.TextField(&state.SearchQuery, "搜索日志", "搜索日志内容或来源...").Width(240)
					if oldQuery != state.SearchQuery {
						state.Page = 0
					}
				})

				// Recompute after the toolbar so pause/resume takes effect
				// immediately, without rendering a stale page for one frame.
				sourceLogs = snap.Logs
				if state.Paused {
					sourceLogs = state.FrozenLogs
				}
				// Log output box
				filtered := filterLogs(sourceLogs, state.LevelFilter, state.SearchQuery)
				if len(filtered) == 0 {
					ui.Text("当前筛选条件下暂无日志记录。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted).PadY(16)
					return
				}

				// Paginate the full ring, not only the newest 180 events.
				const pageSize = 180
				pages := (len(filtered) + pageSize - 1) / pageSize
				if state.Page >= pages {
					state.Page = pages - 1
				}
				if state.Page < 0 {
					state.Page = 0
				}
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(fmt.Sprintf("匹配 %d 条 · 第 %d/%d 页", len(filtered), state.Page+1, pages)).Color(t.TextMuted)
					if vcomp.Button("较新").Small().Secondary().Disabled(state.Page == 0).Clicked() {
						state.Page--
					}
					if vcomp.Button("较旧").Small().Secondary().Disabled(state.Page+1 >= pages).Clicked() {
						// Freeze while browsing older pages so incoming events do
						// not shift the user's reading position.
						if !state.Paused {
							state.FrozenLogs = append([]api.LogEntry(nil), snap.Logs...)
							state.Paused = true
						}
						state.Page++
					}
				})
				end := len(filtered) - state.Page*pageSize
				start := max(0, end-pageSize)
				ui.Column().FillWidth().Gap(4).PadY(10).PadX(12).Radius(9).
					Background(t.BgInput).Border(1, t.BorderSubtle).Children(func() {
					for i := end - 1; i >= start; i-- {
						entry := filtered[i]
						ts := time.Unix(entry.Timestamp, 0).Format("15:04:05")
						lvlColor := t.Info
						switch strings.ToLower(entry.Level) {
						case "warn", "warning":
							lvlColor = t.Warning
						case "error", "fatal", "panic":
							lvlColor = t.Danger
						case "debug", "trace":
							lvlColor = t.TextMuted
						}
						ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(ts).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextMuted).Width(64)
							ui.Text(strings.ToUpper(entry.Level)).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Mono().Weight(gfx.WeightBold).Color(lvlColor).Width(44)
							ui.Text("[" + entry.Source + "]").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.AccentStrong).Width(84)
							ui.Wrap(entry.Message).Grow(1).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextPrimary)
						})
					}
				})
			})
		},
	)
}

func renderLevelChip(state *State, key, label string, t theme.Tokens) {
	active := state.LevelFilter == key
	bg := t.BgCardElevated
	fg := t.TextSecondary
	border := t.Border
	if active {
		bg = t.AccentSoft
		fg = t.AccentStrong
		border = t.Accent.WithAlpha(0.55)
	}
	chip := ui.Row().PadY(5).PadX(10).Radius(7).Background(bg).Border(1, border).Shrink(0)
	vcomp.Interactive(chip, "log-lvl-"+key, t, func() {
		state.LevelFilter = key
		state.Page = 0
	}).Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(fg)
	})
}

func filterLogs(all []api.LogEntry, level, query string) []api.LogEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]api.LogEntry, 0, len(all))
	for _, entry := range all {
		if !matchesLevel(entry.Level, level) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(entry.Source + " " + entry.Message + " " + entry.Level)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, entry)
	}
	return out
}

// Fatal/panic are surfaced under ERROR, while trace is under DEBUG.
func matchesLevel(actual, wanted string) bool {
	actual = strings.ToLower(strings.TrimSpace(actual))
	switch wanted {
	case "", "all":
		return true
	case "error":
		return actual == "error" || actual == "fatal" || actual == "panic"
	case "debug":
		return actual == "debug" || actual == "trace"
	case "warn":
		return actual == "warn" || actual == "warning"
	default:
		return actual == wanted
	}
}
