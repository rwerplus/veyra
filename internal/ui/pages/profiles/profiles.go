package profiles

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"vthrone/internal/storage"
	"vthrone/internal/store"
	vcomp "vthrone/internal/ui/components"
	"vthrone/internal/ui/theme"
)

// Actions defines callbacks invoked by the Profiles page.
type Actions struct {
	OnImport          func(groupID int64, raw string)
	OnImportClipboard func(groupID int64)
	OnConnect         func(profileID int64)
	OnDisconnect      func()
	OnSave            func(p storage.Profile)
	OnDelete          func(profileID int64)
	OnPreviewJSON     func(profileID int64) (string, error)
}

// State holds transient UI state for filtering, view mode, and the edit drawer.
type State struct {
	ImportInput     string
	SearchQuery     string
	SelectedGroupID int64 // 0 = All groups
	TableMode       bool

	DrawerOpen  bool
	DrawerTab   string // "form" | "json"
	Editing     storage.Profile
	EditPortStr string
	PreviewJSON string
	PreviewErr  string
}

// View renders the Profiles workspace with import bar, group pills, Card/Table view, and edit drawer.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	if state.DrawerTab == "" {
		state.DrawerTab = "form"
	}

	targetGroupID := state.SelectedGroupID
	if targetGroupID <= 0 && len(snap.Groups) > 0 {
		targetGroupID = snap.Groups[0].ID
	}

	ui.Column().FillWidth().Gap(16).Children(func() {
		// 1. Import Share Link / Subscription Bar
		vcomp.SectionCard(
			"Import Profiles",
			"Paste VLESS, VMess, Shadowsocks, Trojan, Hysteria2, TUIC, SOCKS, HTTP URIs or Base64 subscriptions",
			t,
			func() {
				if ui.Button("Paste Clipboard").Outline().Clicked() && act.OnImportClipboard != nil {
					act.OnImportClipboard(targetGroupID)
				}
			},
			func() {
				ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.TextField(&state.ImportInput, "Import URI", "vless://... or ss://... or base64 subscription").Grow(1)
					if ui.Button("Import URI").Primary().Clicked() {
						raw := strings.TrimSpace(state.ImportInput)
						if raw != "" && act.OnImport != nil {
							act.OnImport(targetGroupID, raw)
							state.ImportInput = ""
						}
					}
				})
			},
		)

		// 2. Group Tabs + Filter + View Mode Bar
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(12).Children(func() {
			// Group Pills
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				renderGroupPill("All", state.SelectedGroupID == 0, t, func() {
					state.SelectedGroupID = 0
				})
				for _, g := range snap.Groups {
					gCopy := g
					renderGroupPill(gCopy.Name, state.SelectedGroupID == gCopy.ID, t, func() {
						state.SelectedGroupID = gCopy.ID
					})
				}
			})

			// Search + Card/Table segmented switch
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.TextField(&state.SearchQuery, "Filter Nodes", "Filter by name, protocol, host...").Width(220)

				cardBtn := ui.Button("Cards").Small()
				if !state.TableMode {
					cardBtn = cardBtn.Primary()
				} else {
					cardBtn = cardBtn.Outline()
				}
				if cardBtn.Clicked() {
					state.TableMode = false
				}

				tableBtn := ui.Button("Table").Small()
				if state.TableMode {
					tableBtn = tableBtn.Primary()
				} else {
					tableBtn = tableBtn.Outline()
				}
				if tableBtn.Clicked() {
					state.TableMode = true
				}
			})
		})

		// 3. Filter Profiles
		filtered := filterProfiles(snap.Profiles, state.SelectedGroupID, state.SearchQuery)
		if len(filtered) == 0 {
			vcomp.EmptyState(
				"No matching profiles",
				"Paste a share URI above or click Paste Clipboard to add your first proxy node.",
				t,
				nil,
			)
		} else if state.TableMode {
			renderTableView(filtered, snap, state, t, act)
		} else {
			renderCardGrid(filtered, snap, state, t, act)
		}
	})

	// 4. Slide-out Right Drawer for Node Inspection & Sing-Box JSON Preview
	open := state.DrawerOpen
	ui.Drawer(
		&open,
		"Profile Inspector",
		ui.DrawerSpec{
			Size:        460,
			Description: fmt.Sprintf("#%d  •  %s", state.Editing.ID, strings.ToUpper(state.Editing.Protocol)),
		},
		func() {
			ui.Column().FillWidth().Gap(14).Children(func() {
				// Form / JSON Preview Tabs
				ui.Row().Gap(8).Children(func() {
					formBtn := ui.Button("Form Editor").Small()
					if state.DrawerTab == "form" {
						formBtn = formBtn.Primary()
					} else {
						formBtn = formBtn.Outline()
					}
					if formBtn.Clicked() {
						state.DrawerTab = "form"
					}

					jsonBtn := ui.Button("sing-box JSON").Small()
					if state.DrawerTab == "json" {
						jsonBtn = jsonBtn.Primary()
					} else {
						jsonBtn = jsonBtn.Outline()
					}
					if jsonBtn.Clicked() {
						state.DrawerTab = "json"
						if act.OnPreviewJSON != nil && state.Editing.ID > 0 {
							raw, err := act.OnPreviewJSON(state.Editing.ID)
							if err != nil {
								state.PreviewErr = err.Error()
								state.PreviewJSON = ""
							} else {
								state.PreviewErr = ""
								state.PreviewJSON = raw
							}
						}
					}
				})

				if state.DrawerTab == "json" {
					if state.PreviewErr != "" {
						ui.Text("Compile error: "+state.PreviewErr).FontSize(12).Color(t.Danger)
					} else {
						ui.Text("Compiled outbound + routing configuration verified by sing-box:").FontSize(12).Color(t.TextSecondary)
						ui.Column().FillWidth().PadY(12).PadX(14).Radius(10).
							Background(t.BgCanvas).Border(1, t.Border).Children(func() {
							ui.Text(state.PreviewJSON).FontSize(11).Mono().Color(t.TextPrimary)
						})
					}
				} else {
					ui.Column().FillWidth().Gap(12).Children(func() {
						ui.Text("Node Name").FontSize(12).Weight(gfx.WeightMedium).Color(t.TextSecondary)
						ui.TextField(&state.Editing.Name, "Profile Name", "Node name").FillWidth()

						ui.Text("Server Address").FontSize(12).Weight(gfx.WeightMedium).Color(t.TextSecondary)
						ui.TextField(&state.Editing.Address, "Server Address", "example.com").FillWidth()

						ui.Text("Server Port").FontSize(12).Weight(gfx.WeightMedium).Color(t.TextSecondary)
						ui.TextField(&state.EditPortStr, "Server Port", "443").FillWidth()

						ui.Text("Protocol & Raw Config JSON").FontSize(12).Weight(gfx.WeightMedium).Color(t.TextSecondary)
						ui.TextArea(&state.Editing.ConfigJSON, "Config JSON", "{}").FillWidth().Height(150)
					})
				}
			})
		},
		func() {
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(8).Children(func() {
				if ui.Button("Delete").Danger().Clicked() && act.OnDelete != nil && state.Editing.ID > 0 {
					act.OnDelete(state.Editing.ID)
					open = false
				}

				ui.Row().Gap(8).Children(func() {
					if ui.Button("Connect").Outline().Clicked() && act.OnConnect != nil && state.Editing.ID > 0 {
						act.OnConnect(state.Editing.ID)
					}
					if ui.Button("Save Changes").Primary().Clicked() {
						if port, err := strconv.Atoi(strings.TrimSpace(state.EditPortStr)); err == nil && port > 0 && port <= 65535 {
							state.Editing.Port = port
						}
						if act.OnSave != nil {
							act.OnSave(state.Editing)
						}
						open = false
					}
				})
			})
		},
	)
	state.DrawerOpen = open
}

