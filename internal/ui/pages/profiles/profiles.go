package profiles

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks invoked from the 节点列表 page.
type Actions struct {
	OnImport          func(groupID int64, raw string) bool
	OnImportClipboard func(groupID int64)
	OnConnect         func(id int64)
	OnDisconnect      func()
	OnToggleTUN       func(bool)
	TUNPending        bool
	OnPingAll         func(ids []int64)
	OnSave            func(p storage.Profile) bool
	OnDelete          func(id int64)
	OnPreviewJSON     func(id int64) (string, error)
}

// State holds persistent immediate-mode UI state for the 节点列表 page.
type State struct {
	SelectedGroupID int64 // 0 = 全部
	SearchQuery     string
	CardView        bool

	ImportModalOpen bool
	ImportText      string

	InspectorOpen   bool
	InspectorTab    int // 0 = 表单编辑, 1 = sing-box JSON
	EditingID       int64
	EditName        string
	EditProtocol    string
	EditAddress     string
	EditPort        string
	EditConfigJSON  string
	NodeForm        nodeForm
	PreviewJSON     string
	PreviewErr      string
	PreviewLoadedID int64

	HeroChart    chart.AreaChartView
	ChartVersion uint32
}

// View renders the prototype-aligned 节点列表 page with Hero status card, group tabs,
// concurrent TCP ping, node table/cards, and right Inspector Drawer.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	// 1. Hero Connected Status Banner + Live Throughput Sparkline
	renderHeroCard(state, snap, t, act)

	// 2. Group Tabs + Search + Actions Toolbar
	renderToolbar(state, snap, t, act)

	// 3. Filtered Profile List
	filtered := filterProfiles(snap.Profiles, state.SelectedGroupID, state.SearchQuery)
	if len(filtered) == 0 {
		title, desc := "暂无代理节点", "导入节点或添加订阅"
		if len(snap.Profiles) > 0 {
			title, desc = "暂无匹配节点", "调整分组或筛选条件"
		}
		vcomp.EmptyState(title, desc, t, nil)
	} else if state.CardView {
		renderCardGrid(state, snap, filtered, t, act)
	} else {
		renderTable(state, snap, filtered, t, act)
	}

	// 4. Import Modal
	renderImportModal(state, snap, act)

	// 5. Right Inspector Drawer (Form + Compiled sing-box JSON)
	renderInspectorDrawer(state, snap, t, act)
}

func renderHeroCard(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	st := snap.Status
	heroBg := t.BgHeroStart
	heroBorder := t.Border
	if st.Running {
		heroBg = t.BgHeroActive
		heroBorder = t.Accent.WithAlpha(0.45)
	}

	ui.Row().FillWidth().Gap(18).PadY(16).PadX(18).Radius(12).
		Background(heroBg).Border(1, heroBorder).Items(ui.Center).Children(func() {
		// Left: Connection Identity & Quick Connect Button
		ui.Column().Grow(1).Gap(8).Children(func() {
			ui.Row().Gap(10).Items(ui.Center).Children(func() {
				if st.Running {
					vcomp.StatusPill("核心运行", t.Success, t.SuccessSoft, true)
					vcomp.ProtocolBadge(st.ActiveProtocol, t)
					if st.RoutingName != "" {
						vcomp.StatusPill("路由: "+st.RoutingName, t.AccentStrong, t.AccentSoft, false)
					}
				} else {
					vcomp.StatusPill("待机中", t.TextSecondary, t.BgSubtle, true)
					ui.Text(fmt.Sprintf("本地混合端口 :%d", st.MixedPort)).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextMuted)
				}
			})

			nodeTitle := "未连接代理节点"
			nodeSub := fmt.Sprintf("%d 个节点", len(snap.Profiles))
			if st.Running {
				nodeTitle = st.ActiveName
				nodeSub = fmt.Sprintf("%s · 本地端口 :%d · 运行时长 %s · 活跃连接 %d", st.ActiveAddress, st.MixedPort, theme.FormatUptime(st.StartedAt), st.ActiveConns)
			}
			ui.Text(nodeTitle).FontSize(ui.PageTheme().Metrics.ScaledText(18)).Weight(gfx.WeightBold).Color(t.TextPrimary)
			ui.Wrap(nodeSub).FillWidth().FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)

			ui.Row().Gap(10).PadY(2).Items(ui.Center).Children(func() {
				vcomp.AnimatedMetric("hero-download", st.DownloadRateBps, t, func(v int64) string { return "↓ " + theme.FormatRate(v) }).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Weight(gfx.WeightSemibold).Color(t.ChartDownload)
				vcomp.AnimatedMetric("hero-upload", st.UploadRateBps, t, func(v int64) string { return "↑ " + theme.FormatRate(v) }).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Weight(gfx.WeightSemibold).Color(t.ChartUpload)
			})
			if st.TUNState == "restore_failed" {
				if vcomp.Button("TUN 恢复未确认 · 重试").Danger().Small().Disabled(act.TUNPending).Clicked() && act.OnToggleTUN != nil {
					act.OnToggleTUN(false)
				}
			} else {
				vcomp.TogglePill("TUN", st.TUNEnabled, false, !act.TUNPending && st.Running && !st.CoreExternal, t, func() {
					if act.OnToggleTUN != nil {
						act.OnToggleTUN(!st.TUNEnabled)
					}
				})
			}
		})

		// Right: Live Throughput Mini AreaChart
		state.ChartVersion++
		state.HeroChart.Chart = chart.AreaChart{
			Series: []chart.Series{
				{Key: "dl", Label: "下载", Color: t.ChartDownload},
				{Key: "ul", Label: "上传", Color: t.ChartUpload},
			},
			Values:  [][]float32{snap.DownloadSeries, snap.UploadSeries},
			Curve:   chart.CurveMonotone,
			Fill:    chart.FillGradient,
			Version: state.ChartVersion,
		}
		ui.Column().Width(310).Shrink(0).Gap(6).PadY(10).PadX(12).Radius(10).
			Background(t.BgCard).Border(1, t.BorderSubtle).Children(func() {
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
				ui.Text("实时吞吐速率 (KB/s)").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
				ui.Text("总计 " + theme.FormatBytes(st.DownloadBytes+st.UploadBytes)).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Mono().Color(t.TextMuted)
			})
			chart.View("节点实时吞吐", &state.HeroChart).FillWidth().Height(78)
		})
	})
}

