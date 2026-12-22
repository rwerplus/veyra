package connections

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 连接监控 page.
type Actions struct {
	OnRefresh       func()
	OnCloseConn     func(id string)
	OnOpenLogsTab   func()
	OnSavePolicy    func(storage.PolicyDocument) bool
	OnOpenPolicies  func()
	PolicyPending   bool
	OnNativeTargets func() (api.NativeRuleTargets, error)
	OnNativeAssign  func(api.NativeRuleRequest) bool
	NativePending   bool
}

// State holds search/filter and chart state for 连接监控.
type State struct {
	SearchQuery           string
	FlatView              bool
	CollapsedApps         map[string]bool
	AssignmentChoices     []storage.PolicyRule
	TargetQuery           string
	AssignmentQuickTarget string
	TrafficChart          chart.AreaChartView
	ChartVersion          uint32
	AssignmentOpen        bool
	Assignment            storage.PolicyRule
	AssignmentError       string
	AssignmentRevision    int64
	AssignmentSaving      bool
	DetailOpen            bool
	Detail                api.ActiveConnection
	NativeAssignment      nativeAssignment
}

// View renders the Chinese 连接监控 page with 4 KPI cards, live throughput AreaChart,
// active connections table with real disconnect action, and docked live log stream preview.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	st := snap.Status
	if st.CoreExternal && !st.CoreConnectionAvailable {
		vcomp.SectionCard("连接监控未提供", st.CoreType+" 当前没有已接入的逐连接控制 API；不会显示虚假的零流量或连接数。", t, nil, nil)
		return
	}
	if st.CoreExternal && !st.CoreStatsAvailable {
		vcomp.SectionCard("流量统计暂不可用", "当前内核未确认统计数据；请检查核心状态。", t, nil, nil)
		return
	}
	if st.CoreExternal {
		if st.CoreType == "mihomo" && st.CoreMode == "rule" {
			ui.Wrap("Mihomo 真实连接；右键可按应用、域名或地址分流。").FillWidth().Color(t.TextSecondary)
		} else {
			ui.Wrap("独立内核连接实时读取；使用对应内核的原生配置分流。").FillWidth().Color(t.TextSecondary)
		}
	}

	// 1. Four KPI Cards
	ui.Row().FillWidth().Gap(12).Children(func() {
		vcomp.StatCard("实时下载速率", theme.FormatRate(st.DownloadRateBps), "累计下行 "+theme.FormatBytes(st.DownloadBytes), t.ChartDownload, t)
		vcomp.StatCard("实时上传速率", theme.FormatRate(st.UploadRateBps), "累计上行 "+theme.FormatBytes(st.UploadBytes), t.ChartUpload, t)
		vcomp.StatCard("当前活跃连接", fmt.Sprintf("%d", st.ActiveConns), fmt.Sprintf("追踪表实时记录 %d 条", len(snap.Connections)), t.Success, t)
		vcomp.StatCard("会话总流量", theme.FormatBytes(st.DownloadBytes+st.UploadBytes), "本地端口 :"+fmt.Sprintf("%d", st.MixedPort), t.Warning, t)
	})

	// 2. Live Throughput AreaChart
	vcomp.SectionCard(
		"实时吞吐",
		"",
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
		"活跃连接",
		"",
		t,
		func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.TextField(&state.SearchQuery, "筛选连接", "应用、域名、IP 或出站...").Width(210)
				label := "按应用"
				if state.FlatView {
					label = "全部连接"
				}
				if vcomp.Button(label).Secondary().Small().Clicked() {
					state.FlatView = !state.FlatView
				}
				if vcomp.Button("刷新列表").Secondary().Small().Clicked() && act.OnRefresh != nil {
					act.OnRefresh()
				}
			})
		},
		func() {
			q := strings.ToLower(strings.TrimSpace(state.SearchQuery))
			if len(snap.Connections) == 0 {
				ui.Text("暂无活跃连接").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
				return
			}
			ui.Column().FillWidth().Gap(6).Children(func() {
				rows := make([]api.ActiveConnection, 0, len(snap.Connections))
				for _, c := range snap.Connections {
					if q == "" || strings.Contains(strings.ToLower(c.Host+" "+c.Outbound+" "+c.Rule+" "+c.ProcessName+" "+c.ProcessPath+" "+c.DestinationIP+" "+c.Domain), q) {
						rows = append(rows, c)
					}
				}
				if state.CollapsedApps == nil {
					state.CollapsedApps = map[string]bool{}
				}
				counts := map[string]int{}
				if !state.FlatView {
					sort.SliceStable(rows, func(i, j int) bool { return applicationKey(rows[i]) < applicationKey(rows[j]) })
					for _, c := range rows {
						counts[applicationKey(c)]++
					}
				}
				var previousApp string
				for i, c := range rows {
					cCopy := c
					if !state.FlatView {
						app := applicationKey(cCopy)
						if i == 0 || app != previousApp {
							label := applicationName(cCopy)
							arrow := "▾"
							if state.CollapsedApps[app] {
								arrow = "▸"
							}
							ui.Key("app-group-" + app)
							ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
								if vcomp.Button(fmt.Sprintf("%s %s · %d", arrow, label, counts[app])).Secondary().Small().Clicked() {
									state.CollapsedApps[app] = !state.CollapsedApps[app]
								}
								if !st.CoreExternal && cCopy.ProcessPath != "" && vcomp.Button("应用分流").Ghost().Small().Clicked() && !act.PolicyPending {
									beginAssignment(state, snap, cCopy, "", "process_path")
								}
								if cCopy.ProcessPath != "" {
									ui.Text(cCopy.ProcessPath).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Color(t.TextMuted)
								}
							})
							previousApp = app
						}
						if state.CollapsedApps[app] {
							continue
						}
					}
					ui.Key("conn-row-" + cCopy.ID)
					row := ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).PadY(8).PadX(12).Radius(8).
						Background(t.BgCardElevated).Border(1, t.BorderSubtle)
					row.Children(func() {
						ui.Row().Gap(8).Items(ui.Center).Grow(1).Children(func() {
							vcomp.StatusPill(cCopy.Network, t.AccentStrong, t.AccentSoft, false)
							ui.Column().Grow(1).Gap(2).Children(func() {
								ui.Text(cCopy.Host).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextPrimary)
								if state.FlatView {
									ui.Text(applicationName(cCopy)).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Color(t.TextMuted)
								}
							})
						})
						ui.Column().Width(155).Gap(3).Children(func() {
							outboundName := cCopy.Outbound
							if !st.CoreExternal {
								outboundName = policyOutboundName(cCopy.Outbound, snap)
							}
							ui.Text(outboundName).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.Success)
							ui.Text(cCopy.Rule).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Color(t.TextMuted)
						})
						ui.Text(fmt.Sprintf("↓%s ↑%s", theme.FormatBytes(cCopy.DownloadBytes), theme.FormatBytes(cCopy.UploadBytes))).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextSecondary).Width(150)
						ui.Key("route-conn-" + cCopy.ID)
						if !st.CoreExternal && vcomp.Button("分流").Secondary().Small().Clicked() && !act.PolicyPending {
							beginAssignment(state, snap, cCopy, "", "")
						}
						if st.CoreExternal && st.CoreType == "mihomo" && st.CoreMode == "rule" && vcomp.Button("分流").Small().Secondary().Disabled(act.NativePending).Clicked() {
							state.beginNative(cCopy, act)
						}
						ui.Key("close-conn-" + cCopy.ID)
						if vcomp.Button("断开").Danger().Small().Clicked() && act.OnCloseConn != nil {
							act.OnCloseConn(cCopy.ID)
						}
					})
					ui.ContextMenu(row, func(menu *ui.MenuItems) {
						if menu.Item("查看详情").Clicked() {
							state.Detail = cCopy
							state.DetailOpen = true
						}
						if st.CoreExternal {
							if st.CoreType == "mihomo" && st.CoreMode == "rule" && !act.NativePending && menu.Item("原生分流").Clicked() {
								state.beginNative(cCopy, act)
							}
							return
						}
						for _, group := range snap.Policy.Groups {
							g := group
							if menu.Item("分流到 "+g.Name).Clicked() && !act.PolicyPending {
								beginAssignment(state, snap, cCopy, "group:"+g.ID, "")
							}
						}
						if menu.Item("走默认代理").Clicked() && !act.PolicyPending {
							beginAssignment(state, snap, cCopy, "proxy", "")
						}
						if menu.Item("直连").Clicked() && !act.PolicyPending {
							beginAssignment(state, snap, cCopy, "direct", "")
						}
						if menu.Item("拦截").Clicked() && !act.PolicyPending {
							beginAssignment(state, snap, cCopy, "block", "")
						}
					})
				}
			})
		},
	)
	if !st.CoreExternal {
		renderAssignment(state, snap, t, act)
	}
	if st.CoreExternal && st.CoreType == "mihomo" {
		state.renderNative(snap, t, act)
	}
	renderDetail(state, snap, t)

	// 4. Docked Bottom Live Log Stream Preview
	vcomp.SectionCard(
		"实时日志流预览",
		"",
		t,
		func() {
			if vcomp.Button("查看完整日志").Ghost().Small().Clicked() && act.OnOpenLogsTab != nil {
				act.OnOpenLogsTab()
			}
		},
		func() {
			n := len(snap.Logs)
			if n == 0 {
				ui.Text("暂无运行日志。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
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
						ui.Text(ts).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextMuted).Width(62)
						ui.Text(strings.ToUpper(entry.Level)).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Mono().Weight(gfx.WeightBold).Color(lvlColor).Width(42)
						ui.Text(entry.Message).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextSecondary)
					})
				}
			})
		},
	)
}