func openDrawer(state *State, p storage.Profile, act Actions) {
	state.Editing = p
	state.EditPortStr = strconv.Itoa(p.Port)
	state.DrawerTab = "form"
	state.PreviewJSON = ""
	state.PreviewErr = ""
	state.DrawerOpen = true
	if act.OnPreviewJSON != nil && p.ID > 0 {
		if raw, err := act.OnPreviewJSON(p.ID); err == nil {
			state.PreviewJSON = raw
		}
	}
}

func renderGroupPill(label string, active bool, t theme.Tokens, onClick func()) {
	bg := t.BgCard
	fg := t.TextSecondary
	border := t.Border
	if active {
		bg = t.AccentSoft
		fg = t.AccentStrong
		border = t.Accent.WithAlpha(0.55)
	}
	b := ui.Row().Items(ui.Center).PadY(6).PadX(12).Radius(999).Background(bg).Border(1, border)
	vcomp.Interactive(b, "Group "+label, t, onClick).Children(func() {
		ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(fg)
	})
}

func renderCardGrid(list []storage.Profile, snap store.Snapshot, state *State, t theme.Tokens, act Actions) {
	ui.Grid(265).FillWidth().Gap(12).Children(func() {
		for _, p := range list {
			pCopy := p
			ui.Key(fmt.Sprintf("card-%d", pCopy.ID))
			isActive := snap.Status.Running && snap.Status.ActiveProfileID == pCopy.ID
			cardBg := t.BgCard
			cardBorder := t.Border
			if isActive {
				cardBg = t.BgHeroActive
				cardBorder = t.Success.WithAlpha(0.55)
			}

			ui.Column().Gap(10).PadY(15).PadX(16).Radius(13).Background(cardBg).Border(1, cardBorder).Children(func() {
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(8).Children(func() {
					vcomp.ProtocolBadge(pCopy.Protocol, t)
					if isActive {
						vcomp.StatusPill("Connected", t.Success, t.SuccessSoft, true)
					} else {
						vcomp.LatencyBadge(pCopy.LatencyMs, t)
					}
				})

				ui.Column().Gap(3).Children(func() {
					ui.Text(pCopy.Name).FontSize(14).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
					ui.Text(fmt.Sprintf("%s:%d", pCopy.Address, pCopy.Port)).FontSize(11).Mono().Color(t.TextSecondary)
				})

				vcomp.HairlineH(t)

				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(8).Children(func() {
					if isActive {
						if ui.Button("Disconnect").Danger().Small().Clicked() && act.OnDisconnect != nil {
							act.OnDisconnect()
						}
					} else {
						if ui.Button("Connect").Primary().Small().Clicked() && act.OnConnect != nil {
							act.OnConnect(pCopy.ID)
						}
					}
					if ui.Button("Inspect").Ghost().Small().Clicked() {
						openDrawer(state, pCopy, act)
					}
				})
			})
		}
	})
}

