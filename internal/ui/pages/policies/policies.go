package policies

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/core/builder"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type Actions struct {
	OnSave  func(storage.PolicyDocument) bool
	Pending bool
}
type State struct {
	EditorOpen       bool
	Draft            string
	BaseRevision     int64
	EditError        string
	EditorSaving     bool
	GroupOpen        bool
	GroupDraft       storage.PolicyGroup
	GroupSearch      string
	GroupRevision    int64
	GroupTolerance   string
	GroupError       string
	GroupSaving      bool
	PendingDelete    string
	DeleteRevision   int64
	DeleteError      string
	DeleteSaving     bool
	ImportOpen       bool
	ImportJSON       string
	ImportCandidate  *storage.PolicyDocument
	ImportRows       []jsonPreviewRow
	ImportPage       int
	ImportDetail     int
	ImportDetailPage int
	ImportRevision   int64
	ImportError      string
	ImportSaving     bool
	FileStatus       string
}

func format(p storage.PolicyDocument) string {
	b, _ := json.MarshalIndent(p, "", "  ")
	return string(b)
}
func (s *State) openEditor(p storage.PolicyDocument) {
	s.Draft = format(p)
	s.BaseRevision = p.Revision
	s.EditError = ""
	s.EditorOpen = true
}

// materialize legacy values before clearing them (including a legacy selector default).
func editable(g storage.PolicyGroup) storage.PolicyGroup {
	refs, def := g.EffectiveOutbounds(), g.EffectiveDefault()
	g.Outbounds = refs
	g.DefaultOutbound = def
	g.Members = nil
	g.Selected = 0
	return g
}
func (s *State) openGroup(p storage.PolicyDocument, g *storage.PolicyGroup) {
	s.GroupOpen = true
	s.GroupRevision = p.Revision
	s.GroupDraft = storage.PolicyGroup{ID: fmt.Sprintf("g-%d", time.Now().UnixNano()), Type: "selector", Outbounds: []string{}}
	if g != nil {
		s.GroupDraft = editable(*g)
	}
	s.GroupSearch = ""
	s.GroupError = ""
	s.GroupTolerance = ""
	if s.GroupDraft.Tolerance != nil {
		s.GroupTolerance = strconv.FormatUint(uint64(*s.GroupDraft.Tolerance), 10)
	}
}
func (s *State) decode() (storage.PolicyDocument, error) {
	var p storage.PolicyDocument
	dec := json.NewDecoder(bytes.NewBufferString(s.Draft))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return p, fmt.Errorf("仅允许一个 JSON 文档")
	}
	if p.Revision != s.BaseRevision {
		return p, fmt.Errorf("revision 由系统维护，请勿修改")
	}
	return p, nil
}
func targetName(p storage.PolicyDocument, nodes []storage.Profile, ref string) string {
	switch ref {
	case "direct":
		return "直连"
	case "proxy":
		return "默认代理"
	case "block":
		return "拒绝"
	case "":
		return "未指定"
	}
	if id, ok := storage.ProfileTargetID(ref); ok {
		for _, n := range nodes {
			if n.ID == id {
				return n.Name
			}
		}
	}
	for _, g := range p.Groups {
		if ref == "group:"+g.ID {
			return g.Name
		}
	}
	return ref + "（缺失）"
}
func field(label, value string, t theme.Tokens) {
	if value == "" {
		value = "内核默认"
	}
	ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
		ui.Text(value).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextPrimary)
	})
}
func groupDetails(g storage.PolicyGroup, p storage.PolicyDocument, nodes []storage.Profile, t theme.Tokens) {
	field("ID", g.ID, t)
	field("tag", g.RuntimeTag(), t)
	field("type", g.Type, t)
	field("interrupt_exist_connections", strconv.FormatBool(g.InterruptExistingConnections), t)
	if g.Type == "selector" {
		def := g.EffectiveDefault()
		if def == "" {
			def = "首个成员"
		} else {
			def = targetName(p, nodes, def) + " · " + def
		}
		field("default", def, t)
	} else {
		field("url", g.URL, t)
		field("interval", g.Interval, t)
		tol := ""
		if g.Tolerance != nil {
			tol = fmt.Sprintf("%d ms", *g.Tolerance)
		}
		field("tolerance", tol, t)
		field("idle_timeout", g.IdleTimeout, t)
	}
}
func View(s *State, snap store.Snapshot, t theme.Tokens, act Actions) {
	p := snap.Policy
	vcomp.SectionCard("代理组", fmt.Sprintf("%d 个分组", len(p.Groups)), t, func() {
		ui.Row().Gap(6).Children(func() {
			if vcomp.Button("导入 JSON").Small().Secondary().Clicked() && !act.Pending {
				s.openImport(p)
			}
			if vcomp.Button("导出代理组").Small().Secondary().Clicked() && !act.Pending {
				s.exportGroups(p, snap.Profiles)
			}
			if vcomp.Button("导出覆写").Small().Secondary().Clicked() && !act.Pending {
				s.exportPolicy(p)
			}
			if vcomp.Button("新建代理组").Small().Clicked() && !act.Pending {
				s.openGroup(p, nil)
			}
		})
	}, func() {
		if s.FileStatus != "" {
			ui.Text(s.FileStatus).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
		}
		if len(p.Groups) == 0 {
			ui.Text("暂无代理组").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
		}
		for _, g := range p.Groups {
			ui.Column().FillWidth().Gap(8).Pad(12).Radius(8).Background(t.BgCardElevated).Border(1, t.Border).Children(func() {
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(g.Name).FontSize(ui.PageTheme().Metrics.ScaledText(15)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
						kind := "手动选择"
						if g.Type == "urltest" {
							kind = "自动测速"
						}
						vcomp.StatusPill(kind, t.AccentStrong, t.AccentSoft, false)
						if p.DefaultTarget == "group:"+g.ID {
							vcomp.StatusPill("默认出口", t.Success, t.SuccessSoft, false)
						}
					})
					ui.Row().Gap(6).Children(func() {
						ui.Key("policy-edit-" + g.ID)
						if vcomp.Button("编辑").Small().Secondary().Clicked() && !act.Pending {
							s.openGroup(p, &g)
						}
						ui.Key("policy-default-" + g.ID)
						if vcomp.Button("设为默认出口").Small().Ghost().Clicked() && !act.Pending && act.OnSave != nil {
							next := p.Clone()
							next.DefaultTarget = "group:" + g.ID
							act.OnSave(next)
						}
						ui.Key("policy-delete-" + g.ID)
						if vcomp.Button("删除").Small().Ghost().Clicked() && !act.Pending {
							s.PendingDelete = g.ID
							s.DeleteRevision = p.Revision
							s.DeleteError = ""
						}
					})
				})
				groupDetails(g, p, snap.Profiles, t)
				refs := g.EffectiveOutbounds()
				def := g.EffectiveDefault()
				if def == "" && len(refs) > 0 {
					def = refs[0]
				}
				for i, ref := range refs {
					ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Children(func() {
						ui.Text(fmt.Sprintf("%d. %s", i+1, targetName(p, snap.Profiles, ref))).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextPrimary)
						if g.Type == "selector" {
							if def == ref {
								vcomp.StatusPill("默认", t.Success, t.SuccessSoft, false)
							} else {
								ui.Key("policy-member-" + g.ID + "-" + ref)
								if vcomp.Button("设为默认").Small().Secondary().Clicked() && !act.Pending && act.OnSave != nil {
									next := p.Clone()
									for j := range next.Groups {
										if next.Groups[j].ID == g.ID {
											ng := editable(next.Groups[j])
											ng.DefaultOutbound = ref
											next.Groups[j] = ng
										}
									}
									act.OnSave(next)
								}
							}
						}
					})
				}
			})
		}
	})
	vcomp.SectionCard("自定义覆写", fmt.Sprintf("%d 条规则 · 版本 %d", len(p.Rules), p.Revision), t, func() {
		if vcomp.Button("在线编辑").Small().Clicked() && !act.Pending {
			s.openEditor(p)
		}
	}, func() {
		if len(p.Rules) == 0 {
			ui.Text("暂无自定义规则").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
		}
		for _, r := range p.Rules {
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(7).Children(func() {
				ui.Text(r.Kind + " · " + r.Value).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Mono().Color(t.TextPrimary)
				vcomp.StatusPill(targetName(p, snap.Profiles, r.Target), t.AccentStrong, t.AccentSoft, false)
			})
		}
	})
	s.editorModal(p, snap.Profiles, t, act)
	s.groupModal(p, snap.Profiles, t, act)
	s.deleteModal(p, t, act)
	s.importModal(p, snap.Profiles, t, act)
}
func (s *State) editorModal(p storage.PolicyDocument, nodes []storage.Profile, t theme.Tokens, act Actions) {
	open := s.EditorOpen
	ui.Modal(&open, "自定义覆写", ui.ModalSpec{Width: 720}, func() {
		ui.TextArea(&s.Draft, "覆写 JSON", "{}").FillWidth().Height(350)
		if p.Revision != s.BaseRevision {
			ui.Text("配置版本已变化，请重新打开；旧稿不会覆盖新配置。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
		if s.EditError != "" {
			ui.Text(s.EditError).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() && !s.EditorSaving {
			open = false
		}
		if vcomp.Button("校验").Secondary().Clicked() && !act.Pending {
			next, err := s.decode()
			if err == nil {
				_, err = builder.ValidatePolicy(next, nodes)
			}
			if err != nil {
				s.EditError = err.Error()
			} else {
				s.EditError = "校验通过"
			}
		}
		if vcomp.Button("保存并应用").Clicked() && !act.Pending && act.OnSave != nil {
			next, err := s.decode()
			if err == nil {
				next, err = builder.ValidatePolicy(next, nodes)
			}
			if err != nil {
				s.EditError = err.Error()
			} else if p.Revision != s.BaseRevision {
				s.EditError = "配置已变化，请重新打开"
			} else if act.OnSave(next) {
				s.EditorSaving = true
			}
		}
	})
	s.EditorOpen = open || s.EditorSaving
}
func (s *State) deleteModal(p storage.PolicyDocument, t theme.Tokens, act Actions) {
	open := s.PendingDelete != ""
	ui.Modal(&open, "删除代理组", ui.ModalSpec{Width: 440}, func() {
		ui.Text("删除代理组不会删除订阅节点；被其他组或规则引用时无法删除。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
		if p.DefaultTarget == "group:"+s.PendingDelete {
			ui.Text("该组为默认出口，删除后恢复系统默认出口。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
		}
		if s.DeleteError != "" {
			ui.Text(s.DeleteError).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() && !s.DeleteSaving {
			open = false
		}
		if vcomp.Button("删除").Danger().Clicked() && !act.Pending && act.OnSave != nil {
			if p.Revision != s.DeleteRevision {
				s.DeleteError = "配置已变化，请重新打开"
				return
			}
			next := p.Clone()
			for i, g := range next.Groups {
				if g.ID == s.PendingDelete {
					next.Groups = append(next.Groups[:i], next.Groups[i+1:]...)
					break
				}
			}
			if next.DefaultTarget == "group:"+s.PendingDelete {
				next.DefaultTarget = ""
			}
			if act.OnSave(next) {
				s.DeleteSaving = true
			}
		}
	})
	if !open && !s.DeleteSaving {
		s.PendingDelete = ""
	}
}
func (s *State) FinishSave(err error) {
	if s.EditorSaving {
		if err == nil {
			s.EditorOpen = false
		} else {
			s.EditError = err.Error()
		}
	}
	if s.GroupSaving {
		if err == nil {
			s.GroupOpen = false
		} else {
			s.GroupError = err.Error()
		}
	}
	if s.DeleteSaving {
		if err == nil {
			s.PendingDelete = ""
		} else {
			s.DeleteError = err.Error()
		}
	}
	if s.ImportSaving {
		if err == nil {
			s.ImportOpen = false
			s.ImportCandidate = nil
		} else {
			s.ImportError = err.Error()
		}
	}
	s.EditorSaving = false
	s.GroupSaving = false
	s.DeleteSaving = false
	s.ImportSaving = false
}
