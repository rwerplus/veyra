package builder

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"veyra/internal/storage"
)

var policyID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,48}$`)
var domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func normalizeDomain(in string) (string, error) {
	s := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in), "."))
	if len(s) == 0 || len(s) > 253 {
		return "", fmt.Errorf("域名为空或过长")
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", fmt.Errorf("IP 地址请使用 ip_cidr")
	}
	for _, label := range strings.Split(s, ".") {
		if !domainLabel.MatchString(label) {
			return "", fmt.Errorf("无效域名 %q", in)
		}
	}
	return s, nil
}

// TargetFromConnection creates an exact rule; an observed IP is never widened
// to a network or inferred domain suffix.
func TargetFromConnection(raw string) (storage.PolicyRule, error) {
	host := strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if ip, err := netip.ParseAddr(host); err == nil && ip.Zone() == "" {
		ip = ip.Unmap()
		return storage.PolicyRule{Kind: "ip_cidr", Value: netip.PrefixFrom(ip, ip.BitLen()).String()}, nil
	}
	host, err := normalizeDomain(host)
	if err != nil {
		return storage.PolicyRule{}, err
	}
	return storage.PolicyRule{Kind: "domain", Value: host}, nil
}

// ValidatePolicy canonicalizes input and rejects dangling references rather
// than silently sending a group rule to the global node.
func ValidatePolicy(p storage.PolicyDocument, profiles []storage.Profile) (storage.PolicyDocument, error) {
	p = p.Clone()
	if err := validateSteamChoices(p.Steam); err != nil {
		return p, err
	}
	nodes := map[int64]storage.Profile{}
	for _, n := range profiles {
		nodes[n.ID] = n
	}
	groups, err := validatePolicyGroups(&p, nodes)
	if err != nil {
		return p, err
	}
	targetOK := func(t string) bool {
		if t == "proxy" || t == "direct" || t == "block" {
			return true
		}
		if strings.HasPrefix(t, "profile:") {
			id, err := strconv.ParseInt(strings.TrimPrefix(t, "profile:"), 10, 64)
			n, ok := nodes[id]
			if err != nil || id <= 0 || !ok || t != "profile:"+strconv.FormatInt(id, 10) {
				return false
			}
			return validateMember(n) == nil
		}
		return strings.HasPrefix(t, "group:") && groups[strings.TrimPrefix(t, "group:")]
	}
	if p.DefaultTarget != "" && p.DefaultTarget != "proxy" && !(strings.HasPrefix(p.DefaultTarget, "group:") && targetOK(p.DefaultTarget)) {
		return p, fmt.Errorf("默认代理出口必须是有效代理组或 proxy")
	}
	seenRules := map[string]bool{}
	for i := range p.Rules {
		r := &p.Rules[i]
		r.Value = strings.TrimSpace(r.Value)
		switch r.Kind {
		case "domain", "domain_suffix":
			s, err := normalizeDomain(r.Value)
			if err != nil {
				return p, err
			}
			r.Value = s
			if r.Kind == "domain_suffix" && !strings.Contains(s, ".") {
				return p, fmt.Errorf("后缀至少应包含两个标签")
			}
		case "ip_cidr":
			ip, err := netip.ParsePrefix(r.Value)
			if err != nil || ip.Addr().Zone() != "" {
				return p, fmt.Errorf("无效 CIDR %q", r.Value)
			}
			r.Value = ip.Masked().String()
		case "process_name", "process_path":
			if r.Value == "" || strings.ContainsAny(r.Value, "\r\n") {
				return p, fmt.Errorf("进程名无效")
			}
		default:
			return p, fmt.Errorf("不支持的匹配类型 %q", r.Kind)
		}
		key := r.Kind + "\x00" + r.Value
		if seenRules[key] {
			return p, fmt.Errorf("重复覆写：%s %s", r.Kind, r.Value)
		}
		seenRules[key] = true
		if !targetOK(r.Target) {
			return p, fmt.Errorf("无效出站 %q", r.Target)
		}
	}
	return p, nil
}

func IsRuleMode(rp *storage.RoutingProfile) bool {
	return rp == nil || !rp.IsPreset || (rp.Name != "全局代理" && rp.Name != "直连模式")
}
func isDirectMode(rp *storage.RoutingProfile) bool {
	return rp != nil && rp.IsPreset && rp.Name == "直连模式"
}
func policyTag(t string) string {
	if strings.HasPrefix(t, "profile:") {
		return "node-" + strings.TrimPrefix(t, "profile:")
	}
	if strings.HasPrefix(t, "group:") {
		return "policy-" + strings.TrimPrefix(t, "group:")
	}
	return t
}
func nodeTag(id int64) string { return "node-" + strconv.FormatInt(id, 10) }

// compilePolicy produces real sing-box selector/urltest outbounds. Legacy
// subscription groups remain inventory only and are never confused with policies.
func compilePolicy(p storage.PolicyDocument, profiles []storage.Profile) ([]any, []any, error) {
	p, err := ValidatePolicy(p, profiles)
	if err != nil {
		return nil, nil, err
	}
	profileMap := map[int64]storage.Profile{}
	for _, n := range profiles {
		profileMap[n.ID] = n
	}
	nodes := map[int64]bool{}
	out := []any{}
	for _, g := range p.Groups {
		for _, target := range g.EffectiveOutbounds() {
			id, ok := storage.ProfileTargetID(target)
			if !ok {
				continue
			}
			tag := nodeTag(id)
			if !nodes[id] {
				n := profileMap[id]
				o, err := buildOutbound(&n)
				if err != nil {
					return nil, nil, err
				}
				o["tag"] = tag
				out = append(out, o)
				nodes[id] = true
			}
		}
		o := compileGroupOutbound(p, g)
		out = append(out, o)
	}
	rules := []any{}
	for _, r := range p.Rules {
		if strings.HasPrefix(r.Target, "profile:") {
			id, _ := strconv.ParseInt(strings.TrimPrefix(r.Target, "profile:"), 10, 64)
			if !nodes[id] {
				n := profileMap[id]
				o, err := buildOutbound(&n)
				if err != nil {
					return nil, nil, err
				}
				o["tag"] = nodeTag(id)
				out = append(out, o)
				nodes[id] = true
			}
		}
		entry := map[string]any{r.Kind: []string{r.Value}}
		// sing-box uses domain_suffix, ip_cidr and process_name as rule keys.
		if r.Target == "block" {
			entry["action"] = "reject"
		} else {
			entry["action"] = "route"
			entry["outbound"] = resolvePolicyTag(p, r.Target)
		}
		rules = append(rules, entry)
	}
	return out, rules, nil
}

// MatchPolicy is the same ordered overlay used by the UI's rule tester. The
// host-only test cannot evaluate a process rule without actual process metadata.
func MatchPolicy(p storage.PolicyDocument, host string) *storage.PolicyRule {
	return MatchPolicyMetadata(p, host, "", "", "")
}

func MatchPolicyMetadata(p storage.PolicyDocument, host, destinationIP, processName, processPath string) *storage.PolicyRule {
	host = strings.TrimSpace(host)
	if strings.Contains(host, "://") {
		if parsed, err := url.Parse(host); err == nil && parsed.Hostname() != "" {
			host = parsed.Hostname()
		}
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip, ipErr := netip.ParseAddr(host)
	if destinationIP != "" {
		ip, ipErr = netip.ParseAddr(destinationIP)
	}
	for _, r := range p.Rules {
		match := false
		switch r.Kind {
		case "process_path":
			match = processPath != "" && processPath == r.Value
		case "process_name":
			match = processName != "" && processName == r.Value
		case "domain":
			match = host == r.Value
		case "domain_suffix":
			match = host == r.Value || strings.HasSuffix(host, "."+r.Value)
		case "ip_cidr":
			if prefix, err := netip.ParsePrefix(r.Value); err == nil && ipErr == nil {
				match = prefix.Contains(ip.Unmap())
			}
		}
		if match {
			v := r
			return &v
		}
	}
	return nil
}

// FinalTarget is shared by preview and the live config. Global always uses
// the primary proxy. A whitelist default may only select proxy egress.
func FinalTarget(rp *storage.RoutingProfile, p storage.PolicyDocument) string {
	if isDirectMode(rp) {
		return "direct"
	}
	if !IsRuleMode(rp) {
		return "proxy"
	}
	if !PresetLists(rp) {
		if p.DefaultTarget != "" {
			return p.DefaultTarget
		}
		if rp != nil && rp.FinalOutbound == "direct" {
			return "direct"
		}
		return "proxy"
	}
	groups := make(map[string]storage.PolicyGroup, len(p.Groups))
	for _, g := range p.Groups {
		groups["group:"+g.ID] = g
	}
	memo := map[string]bool{}
	var safe func(string) bool
	safe = func(tag string) bool {
		if tag == "proxy" {
			return true
		}
		if _, ok := storage.ProfileTargetID(tag); ok {
			return true
		}
		if result, ok := memo[tag]; ok {
			return result
		}
		memo[tag] = false
		branches := groups[tag].EffectiveOutbounds()
		if len(branches) == 0 {
			return false
		}
		for _, child := range branches {
			if !safe(child) {
				return false
			}
		}
		memo[tag] = true
		return true
	}
	target := p.DefaultTarget
	for range len(groups) + 1 {
		if safe(target) {
			return target
		}
		g, ok := groups[target]
		if !ok || g.Type != "selector" {
			break
		}
		target = g.EffectiveDefault()
		if target == "" && len(g.EffectiveOutbounds()) > 0 {
			target = g.EffectiveOutbounds()[0]
		}
	}
	return "proxy"
}
