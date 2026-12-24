package builder

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"veyra/internal/core/drivers/xray"
	"veyra/internal/storage"
)

// Referenced XHTTP links are validated here. Only the daemon may turn one
// into the transient SOCKS outlet required by the actual runtime builder.
func validateMember(n storage.Profile) error {
	if xray.XHTTPProfile(n) {
		_, err := xray.BuildXHTTPProfile(n)
		return err
	}
	_, err := buildOutbound(&n)
	return err
}

// validatePolicyGroups normalizes legacy groups, validates every field
// supported by sing-box 1.12 selector/urltest, and rejects dangling members,
// nested cycles and incompatible type-specific options before compilation.
func validatePolicyGroups(p *storage.PolicyDocument, profiles map[int64]storage.Profile) (map[string]bool, error) {
	ids := map[string]bool{}
	names := map[string]bool{}
	tags := map[string]bool{"proxy": true, "direct": true}
	for id := range profiles {
		tags[nodeTag(id)] = true
	}
	for i := range p.Groups {
		g := &p.Groups[i]
		g.Name = strings.TrimSpace(g.Name)
		if !policyID.MatchString(g.ID) || ids[g.ID] || g.Name == "" || names[g.Name] {
			return nil, fmt.Errorf("代理组 ID 或名称无效/重复：%s", g.Name)
		}
		g.Tag = strings.TrimSpace(g.Tag)
		if tag := g.RuntimeTag(); tags[tag] || strings.ContainsAny(tag, "\r\n\x00") {
			return nil, fmt.Errorf("代理组 %s 的 tag 无效或重复：%s", g.Name, tag)
		} else {
			tags[tag] = true
		}
		ids[g.ID], names[g.Name] = true, true
	}
	for i := range p.Groups {
		g := &p.Groups[i]
		if g.Type != "selector" && g.Type != "urltest" {
			return nil, fmt.Errorf("代理组 %s 的策略类型无效：仅支持 selector/urltest", g.Name)
		}
		out := g.EffectiveOutbounds()
		defaultTarget := g.EffectiveDefault()
		seen := map[string]bool{}
		members := []int64{}
		for _, target := range out {
			if target == "" || seen[target] {
				return nil, fmt.Errorf("代理组 %s 包含空或重复的成员", g.Name)
			}
			seen[target] = true
			if id, ok := storage.ProfileTargetID(target); ok {
				n, found := profiles[id]
				if !found {
					return nil, fmt.Errorf("代理组 %s 引用的节点 #%d 不存在", g.Name, id)
				}
				if err := validateMember(n); err != nil {
					return nil, fmt.Errorf("代理组 %s 节点 #%d 无法编译: %w", g.Name, id, err)
				}
				members = append(members, id)
			} else if target != "proxy" && target != "direct" && !(strings.HasPrefix(target, "group:") && ids[strings.TrimPrefix(target, "group:")]) {
				return nil, fmt.Errorf("代理组 %s 的出站 %q 不存在", g.Name, target)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("代理组 %s 没有成员", g.Name)
		}
		if g.Outbounds != nil && len(g.Members) > 0 {
			// JSON documents must not disagree in their legacy and modern fields.
			if len(g.Members) != len(members) {
				return nil, fmt.Errorf("代理组 %s 的 members 与 outbounds 不一致", g.Name)
			}
			for i, id := range members {
				if g.Members[i] != id {
					return nil, fmt.Errorf("代理组 %s 的 members 与 outbounds 顺序不一致", g.Name)
				}
			}
		}
		if g.Type == "selector" {
			if g.Outbounds != nil && g.Selected > 0 && defaultTarget != fmt.Sprintf("profile:%d", g.Selected) {
				return nil, fmt.Errorf("代理组 %s 的 selected 与 default_outbound 不一致", g.Name)
			}
			if defaultTarget != "" && !seen[defaultTarget] {
				return nil, fmt.Errorf("代理组 %s 的默认出站必须属于该组", g.Name)
			}
			if g.URL != "" || g.Interval != "" || g.Tolerance != nil || g.IdleTimeout != "" {
				return nil, fmt.Errorf("代理组 %s 为手动选择，不能设置自动测速专属参数", g.Name)
			}
		} else {
			if defaultTarget != "" || g.Selected != 0 {
				return nil, fmt.Errorf("代理组 %s 为自动测速，不能设置手动默认出站", g.Name)
			}
			if g.URL != "" {
				u, err := url.Parse(g.URL)
				if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
					return nil, fmt.Errorf("代理组 %s 的测速 URL 必须为合法 HTTP(S) 地址", g.Name)
				}
			}
			for _, f := range []struct{ name, value string }{{"interval", g.Interval}, {"idle_timeout", g.IdleTimeout}} {
				if f.value != "" {
					d, err := time.ParseDuration(f.value)
					if err != nil || d < 0 {
						return nil, fmt.Errorf("代理组 %s 的 %s 必须为非负时长，例如 3m", g.Name, f.name)
					}
				}
			}
		}
		g.Outbounds = out
		g.Members = members
		g.DefaultOutbound = defaultTarget
		g.Selected = 0
		if id, ok := storage.ProfileTargetID(defaultTarget); ok {
			g.Selected = id
		}
	}
	// Group dependencies form a DAG. No implicit replacement or cycle.
	byID := map[string]storage.PolicyGroup{}
	for _, g := range p.Groups {
		byID[g.ID] = g
	}
	states := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if states[id] == 1 {
			return fmt.Errorf("代理组存在循环引用：%s", byID[id].Name)
		}
		if states[id] == 2 {
			return nil
		}
		states[id] = 1
		for _, target := range byID[id].EffectiveOutbounds() {
			if strings.HasPrefix(target, "group:") {
				if err := visit(strings.TrimPrefix(target, "group:")); err != nil {
					return err
				}
			}
		}
		states[id] = 2
		return nil
	}
	for id := range byID {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func compileGroupOutbound(p storage.PolicyDocument, g storage.PolicyGroup) map[string]any {
	tags := []string{}
	for _, target := range g.EffectiveOutbounds() {
		tags = append(tags, resolvePolicyTag(p, target))
	}
	out := map[string]any{"type": g.Type, "tag": g.RuntimeTag(), "outbounds": tags, "interrupt_exist_connections": g.InterruptExistingConnections}
	if g.Type == "selector" {
		if target := g.EffectiveDefault(); target != "" {
			out["default"] = resolvePolicyTag(p, target)
		}
	} else {
		if g.URL != "" {
			out["url"] = g.URL
		}
		if g.Interval != "" {
			out["interval"] = g.Interval
		}
		if g.Tolerance != nil {
			out["tolerance"] = *g.Tolerance
		}
		if g.IdleTimeout != "" {
			out["idle_timeout"] = g.IdleTimeout
		}
	}
	return out
}

func resolvePolicyTag(p storage.PolicyDocument, target string) string {
	if strings.HasPrefix(target, "group:") {
		id := strings.TrimPrefix(target, "group:")
		for _, g := range p.Groups {
			if g.ID == id {
				return g.RuntimeTag()
			}
		}
	}
	return policyTag(target)
}
