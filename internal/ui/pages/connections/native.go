package connections

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/ui"
	"veyra/internal/api"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type nativeAssignment struct {
	Open                        bool
	Connection                  api.ActiveConnection
	Targets                     api.NativeRuleTargets
	Kind, Target, Search, Error string
	Saving                      bool
}

func nativeChoices(c api.ActiveConnection) []struct{ kind, label, value string } {
	var out []struct{ kind, label, value string }
	if c.ProcessPath != "" {
		out = append(out, struct{ kind, label, value string }{"process_path", "应用路径", c.ProcessPath})
	}
	if c.ProcessName != "" {
		out = append(out, struct{ kind, label, value string }{"process_name", "应用名称", c.ProcessName})
	}
	if c.Domain != "" {
		out = append(out, struct{ kind, label, value string }{"domain", "域名", c.Domain})
	}
	if c.DestinationIP != "" {
		out = append(out, struct{ kind, label, value string }{"ip_cidr", "精确 IP", c.DestinationIP})
	}
	return out
}
func (s *State) beginNative(c api.ActiveConnection, act Actions) {
	if act.NativePending || act.OnNativeTargets == nil {
		return
	}
	n := nativeAssignment{Open: true, Connection: c}
	choices := nativeChoices(c)
	if len(choices) == 0 {
		n.Error = "核心未提供可以使用的连接元数据"
	} else {
		n.Kind = choices[0].kind
		targets, e := act.OnNativeTargets()
		if e != nil {
			n.Error = e.Error()
		} else {
			n.Targets = targets
		}
	}
	s.NativeAssignment = n
}
func (s *State) FinishNativeAssignment(err error) {
	n := &s.NativeAssignment
	n.Saving = false
	if err != nil {
		n.Error = err.Error()
	} else {
		n.Open = false
		n.Error = ""
	}
}
func (s *State) renderNative(snap store.Snapshot, t theme.Tokens, act Actions) {
	n := &s.NativeAssignment
	if !n.Open {
		return
	}
	open := n.Open
	ui.Modal(&open, "Mihomo 原生分流", ui.ModalSpec{Width: 630}, func() {
		ui.Wrap(n.Connection.Host).FillWidth().Color(t.TextPrimary)
		ui.Wrap("规则将置于原生路由优先级前端；确认应用会重启独立内核，现有连接将断开。失败时尝试恢复原配置。").FillWidth().Color(t.TextSecondary)
		for _, c := range nativeChoices(n.Connection) {
			choice := c
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				vcomp.ModeChoice(choice.label, n.Kind == choice.kind, n.Saving, t, func() { n.Kind = choice.kind })
				ui.Wrap(choice.value).Grow(1).Color(t.TextMuted)
			})
		}
		ui.TextField(&n.Search, "筛选真实节点或代理组", "").FillWidth()
		ui.Scroll().FillWidth().Height(200).Children(func() {
			for _, target := range n.Targets.Targets {
				v := target
				if !strings.Contains(strings.ToLower(v), strings.ToLower(n.Search)) {
					continue
				}
				ui.Key("native-assign-target-" + v)
				vcomp.ModeChoice(v, n.Target == v, n.Saving, t, func() { n.Target = v })
			}
		})
		if n.Error != "" {
			ui.Wrap(n.Error).FillWidth().Color(t.Danger)
		}
		if !snap.Status.Running || snap.Status.CoreMode != "rule" {
			ui.Wrap("规则模式已变化，请重新打开。").FillWidth().Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Disabled(n.Saving).Clicked() {
			open = false
		}
		disabled := n.Saving || act.NativePending || n.Target == "" || n.Kind == "" || n.Targets.Revision == "" || !snap.Status.Running || snap.Status.CoreType != "mihomo" || snap.Status.CoreMode != "rule"
		if vcomp.Button("保存并应用分流").Disabled(disabled).Clicked() && act.OnNativeAssign != nil {
			req := api.NativeRuleRequest{ConnectionID: n.Connection.ID, Kind: n.Kind, Target: n.Target, Revision: n.Targets.Revision}
			n.Saving = act.OnNativeAssign(req)
			if n.Saving {
				n.Error = ""
			} else {
				n.Error = fmt.Sprintf("无法应用 %s 规则", n.Kind)
			}
		}
	})
	n.Open = open
}
