package subscriptions

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 订阅管理 page.
type Actions struct {
	OnSaveGroup   func(g storage.Group) bool
	OnDeleteGroup func(id int64)
	OnUpdateSub   func(groupID int64)
	OnUpdateAll   func()
}

// State holds persistent modal & form state for 订阅管理.
type State struct {
	AddModalOpen  bool
	NewName       string
	NewURL        string
	NewInterval   string
	NewUseProxy   bool
	Editing       storage.Group
	DeletePending int64
}

// View renders the Chinese 订阅管理 page with subscription cards, traffic quota bars,
// auto-update toggles, and remote subscription sync.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	// Top Action Bar
	vcomp.SectionCard(
		"订阅与节点分组",
		fmt.Sprintf("共 %d 个分组，管理远程订阅链接、流量配额与定时拉取策略。", len(snap.Groups)),
		t,
		func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if vcomp.Button("全部更新订阅").Secondary().Clicked() && act.OnUpdateAll != nil {
					act.OnUpdateAll()
				}
				if vcomp.Button("添加订阅 / 分组").Clicked() {
					state.Editing = storage.Group{}
					state.NewUseProxy = false
					state.NewName = ""
					state.NewURL = ""
					state.NewInterval = "360"
					state.AddModalOpen = true
				}
			})
		},
		func() {
			ui.Column().FillWidth().Gap(12).Children(func() {
				for _, g := range snap.Groups {
					renderGroupCard(state, g, snap, t, act)
				}
			})
		},
	)

	// Add Subscription Modal
	open := state.AddModalOpen
	ui.Modal(
		&open,
		func() string {
			if state.Editing.ID > 0 {
				return "编辑订阅或分组"
			}
			return "添加订阅或节点分组"
		}(),
		ui.ModalSpec{
			Description: "订阅地址仅支持 HTTPS，留空创建本地分组。",
			Width:       520,
		},
		func() {
			ui.Column().FillWidth().Gap(12).Children(func() {
				ui.Column().FillWidth().Gap(5).Children(func() {
					ui.Text("分组名称").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
					ui.TextField(&state.NewName, "分组名称", "例如：主力专线 / 自建节点").FillWidth()
				})
				ui.Column().FillWidth().Gap(5).Children(func() {
					ui.Text("订阅链接 (可选)").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
					ui.TextField(&state.NewURL, "订阅链接", "https://example.com/api/v1/client/subscribe?token=...").FillWidth()
				})
				ui.Column().FillWidth().Gap(5).Children(func() {
					ui.Text("自动更新间隔（分钟，0 为手动）").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
					ui.TextField(&state.NewInterval, "自动更新间隔", "360").Width(160)
				})
				vcomp.Switch(&state.NewUseProxy, "通过当前代理更新订阅", t)
				if snap.LastError != "" {
					ui.Wrap(snap.LastError).FillWidth().Color(t.Danger)
				}
			})
		},
		func() {
			if vcomp.Button("取消").Ghost().Clicked() {
				open = false
			}
			if vcomp.Button("保存分组").Clicked() {
				name := strings.TrimSpace(state.NewName)
				interval, e := strconv.Atoi(strings.TrimSpace(state.NewInterval))
				if name != "" && e == nil && interval >= 0 && interval <= 10080 && act.OnSaveGroup != nil {
					g := state.Editing
					g.Name = name
					g.SubURL = strings.TrimSpace(state.NewURL)
					g.Type = "normal"
					g.SubAutoUpdateMin = 0
					g.SubUseProxy = false
					if g.SubURL != "" {
						g.Type = "subscription"
						g.SubAutoUpdateMin = interval
						g.SubUseProxy = state.NewUseProxy
					}
					if act.OnSaveGroup(g) {
						open = false
					}
				}
			}
		},
	)
	state.AddModalOpen = open
	if state.DeletePending > 0 {
		show := true
		ui.Modal(&show, "确认删除分组", ui.ModalSpec{Width: 400, Description: "将删除该分组及其节点。运行中或被引用的节点会被保护。"}, func() {}, func() {
			if vcomp.Button("取消删除").Clicked() {
				show = false
			}
			if vcomp.Button("确认删除").Danger().Clicked() && act.OnDeleteGroup != nil {
				act.OnDeleteGroup(state.DeletePending)
				show = false
			}
		})
		if !show {
			state.DeletePending = 0
		}
	}
}