func applicationKey(c api.ActiveConnection) string {
	if c.ProcessPath != "" {
		return c.ProcessPath
	}
	if c.ProcessName != "" {
		return c.ProcessName
	}
	return ""
}
func applicationName(c api.ActiveConnection) string {
	if c.ProcessName != "" {
		return c.ProcessName
	}
	if c.ProcessPath != "" {
		return c.ProcessPath
	}
	return "未知应用"
}
func assignmentChoices(c api.ActiveConnection) []storage.PolicyRule {
	var choices []storage.PolicyRule
	if c.ProcessPath != "" {
		choices = append(choices, storage.PolicyRule{Kind: "process_path", Value: c.ProcessPath})
	} else if c.ProcessName != "" {
		choices = append(choices, storage.PolicyRule{Kind: "process_name", Value: c.ProcessName})
	}
	if c.Domain != "" {
		if r, err := builder.TargetFromConnection(c.Domain); err == nil && r.Kind == "domain" {
			choices = append(choices, r)
		}
	}
	if c.DestinationIP != "" {
		if r, err := builder.TargetFromConnection(c.DestinationIP); err == nil && r.Kind == "ip_cidr" {
			choices = append(choices, r)
		}
	}
	return choices
}
func existingTarget(rule storage.PolicyRule, snap store.Snapshot) string {
	for _, old := range snap.Policy.Rules {
		if old.Kind == rule.Kind && old.Value == rule.Value {
			return old.Target
		}
	}
	return "proxy"
}
func beginAssignment(state *State, snap store.Snapshot, c api.ActiveConnection, target, kind string) {
	state.AssignmentError = ""
	state.AssignmentRevision = snap.Policy.Revision
	state.TargetQuery = ""
	state.AssignmentQuickTarget = target
	state.AssignmentChoices = assignmentChoices(c)
	state.AssignmentOpen = true
	if len(state.AssignmentChoices) == 0 {
		state.AssignmentError = "该连接没有可用于精确分流的元数据"
		state.Assignment = storage.PolicyRule{}
		return
	}
	rule := state.AssignmentChoices[0]
	for _, choice := range state.AssignmentChoices {
		if choice.Kind == kind || (kind == "" && choice.Kind == "domain") {
			rule = choice
			break
		}
		if kind == "" && choice.Kind == "ip_cidr" {
			rule = choice
		}
	}
	if target == "" {
		target = existingTarget(rule, snap)
	}
	rule.Target = target
	state.Assignment = rule
}