func renderToolbar(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	// Group Filter Pills Row
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).Children(func() {
		ui.Row().Gap(6).Items(ui.Center).Children(func() {
			renderGroupChip(state, 0, fmt.Sprintf("全部节点 (%d)", len(snap.Profiles)), t)
			for _, g := range snap.Groups {
				cnt := 0
				for _, p := range snap.Profiles {
					if p.GroupID == g.ID {
						cnt++
					}
				}
				renderGroupChip(state, g.ID, fmt.Sprintf("%s (%d)", g.Name, cnt), t)
			}
		})
	})
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		if len(snap.Profiles) > 0 {
			filtered := filterProfiles(snap.Profiles, state.SelectedGroupID, state.SearchQuery)
			if vcomp.Button("全部测速").Secondary().Disabled(len(filtered) == 0).Clicked() && act.OnPingAll != nil {
				ids := make([]int64, 0, len(filtered))
				for _, p := range filtered {
					ids = append(ids, p.ID)
				}
				act.OnPingAll(ids)
			}
		}
		if vcomp.Button("剪贴板导入").Secondary().Clicked() && act.OnImportClipboard != nil {
			act.OnImportClipboard(defaultGroupID(state, snap))
		}
		if vcomp.Button("导入节点").Clicked() {
			state.ImportModalOpen = true
		}
		if vcomp.Button("新建节点").Small().Secondary().Clicked() {
			openInspector(state, storage.Profile{Protocol: "vless", Port: 443, ConfigJSON: "{}"}, act)
		}
	})

	// With no profiles, only the actual import actions are useful.
	if len(snap.Profiles) == 0 {
		state.SearchQuery = ""
		return
	}
	// Node filter and view switch are local to the populated list.
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).Children(func() {
		ui.TextField(&state.SearchQuery, "筛选节点", "按名称、协议、地址筛选").Width(320)

		ui.Row().Gap(6).Items(ui.Center).Children(func() {
			viewLabel := "卡片视图"
			viewIcon := theme.IconGrid
			if state.CardView {
				viewLabel = "列表视图"
				viewIcon = theme.IconTable
			}
			vcomp.IconButton(viewLabel, viewIcon, true, t, func() {
				state.CardView = !state.CardView
			})
		})
	})
}

func renderGroupChip(state *State, id int64, label string, t theme.Tokens) {
	active := state.SelectedGroupID == id
	bg := t.BgCard
	fg := t.TextSecondary
	border := t.Border
	if active {
		bg = t.AccentSoft
		fg = t.AccentStrong
		border = t.Accent.WithAlpha(0.55)
	}
	chip := ui.Row().PadY(6).PadX(12).Radius(8).Background(bg).Border(1, border).Shrink(0)
	vcomp.Interactive(chip, "group-"+label, t, func() {
		state.SelectedGroupID = id
	}).Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightMedium).Color(fg)
	})
}