func renderGroupCard(state *State, g storage.Group, snap store.Snapshot, t theme.Tokens, act Actions) {
	nodeCount := 0
	for _, p := range snap.Profiles {
		if p.GroupID == g.ID {
			nodeCount++
		}
	}
	isSub := g.Type == "subscription" || strings.TrimSpace(g.SubURL) != ""
	used, total, expire := parseSubUserinfo(g.SubUserinfoRaw)

	ui.Column().FillWidth().Gap(10).PadY(14).PadX(16).Radius(10).
		Background(t.BgCardElevated).Border(1, t.Border).Children(func() {
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(12).Children(func() {
			ui.Column().Gap(4).Grow(1).Children(func() {
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(g.Name).FontSize(ui.PageTheme().Metrics.ScaledText(14)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
					if isSub {
						vcomp.StatusPill("远程订阅", t.AccentStrong, t.AccentSoft, false)
					} else {
						vcomp.StatusPill("本地分组", t.TextSecondary, t.BgSubtle, false)
					}
					vcomp.StatusPill(fmt.Sprintf("%d 个节点", nodeCount), t.Success, t.SuccessSoft, false)
				})
				if g.SubURL != "" {
					label := "订阅地址已隐藏"
					if u, err := url.Parse(g.SubURL); err == nil && u.Hostname() != "" {
						label = u.Hostname() + " · 订阅凭据已隐藏"
					}
					ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
				} else {
					ui.Text("手动导入或自定义创建的本地节点分组").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
				}
			})

			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.Key(fmt.Sprintf("sub-act-%d", g.ID))
				if vcomp.Button("编辑").Small().Secondary().Clicked() {
					state.Editing = g
					state.NewName = g.Name
					state.NewURL = g.SubURL
					state.NewInterval = strconv.Itoa(g.SubAutoUpdateMin)
					state.NewUseProxy = g.SubUseProxy
					state.AddModalOpen = true
				}
				if isSub {
					if vcomp.Button("立即更新").Secondary().Small().Clicked() && act.OnUpdateSub != nil {
						act.OnUpdateSub(g.ID)
					}
				}
				if len(snap.Groups) > 1 {
					if vcomp.Button("删除").Danger().Small().Clicked() && act.OnDeleteGroup != nil {
						if snap.Settings.SkipDeleteConfirm {
							act.OnDeleteGroup(g.ID)
						} else {
							state.DeletePending = g.ID
						}
					}
				}
			})
		})

		// Traffic Progress Bar if subscription-userinfo is present
		if total > 0 {
			ratio := float32(used) / float32(total)
			if ratio > 1 {
				ratio = 1
			}
			ui.Column().FillWidth().Gap(6).Children(func() {
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
					ui.Text(fmt.Sprintf("已用流量 %s / %s", theme.FormatBytes(used), theme.FormatBytes(total))).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextSecondary)
					if expire > 0 {
						ui.Text("到期: " + time.Unix(expire, 0).Format("2006-01-02")).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
					}
				})
				ui.Progress(ratio).FillWidth()
			})
		}

		// Footer Metadata
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
			lastSync := "尚未同步"
			if g.SubLastUpdatedAt > 0 {
				lastSync = "上次更新: " + time.Unix(g.SubLastUpdatedAt, 0).Format("2006-01-02 15:04")
			}
			ui.Text(lastSync).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
			autoTxt := "手动更新"
			if g.SubAutoUpdateMin > 0 {
				autoTxt = fmt.Sprintf("每 %d 分钟自动更新", g.SubAutoUpdateMin)
			}
			ui.Text(autoTxt).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
		})
	})
}

func parseSubUserinfo(raw string) (used int64, total int64, expire int64) {
	if strings.TrimSpace(raw) == "" {
		return 0, 0, 0
	}
	var up, down int64
	for _, part := range strings.Split(raw, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		v, _ := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "upload":
			up = v
		case "download":
			down = v
		case "total":
			total = v
		case "expire":
			expire = v
		}
	}
	return up + down, total, expire
}
