package policies

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
	"veyra/internal/core/builder"
	"veyra/internal/storage"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type option struct{ ref, name, search string }

func allOptions(p storage.PolicyDocument, nodes []storage.Profile, exclude string) []option {
	opts := []option{{"direct", "直连", "direct"}, {"proxy", "默认代理", "proxy"}}
	for _, g := range p.Groups {
		if g.ID != exclude {
			opts = append(opts, option{"group:" + g.ID, g.Name + "（代理组）", g.RuntimeTag()})
		}
	}
	for _, n := range nodes {
		opts = append(opts, option{fmt.Sprintf("profile:%d", n.ID), n.Name, n.Protocol + " " + n.Address})
	}
	return opts
}
func containsRef(refs []string, ref string) bool {
	for _, r := range refs {
		if r == ref {
			return true
		}
	}
	return false
}
func (s *State) changeType(kind string) {
	if kind == s.GroupDraft.Type {
		return
	}
	s.GroupDraft.Type = kind
	if kind == "selector" {
		s.GroupDraft.URL = ""
		s.GroupDraft.Interval = ""
		s.GroupDraft.Tolerance = nil
		s.GroupTolerance = ""
		s.GroupDraft.IdleTimeout = ""
	} else {
		s.GroupDraft.DefaultOutbound = ""
	}
}
func (s *State) groupModal(p storage.PolicyDocument, nodes []storage.Profile, t theme.Tokens, act Actions) {
	open := s.GroupOpen
	g := &s.GroupDraft
	ui.Modal(&open, "代理组编辑", ui.ModalSpec{Width: 700}, func() {
		ui.Scroll().FillWidth().Height(470).Children(func() {
			field("ID", g.ID, t)
			ui.TextField(&g.Name, "显示名称", "代理组名称").FillWidth()
			ui.TextField(&g.Tag, "tag（留空自动生成）", "policy-"+g.ID).FillWidth()
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if g.Type == "selector" {
					vcomp.Button("手动选择 selector").Small()
				} else if vcomp.Button("手动选择 selector").Small().Secondary().Clicked() {
					s.changeType("selector")
				}
				if g.Type == "urltest" {
					vcomp.Button("自动测速 urltest").Small()
				} else if vcomp.Button("自动测速 urltest").Small().Secondary().Clicked() {
					s.changeType("urltest")
				}
			})
			if g.Type == "urltest" {
				ui.TextField(&g.URL, "url（测速地址）", "留空使用内核默认").FillWidth()
				ui.Row().FillWidth().Gap(8).Children(func() {
					ui.TextField(&g.Interval, "interval", "3m").FillWidth()
					ui.TextField(&s.GroupTolerance, "tolerance（ms）", "留空默认").FillWidth()
					ui.TextField(&g.IdleTimeout, "idle_timeout", "30m").FillWidth()
				})
			}
			vcomp.Switch(&g.InterruptExistingConnections, "切换时中断现有连接 (interrupt_exist_connections)", t)
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
				ui.Text(fmt.Sprintf("出站成员 outbounds (%d)", len(g.Outbounds))).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Color(t.TextPrimary)
				if g.Type == "selector" && vcomp.Button("默认：首个成员").Small().Ghost().Clicked() {
					g.DefaultOutbound = ""
				}
			})
			if g.Type == "selector" {
				def := g.DefaultOutbound
				if def == "" {
					def = "首个成员"
				} else {
					def = targetName(p, nodes, def)
				}
				field("default", def, t)
			}
			refs := append([]string(nil), g.Outbounds...)
			changed := false
			for i, ref := range refs {
				ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Children(func() {
					ui.Text(fmt.Sprintf("%d. %s", i+1, targetName(p, nodes, ref))).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextPrimary)
					ui.Row().Gap(5).Children(func() {
						if g.Type == "selector" {
							ui.Key("group-default-" + ref)
							if vcomp.Button("设为默认").Small().Ghost().Clicked() && !changed {
								g.DefaultOutbound = ref
							}
						}
						if i > 0 {
							ui.Key("group-up-" + ref)
							if vcomp.Button("↑").Small().Secondary().Clicked() && !changed {
								g.Outbounds[i-1], g.Outbounds[i] = g.Outbounds[i], g.Outbounds[i-1]
								changed = true
							}
						}
						if i < len(refs)-1 {
							ui.Key("group-down-" + ref)
							if vcomp.Button("↓").Small().Secondary().Clicked() && !changed {
								g.Outbounds[i], g.Outbounds[i+1] = g.Outbounds[i+1], g.Outbounds[i]
								changed = true
							}
						}
						ui.Key("group-remove-" + ref)
						if vcomp.Button("移除").Small().Ghost().Clicked() && !changed {
							g.Outbounds = append(g.Outbounds[:i], g.Outbounds[i+1:]...)
							if g.DefaultOutbound == ref {
								g.DefaultOutbound = ""
							}
							changed = true
						}
					})
				})
			}
			ui.TextField(&s.GroupSearch, "添加成员", "节点 / 代理组 / 地址").FillWidth()
			query := strings.ToLower(strings.TrimSpace(s.GroupSearch))
			for _, opt := range allOptions(p, nodes, g.ID) {
				if containsRef(g.Outbounds, opt.ref) || !strings.Contains(strings.ToLower(opt.name+" "+opt.search+" "+opt.ref), query) {
					continue
				}
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
					ui.Column().Gap(2).Children(func() {
						ui.Text(opt.name).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextPrimary)
						ui.Text(opt.search + " · " + opt.ref).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
					})
					ui.Key("group-add-" + opt.ref)
					if vcomp.Button("添加").Small().Secondary().Clicked() {
						g.Outbounds = append(g.Outbounds, opt.ref)
					}
				})
			}
		})
		if p.Revision != s.GroupRevision {
			ui.Text("配置版本已变化，请重新打开。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
		if s.GroupError != "" {
			ui.Text(s.GroupError).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() && !s.GroupSaving {
			open = false
		}
		if vcomp.Button("保存并应用").Clicked() && !act.Pending && act.OnSave != nil {
			if p.Revision != s.GroupRevision {
				s.GroupError = "配置已变化，请重新打开"
				return
			}
			next, err := s.groupCandidate(p, nodes)
			if err != nil {
				s.GroupError = err.Error()
				return
			}
			if act.OnSave(next) {
				s.GroupSaving = true
			}
		}
	})
	s.GroupOpen = open || s.GroupSaving
}
func (s *State) groupCandidate(p storage.PolicyDocument, nodes []storage.Profile) (storage.PolicyDocument, error) {
	g := s.GroupDraft
	g.Name = strings.TrimSpace(g.Name)
	g.Tag = strings.TrimSpace(g.Tag)
	g.URL = strings.TrimSpace(g.URL)
	g.Interval = strings.TrimSpace(g.Interval)
	g.IdleTimeout = strings.TrimSpace(g.IdleTimeout)
	g.Tolerance = nil
	if raw := strings.TrimSpace(s.GroupTolerance); g.Type == "urltest" && raw != "" {
		value, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return p, fmt.Errorf("tolerance 必须是 0–65535 的整数")
		}
		n := uint16(value)
		g.Tolerance = &n
	}
	g.Members = nil
	g.Selected = 0
	next := p.Clone()
	found := false
	for i := range next.Groups {
		if next.Groups[i].ID == g.ID {
			next.Groups[i] = g
			found = true
			break
		}
	}
	if !found {
		next.Groups = append(next.Groups, g)
	}
	return builder.ValidatePolicy(next, nodes)
}