func renderTable(state *State, snap store.Snapshot, list []storage.Profile, t theme.Tokens, act Actions) {
	ui.Column().FillWidth().Radius(12).Background(t.BgCard).Border(1, t.Border).Children(func() {
		// Table Header
		ui.Row().FillWidth().PadY(10).PadX(16).Gap(10).Items(ui.Center).Background(t.BgCardElevated).Children(func() {
			ui.Text("节点名称").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextMuted).Grow(1)
			ui.Text("协议").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(78)
			ui.Text("服务器地址").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(210)
			ui.Text("测试延迟").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(84)
			ui.Text("操作").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(216)
		})
		vcomp.HairlineH(t)

		for idx, p := range list {
			pCopy := p
			isActive := snap.Status.Running && snap.Status.ActiveProfileID == pCopy.ID
			rowBg := gfx.Color{}
			if isActive {
				rowBg = t.AccentSoft
			}

			ui.Row().FillWidth().PadY(10).PadX(16).Gap(10).Items(ui.Center).Background(rowBg).Children(func() {
				// Name + Active dot
				ui.Row().Grow(1).Gap(8).Items(ui.Center).Children(func() {
					dot := t.BorderStrong
					if isActive {
						dot = t.Success
					}
					ui.Row().Size(7, 7).Radius(999).Background(dot).Shrink(0)
					ui.Text(pCopy.Name).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
				})

				// Protocol
				ui.Row().Width(78).Children(func() {
					vcomp.ProtocolBadge(pCopy.Protocol, t)
				})

				// Server:Port
				ui.Text(fmt.Sprintf("%s:%d", pCopy.Address, pCopy.Port)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextSecondary).Width(210)

				// Latency
				ui.Row().Width(84).Children(func() {
					vcomp.LatencyBadge(pCopy.LatencyMs, t)
				})

				// Actions
				ui.Row().Width(216).Gap(6).Items(ui.Center).Children(func() {
					ui.Key(fmt.Sprintf("act-%d", pCopy.ID))
					if isActive {
						if vcomp.Button("断开").Danger().Small().Clicked() && act.OnDisconnect != nil {
							act.OnDisconnect()
						}
					} else {
						if vcomp.Button("连接").Small().Clicked() && act.OnConnect != nil {
							act.OnConnect(pCopy.ID)
						}
					}
					if vcomp.Button("测速").Secondary().Small().Clicked() && act.OnPingAll != nil {
						act.OnPingAll([]int64{pCopy.ID})
					}
					if vcomp.Button("详情").Ghost().Small().Clicked() {
						openInspector(state, pCopy, act)
					}
				})
			})
			if idx < len(list)-1 {
				vcomp.HairlineH(t)
			}
		}
	})
}

func renderCardGrid(state *State, snap store.Snapshot, list []storage.Profile, t theme.Tokens, act Actions) {
	ui.Column().FillWidth().Gap(12).Children(func() {
		for i := 0; i < len(list); i += 2 {
			ui.Row().FillWidth().Gap(12).Children(func() {
				renderProfileCard(state, snap, list[i], t, act)
				if i+1 < len(list) {
					renderProfileCard(state, snap, list[i+1], t, act)
				} else {
					ui.Row().Grow(1)
				}
			})
		}
	})
}

func renderProfileCard(state *State, snap store.Snapshot, p storage.Profile, t theme.Tokens, act Actions) {
	isActive := snap.Status.Running && snap.Status.ActiveProfileID == p.ID
	border := t.Border
	bg := t.BgCard
	if isActive {
		border = t.Accent
		bg = t.BgCardElevated
	}
	ui.Column().Grow(1).Gap(10).PadY(14).PadX(16).Radius(12).Background(bg).Border(1, border).Children(func() {
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				vcomp.ProtocolBadge(p.Protocol, t)
				ui.Text(p.Name).FontSize(ui.PageTheme().Metrics.ScaledText(14)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
			})
			vcomp.LatencyBadge(p.LatencyMs, t)
		})
		ui.Text(fmt.Sprintf("%s:%d", p.Address, p.Port)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextSecondary)
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
			ui.Key(fmt.Sprintf("card-%d", p.ID))
			ui.Row().Gap(6).Children(func() {
				if isActive {
					if vcomp.Button("断开连接").Danger().Small().Clicked() && act.OnDisconnect != nil {
						act.OnDisconnect()
					}
				} else {
					if vcomp.Button("连接此节点").Small().Clicked() && act.OnConnect != nil {
						act.OnConnect(p.ID)
					}
				}
				if vcomp.Button("测速").Secondary().Small().Clicked() && act.OnPingAll != nil {
					act.OnPingAll([]int64{p.ID})
				}
			})
			if vcomp.Button("编辑 / JSON").Ghost().Small().Clicked() {
				openInspector(state, p, act)
			}
		})
	})
}