func renderAssignment(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	open := state.AssignmentOpen
	ui.Modal(&open, "编辑分流", ui.ModalSpec{Width: 560, Description: "规则模式生效，保存时可能重载核心。"}, func() {
		if state.AssignmentError != "" {
			ui.Text(state.AssignmentError).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
			return
		}
		ui.Row().Gap(6).Children(func() {
			for _, r := range state.AssignmentChoices {
				rule := r
				label := map[string]string{"process_name": "应用名", "process_path": "应用", "domain": "域名", "ip_cidr": "IP 地址"}[rule.Kind]
				if state.Assignment.Kind == rule.Kind {
					label += " ✓"
				}
				ui.Key("scope-" + rule.Kind)
				if vcomp.Button(label).Secondary().Small().Clicked() {
					rule.Target = state.AssignmentQuickTarget
					if rule.Target == "" {
						rule.Target = existingTarget(rule, snap)
					}
					state.Assignment = rule
				}
			}
		})
		ui.Text(state.Assignment.Value).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Mono().Color(t.TextPrimary)
		if snap.Policy.Revision != state.AssignmentRevision {
			ui.Text("配置已有更新，请关闭并重试").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
		ui.TextField(&state.TargetQuery, "选择出口", "搜索代理组或节点").FillWidth()
		ui.Scroll().FillWidth().Height(230).Children(func() {
			q := strings.ToLower(strings.TrimSpace(state.TargetQuery))
			choice := func(label, target string) {
				if q != "" && !strings.Contains(strings.ToLower(label), q) {
					return
				}
				if state.Assignment.Target == target {
					label += " ✓"
				}
				ui.Key("assignment-" + target)
				if vcomp.Button(label).Secondary().Small().Clicked() {
					state.Assignment.Target = target
					state.AssignmentQuickTarget = target
				}
			}
			choice("默认代理", "proxy")
			choice("直连", "direct")
			choice("拦截", "block")
			for _, group := range snap.Policy.Groups {
				choice("策略组 · "+group.Name, "group:"+group.ID)
			}
			for _, profile := range snap.Profiles {
				choice("节点 · "+profile.Name, fmt.Sprintf("profile:%d", profile.ID))
			}
		})
		if len(snap.Policy.Groups) == 0 && vcomp.Button("创建代理组").Ghost().Clicked() && act.OnOpenPolicies != nil {
			open = false
			act.OnOpenPolicies()
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() {
			open = false
		}
		if vcomp.Button("保存并应用").Clicked() && !act.PolicyPending && state.AssignmentError == "" && snap.Policy.Revision == state.AssignmentRevision && act.OnSavePolicy != nil {
			next := snap.Policy.Clone()
			rules := next.Rules[:0]
			rules = append(rules, state.Assignment)
			for _, r := range snap.Policy.Rules {
				if r.Kind != state.Assignment.Kind || r.Value != state.Assignment.Value {
					rules = append(rules, r)
				}
			}
			next.Rules = rules
			if act.OnSavePolicy(next) {
				state.AssignmentSaving = true
			}
		}
	})
	state.AssignmentOpen = open
}

func (s *State) FinishSave(err error) {
	if s.AssignmentSaving && err == nil {
		s.AssignmentOpen = false
	}
	s.AssignmentSaving = false
}

func policyOutboundName(tag string, snap store.Snapshot) string {
	for _, g := range snap.Policy.Groups {
		if g.RuntimeTag() == tag {
			return g.Name
		}
	}
	for _, p := range snap.Profiles {
		if fmt.Sprintf("node-%d", p.ID) == tag {
			return p.Name
		}
	}
	return tag
}

func renderDetail(s *State, snap store.Snapshot, t theme.Tokens) {
	open := s.DetailOpen
	c := s.Detail
	ui.Modal(&open, "连接详情", ui.ModalSpec{Width: 560}, func() {
		for _, field := range [][2]string{
			{"目标", c.Host}, {"域名", c.Domain}, {"目标 IP", c.DestinationIP}, {"应用", applicationName(c)}, {"应用路径", c.ProcessPath}, {"协议", c.Network}, {"入站", c.Inbound}, {"实际出站", policyOutboundName(c.Outbound, snap)},
			{"出站标识", c.Outbound}, {"匹配规则", c.Rule}, {"下载", theme.FormatBytes(c.DownloadBytes)}, {"上传", theme.FormatBytes(c.UploadBytes)},
			{"开始时间", time.Unix(c.StartedAt, 0).Format("2006-01-02 15:04:05")},
		} {
			f := field
			ui.Column().FillWidth().Gap(3).PadY(4).Children(func() {
				ui.Text(f[0]).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
				ui.Text(f[1]).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextPrimary)
			})
		}
	}, func() {
		if vcomp.Button("关闭").Ghost().Clicked() {
			open = false
		}
	})
	s.DetailOpen = open
}
