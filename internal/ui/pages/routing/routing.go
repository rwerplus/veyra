package routing

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/api"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Actions defines callbacks for the 路由规则 page.
type Actions struct {
	OnSelectRouting func(id int64)
	OnToggleAdBlock func(on bool)
	OnSaveRule      func(rule storage.RoutingRule)
	OnDeleteRule    func(id int64)
	OnTestRule      func(target string) (*api.TestRuleResp, error)
}

// State holds persistent form and tester state for 路由规则.
type State struct {
	TestTarget         string
	TestResult         *api.TestRuleResp
	TestError          string
	TestPolicyRevision int64
	TestRoutingID      int64

	AddModalOpen  bool
	NewRuleName   string
	NewRuleDomain string
	NewRuleCIDR   string
	NewRuleAction string // "proxy" | "direct" | "block"

	AdBlockSwitch bool
}

// View renders the Chinese 路由规则 page with routing presets, rule CRUD,
// live rule tester, Parallel DNS status, and Proxy Chain overview.
func View(state *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	if state.TestResult != nil && (state.TestPolicyRevision != snap.Policy.Revision || state.TestRoutingID != snap.Settings.ActiveRoutingID) {
		state.TestResult = nil
	}
	if state.NewRuleAction == "" {
		state.NewRuleAction = "proxy"
	}

	// 1. Routing Presets + AdBlock Quick Toggle
	vcomp.SectionCard(
		"路由分流方案",
		"",
		t,
		func() {
			ui.Row().Gap(10).Items(ui.Center).Children(func() {
				state.AdBlockSwitch = snap.Settings.AdBlockEnabled
				vcomp.Switch(&state.AdBlockSwitch, "广告拦截", t)
				if state.AdBlockSwitch != snap.Settings.AdBlockEnabled && act.OnToggleAdBlock != nil {
					act.OnToggleAdBlock(state.AdBlockSwitch)
				}
			})
		},
		func() {
			ui.Row().FillWidth().Gap(12).Children(func() {
				for _, rp := range snap.RoutingProfiles {
					rpCopy := rp
					isActive := snap.Settings.ActiveRoutingID == rpCopy.ID
					border := t.Border
					bg := t.BgCardElevated
					if isActive {
						border = t.Accent
						bg = t.AccentSoft
					}
					card := ui.Column().Grow(1).Gap(6).PadY(12).PadX(14).Radius(10).
						Background(bg).Border(1, border)
					vcomp.Interactive(card, fmt.Sprintf("rp-%d", rpCopy.ID), t, func() {
						if act.OnSelectRouting != nil {
							act.OnSelectRouting(rpCopy.ID)
						}
					}).Children(func() {
						ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
							ui.Text(rpCopy.Name).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
							vcomp.ActionBadge(rpCopy.FinalOutbound, t)
						})
						ui.Text("默认兜底出口: " + rpCopy.FinalOutbound).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextSecondary)
					})
				}
			})
		},
	)

	// 2. Live Rule Tester (规则测试器)
	vcomp.SectionCard(
		"实时规则测试器",
		"",
		t,
		nil,
		func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
					ui.TextField(&state.TestTarget, "测试目标", "输入域名或 IP，例如 chatgpt.com 或 192.168.1.1").Grow(1)
					if vcomp.Button("测试匹配").Clicked() && act.OnTestRule != nil {
						res, err := act.OnTestRule(state.TestTarget)
						if err != nil {
							state.TestError = err.Error()
							state.TestResult = nil
						} else {
							state.TestError = ""
							state.TestResult = res
							state.TestPolicyRevision = snap.Policy.Revision
							state.TestRoutingID = snap.Settings.ActiveRoutingID
						}
					}
				})
				if state.TestError != "" {
					vcomp.StatusPill(state.TestError, t.Danger, t.DangerSoft, true)
				}
				if state.TestResult != nil {
					ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(10).PadX(14).Radius(9).
						Background(t.BgCardElevated).Border(1, t.Border).Children(func() {
						ui.Column().Gap(3).Children(func() {
							ui.Text("命中规则: " + state.TestResult.MatchedRule).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
							ui.Text(state.TestResult.Reason).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextSecondary)
						})
						label := state.TestResult.Action
						for _, g := range snap.Policy.Groups {
							if label == "group:"+g.ID {
								label = g.Name
							}
						}
						vcomp.ActionBadge(label, t)
					})
				}
			})
		},
	)

	// 3. Routing Rules Table (Ordered CRUD)
	vcomp.SectionCard(
		"自定义分流规则",
		fmt.Sprintf("%d 条规则", len(snap.RoutingRules)),
		t,
		func() {
			if vcomp.Button("新增规则").Small().Clicked() {
				state.NewRuleName = ""
				state.NewRuleDomain = ""
				state.NewRuleCIDR = ""
				state.NewRuleAction = "proxy"
				state.AddModalOpen = true
			}
		},
		func() {
			if len(snap.RoutingRules) == 0 {
				ui.Text("当前路由方案暂无显式规则，所有流量将直接使用默认兜底出口。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
				return
			}
			ui.Column().FillWidth().Gap(8).Children(func() {
				for _, rule := range snap.RoutingRules {
					rCopy := rule
					ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Gap(12).PadY(10).PadX(14).Radius(9).
						Background(t.BgCardElevated).Border(1, t.BorderSubtle).Children(func() {
						ui.Column().Grow(1).Gap(3).Children(func() {
							ui.Row().Gap(8).Items(ui.Center).Children(func() {
								ui.Text(rCopy.Name).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
								vcomp.ActionBadge(rCopy.Action, t)
								if !rCopy.Enabled {
									vcomp.StatusPill("已停用", t.TextMuted, t.BgSubtle, false)
								}
							})
							ui.Text(summarizeRuleConditions(rCopy)).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Mono().Color(t.TextSecondary)
						})

						ui.Row().Gap(6).Items(ui.Center).Children(func() {
							ui.Key(fmt.Sprintf("rule-%d", rCopy.ID))
							toggleLabel := "停用"
							if !rCopy.Enabled {
								toggleLabel = "启用"
							}
							if vcomp.Button(toggleLabel).Secondary().Small().Clicked() && act.OnSaveRule != nil {
								rCopy.Enabled = !rCopy.Enabled
								act.OnSaveRule(rCopy)
							}
							if vcomp.Button("删除").Ghost().Small().Clicked() && act.OnDeleteRule != nil {
								act.OnDeleteRule(rCopy.ID)
							}
						})
					})
				}
			})
		},
	)

	// 4. Parallel DNS & Proxy Chain Info Row
	ui.Row().FillWidth().Gap(14).Children(func() {
		ui.Column().Grow(1).Gap(8).PadY(14).PadX(16).Radius(12).Background(t.BgCard).Border(1, t.Border).Children(func() {
			ui.Text("Parallel DNS 并发解析").FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
			ui.Text("远程 DoH：https://1.1.1.1/dns-query · 直连 DNS：223.5.5.5").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextSecondary)
			leakText := "DNS 防泄漏保护已开启（sing-box 独立路由分流解析）"
			if !snap.Settings.DNSLeakProtect {
				leakText = "DNS 防泄漏保护当前已关闭"
			}
			ui.Text(leakText).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
		})

		ui.Column().Grow(1).Gap(8).PadY(14).PadX(16).Radius(12).Background(t.BgCard).Border(1, t.Border).Children(func() {
			ui.Text("代理链与出站拓扑").FontSize(ui.PageTheme().Metrics.ScaledText(13)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
			activeName := "待机节点"
			if snap.Status.ActiveName != "" {
				activeName = snap.Status.ActiveName
			}
			ui.Text(fmt.Sprintf("本地混合入站 (:%d)  →  规则路由引擎  →  %s", snap.Status.MixedPort, activeName)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.AccentStrong)
			ui.Text("支持在节点配置 JSON 中指定 detour 字段实现多跳链式代理。").FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
		})
	})

	// 5. Add Rule Modal
	open := state.AddModalOpen
	ui.Modal(
		&open,
		"新增路由规则",
		ui.ModalSpec{
			Description: "域名后缀与 IP CIDR 支持逗号分隔，满足条件后自动按所选动作路由。",
			Width:       520,
		},
		func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.Text("规则名称").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
				ui.TextField(&state.NewRuleName, "规则名称", "例如：工作域名直连 / 流媒体代理").FillWidth()

				ui.Text("域名后缀（逗号分隔）").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
				ui.TextField(&state.NewRuleDomain, "域名后缀", "example.com, internal.corp").FillWidth()

				ui.Text("IP 网段 CIDR（逗号分隔，可选）").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
				ui.TextField(&state.NewRuleCIDR, "IP网段", "10.0.0.0/8, 192.168.0.0/16").FillWidth()

				ui.Text("匹配动作").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
				ui.Row().Gap(8).Children(func() {
					renderActionChoice(state, "proxy", "走代理 (Proxy)")
					renderActionChoice(state, "direct", "直连 (Direct)")
					renderActionChoice(state, "block", "拦截 (Block)")
				})
			})
		},
		func() {
			if vcomp.Button("取消").Ghost().Clicked() {
				open = false
			}
			if vcomp.Button("保存规则").Clicked() {
				name := strings.TrimSpace(state.NewRuleName)
				if name != "" && act.OnSaveRule != nil {
					cond := storage.RoutingConditions{
						DomainSuffixes: splitCSV(state.NewRuleDomain),
						IPCIDRs:        splitCSV(state.NewRuleCIDR),
					}
					rawCond, _ := json.Marshal(cond)
					act.OnSaveRule(storage.RoutingRule{
						RoutingProfileID: snap.Settings.ActiveRoutingID,
						Name:             name,
						Enabled:          true,
						SortOrder:        len(snap.RoutingRules),
						ConditionsJSON:   string(rawCond),
						Action:           state.NewRuleAction,
					})
					open = false
				}
			}
		},
	)
	state.AddModalOpen = open
}

func renderActionChoice(state *State, action, label string) {
	if state.NewRuleAction == action {
		vcomp.Button(label).Small()
	} else if vcomp.Button(label).Secondary().Small().Clicked() {
		state.NewRuleAction = action
	}
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func summarizeRuleConditions(r storage.RoutingRule) string {
	c, err := r.ParseConditions()
	if err != nil {
		return r.ConditionsJSON
	}
	var parts []string
	if len(c.DomainSuffixes) > 0 {
		parts = append(parts, "后缀: "+strings.Join(c.DomainSuffixes, ", "))
	}
	if len(c.Domains) > 0 {
		parts = append(parts, "域名: "+strings.Join(c.Domains, ", "))
	}
	if len(c.DomainKeywords) > 0 {
		parts = append(parts, "关键词: "+strings.Join(c.DomainKeywords, ", "))
	}
	if len(c.IPCIDRs) > 0 {
		parts = append(parts, "IP: "+strings.Join(c.IPCIDRs, ", "))
	}
	if len(parts) == 0 {
		return "无匹配条件"
	}
	return strings.Join(parts, " · ")
}