func renderImportModal(state *State, snap store.Snapshot, act Actions) {
	open := state.ImportModalOpen
	ui.Modal(
		&open,
		"导入代理节点",
		ui.ModalSpec{
			Description: "支持节点链接、Base64 订阅与 Hysteria2 的 Clash YAML 节点。",
			Width:       560,
		},
		func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.TextArea(&state.ImportText, "分享链接", "粘贴 hy2://...、其他节点链接或订阅内容").FillWidth().Height(150)
				if snap.LastError != "" {
					ui.Wrap(snap.LastError).FillWidth().Color(ui.PageTheme().Danger)
				}
			})
		},
		func() {
			if vcomp.Button("取消").Ghost().Clicked() {
				open = false
			}
			if vcomp.Button("立即导入").Clicked() {
				if act.OnImport != nil && strings.TrimSpace(state.ImportText) != "" {
					if act.OnImport(defaultGroupID(state, snap), state.ImportText) {
						state.ImportText = ""
						open = false
					}
				}
			}
		},
	)
	state.ImportModalOpen = open
}

func renderInspectorDrawer(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	open := state.InspectorOpen
	ui.Drawer(
		&open,
		"节点详情与配置预览",
		ui.DrawerSpec{
			Description: "按协议编辑；高级参数与运行配置单独查看。",
			Size:        520,
		},
		func() {
			ui.Column().FillWidth().Gap(14).Children(func() {
				// Persist edits when switching between typed form and advanced JSON.
				ui.Row().Gap(8).Children(func() {
					for _, tab := range []struct {
						id    int
						label string
					}{{0, "表单编辑"}, {2, "高级参数"}, {1, "sing-box JSON"}} {
						id := tab.id
						if vcomp.Button(tab.label).Secondary().Small().Disabled(id == 1 && state.EditingID == 0).Clicked() && id != state.InspectorTab {
							if state.InspectorTab == 0 {
								raw, e := state.NodeForm.encode()
								if e != nil {
									state.NodeForm.Error = e.Error()
									return
								}
								state.EditConfigJSON = raw
							}
							if id == 0 {
								if e := state.NodeForm.load(state.EditConfigJSON); e != nil {
									state.NodeForm.Error = e.Error()
									return
								}
							}
							state.InspectorTab = id
							if id == 1 {
								loadPreviewJSON(state, act)
							}
						}
					}
				})

				if state.InspectorTab == 0 {
					ui.Scroll().FillWidth().Height(365).Children(func() {
						ui.Column().FillWidth().Gap(10).Children(func() {
							ui.Text("节点名称").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
							ui.TextField(&state.EditName, "节点名称", "节点名称").FillWidth()

							ui.Row().FillWidth().Gap(10).Children(func() {
								ui.Column().Grow(1).Gap(6).Children(func() {
									ui.Text("服务器地址").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
									ui.TextField(&state.EditAddress, "服务器地址", "example.com").FillWidth()
								})
								ui.Column().Width(110).Gap(6).Children(func() {
									ui.Text("端口").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
									ui.TextField(&state.EditPort, "端口", "443").FillWidth()
								})
							})

							ui.Text("协议：" + strings.ToUpper(state.EditProtocol)).Color(t.TextSecondary)
							if state.EditingID == 0 {
								for _, row := range [][]string{{"vless", "vmess", "ss", "trojan"}, {"hy2", "tuic", "socks5", "http"}} {
									ui.Row().Gap(5).Children(func() {
										for _, proto := range row {
											p := proto
											vcomp.ModeChoice(strings.ToUpper(p), state.EditProtocol == p, false, t, func() {
												if state.EditProtocol != p {
													state.EditProtocol = p
													_ = state.NodeForm.load("{}")
													state.EditConfigJSON = "{}"
												}
											})
										}
									})
								}
							}
							renderNodeForm(&state.NodeForm, state.EditProtocol, t)
						})
					})
				} else if state.InspectorTab == 2 {
					ui.TextArea(&state.EditConfigJSON, "高级原生参数 JSON", "{}").FillWidth().Height(330)
					if state.NodeForm.Error != "" {
						ui.Wrap(state.NodeForm.Error).FillWidth().Color(t.Danger)
					}
				} else {
					ui.Text("已保存的节点运行配置（含敏感参数）").Color(t.TextMuted)
					if state.PreviewLoadedID != state.EditingID {
						loadPreviewJSON(state, act)
					}
					if state.PreviewErr != "" {
						vcomp.StatusPill("编译错误: "+state.PreviewErr, t.Danger, t.DangerSoft, true)
					} else {
						ui.Scroll().FillWidth().Height(330).Radius(8).Background(t.BgInput).Border(1, t.Border).Pad(12).Children(func() {
							ui.Text(state.PreviewJSON).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextPrimary)
						})
					}
				}
			})
		},
		func() {
			if state.EditingID > 0 && vcomp.Button("删除节点").Danger().Small().Clicked() {
				if act.OnDelete != nil {
					act.OnDelete(state.EditingID)
					open = false
				}
			}
			if vcomp.Button("保存修改").Small().Disabled(state.InspectorTab == 1).Clicked() {
				if act.OnSave != nil {
					port, e := strconv.Atoi(strings.TrimSpace(state.EditPort))
					if e != nil || port <= 0 || port > 65535 || strings.TrimSpace(state.EditName) == "" || strings.TrimSpace(state.EditAddress) == "" {
						state.NodeForm.Error = "名称、服务器地址和 1–65535 端口必须有效"
						return
					}
					if state.InspectorTab == 0 {
						raw, e := state.NodeForm.encode()
						if e != nil {
							state.NodeForm.Error = e.Error()
							return
						}
						state.EditConfigJSON = raw
					}

					var orig storage.Profile
					for _, p := range snap.Profiles {
						if p.ID == state.EditingID {
							orig = p
							break
						}
					}
					if state.EditingID == 0 {
						orig.GroupID = defaultGroupID(state, snap)
						orig.Protocol = state.EditProtocol
						orig.CoreType = "singbox"
						orig.LatencyMs = -1
					}
					orig.Name = strings.TrimSpace(state.EditName)
					orig.Address = strings.TrimSpace(state.EditAddress)
					orig.Port = port
					orig.ConfigJSON = state.EditConfigJSON
					if act.OnSave(orig) {
						if state.EditingID == 0 {
							open = false
						}
						state.PreviewLoadedID = 0
						_ = state.NodeForm.load(state.EditConfigJSON)
					} else {
						state.NodeForm.Error = "保存失败，请查看提示和日志"
					}
				}
			}
		},
	)
	state.InspectorOpen = open
}

