package connections

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 连接监控 page.
type Actions struct {
	OnRefresh     func()
	OnCloseConn   func(id string)
	OnOpenLogsTab func()
}

// State holds search/filter and chart state for 连接监控.
type State struct {
	SearchQuery  string
	TrafficChart chart.AreaChartView
	ChartVersion uint32
}

// View renders the Chinese 连接监控 page with 4 KPI cards, live throughput AreaChart,
// active connections table with real disconnect action, and docked live log stream preview.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	st := snap.Status

	// 1. Four KPI Cards
	ui.Row().FillWidth().Gap(12).Children(func() {
		vcomp.StatCard("实时下载速率", theme.FormatRate(st.DownloadRateBps), "累计下行 "+theme.FormatBytes(st.DownloadBytes), t.ChartDownload, t)
		vcomp.StatCard("实时上传速率", theme.FormatRate(st.UploadRateBps), "累计上行 "+theme.FormatBytes(st.UploadBytes), t.ChartUpload, t)
		vcomp.StatCard("当前活跃连接", fmt.Sprintf("%d", st.ActiveConns), fmt.Sprintf("追踪表实时记录 %d 条", len(snap.Connections)), t.Success, t)
		vcomp.StatCard("会话总流量", theme.FormatBytes(st.DownloadBytes+st.UploadBytes), "本地端口 :"+fmt.Sprintf("%d", st.MixedPort), t.Warning, t)
	})

	// 2. Live Throughput AreaChart
	vcomp.SectionCard(
		"实时吞吐趋势 (KB/s)",
		"仅在窗口前台可见时推送 1 秒采样流；最小化至托盘后自动休眠以保持 0% 闲置占用。",
		t,
		func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				vcomp.StatusPill("下载 "+theme.FormatRate(st.DownloadRateBps), t.ChartDownload, t.InfoSoft, true)
				vcomp.StatusPill("上传 "+theme.FormatRate(st.UploadRateBps), t.ChartUpload, t.VioletSoft, true)
			})
		},
		func() {
			state.ChartVersion++
			state.TrafficChart.Chart = chart.AreaChart{
				Series: []chart.Series{
					{Key: "dl", Label: "下载 (KB/s)", Color: t.ChartDownload},
					{Key: "ul", Label: "上传 (KB/s)", Color: t.ChartUpload},
				},
				Values:  [][]float32{snap.DownloadSeries, snap.UploadSeries},
				Curve:   chart.CurveMonotone,
				Fill:    chart.FillGradient,
				Version: state.ChartVersion,
			}
			chart.View("连接监控吞吐", &state.TrafficChart).FillWidth().Height(150)
		},
	)

	// 3. Active Connections Table
	vcomp.SectionCard(
		"活跃连接列表",
		"直接读取 embedded sing-box ConnectionTracker 实时连接表，支持单条强制断开。",
		t,
		func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.TextField(&state.SearchQuery, "筛选连接", "筛选目标主机或出站...").Width(210)
				if ui.Button("刷新列表").Secondary().Small().Clicked() && act.OnRefresh != nil {
					act.OnRefresh()
				}
			})
		},
		func() {
			q := strings.ToLower(strings.TrimSpace(state.SearchQuery))
			if len(snap.Connections) == 0 {
				ui.Text("当前暂无活跃 TCP/UDP 代理连接；启动代理并产生网络流量后将在此实时显示。").FontSize(12).Color(t.TextMuted)
				return
			}
			ui.Column().FillWidth().Gap(6).Children(func() {
				for _, c := range snap.Connections {
					cCopy := c
					if q != "" && !strings.Contains(strings.ToLower(cCopy.Host+" "+cCopy.Outbound+" "+cCopy.Rule), q) {
						continue
					}
					ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).PadY(8).PadX(12).Radius(8).
						Background(t.BgCardElevated).Border(1, t.BorderSubtle).Children(func() {
						ui.Row().Gap(8).Items(ui.Center).Grow(1).Children(func() {
							vcomp.StatusPill(cCopy.Network, t.AccentStrong, t.AccentSoft, false)
							ui.Text(cCopy.Host).FontSize(12).Mono().Color(t.TextPrimary)
						})
						ui.Text(cCopy.Outbound).FontSize(11).Weight(gfx.WeightSemibold).Color(t.Success).Width(80)
						ui.Text(fmt.Sprintf("↓%s ↑%s", theme.FormatBytes(cCopy.DownloadBytes), theme.FormatBytes(cCopy.UploadBytes))).FontSize(11).Mono().Color(t.TextSecondary).Width(150)
						ui.Key("close-conn-" + cCopy.ID)
						if ui.Button("断开").Danger().Small().Clicked() && act.OnCloseConn != nil {
							act.OnCloseConn(cCopy.ID)
						}
					})
				}
			})
		},
	)

	// 4. Docked Bottom Live Log Stream Preview
	vcomp.SectionCard(
		"实时日志流预览",
		"展示最近 6 条 sing-box 与守护进程事件。",
		t,
		func() {
			if ui.Button("查看完整日志").Ghost().Small().Clicked() && act.OnOpenLogsTab != nil {
				act.OnOpenLogsTab()
			}
		},
		func() {
			n := len(snap.Logs)
			if n == 0 {
				ui.Text("暂无运行日志。").FontSize(12).Color(t.TextMuted)
				return
			}
			start := n - 6
			if start < 0 {
				start = 0
			}
			ui.Column().FillWidth().Gap(4).PadY(8).PadX(10).Radius(8).Background(t.BgInput).Border(1, t.BorderSubtle).Children(func() {
				for _, entry := range snap.Logs[start:] {
					ts := time.Unix(entry.Timestamp, 0).Format("15:04:05")
					lvlColor := t.Info
					switch entry.Level {
					case "warn":
						lvlColor = t.Warning
					case "error":
						lvlColor = t.Danger
					}
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(ts).FontSize(11).Mono().Color(t.TextMuted).Width(62)
						ui.Text(strings.ToUpper(entry.Level)).FontSize(10).Mono().Weight(gfx.WeightBold).Color(lvlColor).Width(42)
						ui.Text(entry.Message).FontSize(11).Mono().Color(t.TextSecondary)
					})
				}
			})
		},
	)
}
