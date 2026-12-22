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
	OnToggleConnect   func()
	OnImport          func(groupID int64, raw string)
	OnImportClipboard func(groupID int64)
	OnConnect         func(id int64)
	OnDisconnect      func()
	OnPingAll         func(ids []int64)
	OnSave            func(p storage.Profile)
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
		vcomp.EmptyState(
			"暂无代理节点",
			"点击「导入节点」粘贴 VLESS / VMess / Trojan / Shadowsocks / Hysteria2 / TUIC 链接，或在「订阅管理」中添加订阅。",
			t,
			func() {
				ui.Row().Gap(10).Children(func() {
					if vcomp.Button("从剪贴板导入").Clicked() && act.OnImportClipboard != nil {
						act.OnImportClipboard(defaultGroupID(state, snap))
					}
					if vcomp.Button("手动粘贴链接").Secondary().Clicked() {
						state.ImportModalOpen = true
					}
				})
			},
		)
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
					vcomp.StatusPill("已连接", t.Success, t.SuccessSoft, true)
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
			ui.Text(nodeSub).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)

			ui.Row().Gap(10).PadY(2).Items(ui.Center).Children(func() {
				if st.Running {
					if vcomp.Button("断开连接").Danger().Clicked() && act.OnToggleConnect != nil {
						act.OnToggleConnect()
					}
				} else {
					if vcomp.Button("一键连接").Clicked() && act.OnToggleConnect != nil {
						act.OnToggleConnect()
					}
				}
				ui.Text("↓ " + theme.FormatRate(st.DownloadRateBps)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Weight(gfx.WeightSemibold).Color(t.ChartDownload)
				ui.Text("↑ " + theme.FormatRate(st.UploadRateBps)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Weight(gfx.WeightSemibold).Color(t.ChartUpload)
			})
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

		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			if vcomp.Button("全部测速").Secondary().Clicked() && act.OnPingAll != nil {
				filtered := filterProfiles(snap.Profiles, state.SelectedGroupID, state.SearchQuery)
				ids := make([]int64, 0, len(filtered))
				for _, p := range filtered {
					ids = append(ids, p.ID)
				}
				act.OnPingAll(ids)
			}
			if vcomp.Button("剪贴板导入").Secondary().Clicked() && act.OnImportClipboard != nil {
				act.OnImportClipboard(defaultGroupID(state, snap))
			}
			if vcomp.Button("导入节点").Clicked() {
				state.ImportModalOpen = true
			}
		})
	})

	// Search & View Toggle Row
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(10).Children(func() {
		ui.TextField(&state.SearchQuery, "筛选节点", "按节点名称、协议或服务器地址筛选...").Width(320)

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
			ui.Text("TCP 延迟").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(84)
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
			Description: "支持每行一条 VLESS / VMess / Trojan / Shadowsocks / Hysteria2 / TUIC / SOCKS5 链接，或 Base64 编码订阅内容。",
			Width:       560,
		},
		func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.TextArea(&state.ImportText, "分享链接", "粘贴 vless://...、vmess://...、trojan://... 或 Base64 订阅内容").FillWidth().Height(150)
			})
		},
		func() {
			if vcomp.Button("取消").Ghost().Clicked() {
				open = false
			}
			if vcomp.Button("立即导入").Clicked() {
				if act.OnImport != nil && strings.TrimSpace(state.ImportText) != "" {
					act.OnImport(defaultGroupID(state, snap), state.ImportText)
					state.ImportText = ""
					open = false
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
			Description: "编辑基础连接参数或直接查看编译后的 sing-box 1.12 运行配置 JSON。",
			Size:        460,
		},
		func() {
			ui.Column().FillWidth().Gap(14).Children(func() {
				// Tab selector: 表单编辑 vs sing-box JSON
				ui.Row().Gap(8).Children(func() {
					if state.InspectorTab == 0 {
						vcomp.Button("表单编辑").Small()
						if vcomp.Button("sing-box JSON").Secondary().Small().Clicked() {
							state.InspectorTab = 1
							loadPreviewJSON(state, act)
						}
					} else {
						if vcomp.Button("表单编辑").Secondary().Small().Clicked() {
							state.InspectorTab = 0
						}
						vcomp.Button("sing-box JSON").Small()
					}
				})

				if state.InspectorTab == 0 {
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

						ui.Text("协议出站参数 (JSON)").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
						ui.TextArea(&state.EditConfigJSON, "协议参数", "{}").FillWidth().Height(190)
					})
				} else {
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
			if vcomp.Button("删除节点").Danger().Small().Clicked() {
				if act.OnDelete != nil && state.EditingID > 0 {
					act.OnDelete(state.EditingID)
					open = false
				}
			}
			if vcomp.Button("保存修改").Small().Clicked() {
				if act.OnSave != nil && state.EditingID > 0 {
					port, _ := strconv.Atoi(strings.TrimSpace(state.EditPort))
					if port <= 0 {
						port = 443
					}
					var orig storage.Profile
					for _, p := range snap.Profiles {
						if p.ID == state.EditingID {
							orig = p
							break
						}
					}
					orig.Name = strings.TrimSpace(state.EditName)
					orig.Address = strings.TrimSpace(state.EditAddress)
					orig.Port = port
					orig.ConfigJSON = state.EditConfigJSON
					act.OnSave(orig)
					state.PreviewLoadedID = 0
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