func renderTableView(list []storage.Profile, snap store.Snapshot, state *State, t theme.Tokens, act Actions) {
	ui.Column().FillWidth().Radius(13).Background(t.BgCard).Border(1, t.Border).Children(func() {
		// Table Header
		ui.Row().FillWidth().Items(ui.Center).Gap(12).PadY(10).PadX(16).Background(t.BgSubtle).Children(func() {
			ui.Text("PROTOCOL").FontSize(11).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(84)
			ui.Text("PROFILE NAME").FontSize(11).Weight(gfx.WeightSemibold).Color(t.TextMuted).Grow(2)
			ui.Text("ENDPOINT").FontSize(11).Weight(gfx.WeightSemibold).Color(t.TextMuted).Grow(2)
			ui.Text("LATENCY").FontSize(11).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(90)
			ui.Text("ACTIONS").FontSize(11).Weight(gfx.WeightSemibold).Color(t.TextMuted).Width(150)
		})

		for _, p := range list {
			pCopy := p
			ui.Key(fmt.Sprintf("row-%d", pCopy.ID))
			isActive := snap.Status.Running && snap.Status.ActiveProfileID == pCopy.ID
			vcomp.HairlineH(t)
			rowBg := t.BgCard
			if isActive {
				rowBg = t.SuccessSoft
			}
			ui.Row().FillWidth().Items(ui.Center).Gap(12).PadY(10).PadX(16).Background(rowBg).Children(func() {
				ui.Row().Width(84).Children(func() {
					vcomp.ProtocolBadge(pCopy.Protocol, t)
				})
				ui.Text(pCopy.Name).FontSize(13).Weight(gfx.WeightMedium).Color(t.TextPrimary).Grow(2)
				ui.Text(fmt.Sprintf("%s:%d", pCopy.Address, pCopy.Port)).FontSize(12).Mono().Color(t.TextSecondary).Grow(2)
				ui.Row().Width(90).Children(func() {
					vcomp.LatencyBadge(pCopy.LatencyMs, t)
				})
				ui.Row().Width(150).Gap(6).Items(ui.Center).Children(func() {
					if isActive {
						if ui.Button("Stop").Danger().Small().Clicked() && act.OnDisconnect != nil {
							act.OnDisconnect()
						}
					} else {
						if ui.Button("Connect").Primary().Small().Clicked() && act.OnConnect != nil {
							act.OnConnect(pCopy.ID)
						}
					}
					if ui.Button("Inspect").Outline().Small().Clicked() {
						openDrawer(state, pCopy, act)
					}
				})
			})
		}
	})
}

func filterProfiles(all []storage.Profile, groupID int64, query string) []storage.Profile {
	q := strings.ToLower(strings.TrimSpace(query))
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