func openInspector(state *State, p storage.Profile, act Actions) {
	state.EditingID = p.ID
	state.EditName = p.Name
	state.EditProtocol = p.Protocol
	state.EditAddress = p.Address
	state.EditPort = strconv.Itoa(p.Port)
	state.EditConfigJSON = p.ConfigJSON
	state.PreviewLoadedID = 0
	state.PreviewJSON = ""
	state.PreviewErr = ""
	state.InspectorTab = 0
	if e := state.NodeForm.load(p.ConfigJSON); e != nil {
		state.NodeForm.Error = e.Error()
		state.InspectorTab = 2
	}
	state.InspectorOpen = true
}

func loadPreviewJSON(state *State, act Actions) {
	if act.OnPreviewJSON == nil || state.EditingID <= 0 {
		return
	}
	raw, err := act.OnPreviewJSON(state.EditingID)
	if err != nil {
		state.PreviewErr = err.Error()
		state.PreviewJSON = ""
	} else {
		state.PreviewErr = ""
		state.PreviewJSON = raw
	}
	state.PreviewLoadedID = state.EditingID
}

func filterProfiles(all []storage.Profile, groupID int64, q string) []storage.Profile {
	q = strings.ToLower(strings.TrimSpace(q))
	out := make([]storage.Profile, 0, len(all))
	for _, p := range all {
		if groupID > 0 && p.GroupID != groupID {
			continue
		}
		if q != "" {
			hay := strings.ToLower(p.Name + " " + p.Protocol + " " + p.Address)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func defaultGroupID(state *State, snap store.Snapshot) int64 {
	if state.SelectedGroupID > 0 {
		return state.SelectedGroupID
	}
	if len(snap.Groups) > 0 {
		return snap.Groups[0].ID
	}
	return 1
}
