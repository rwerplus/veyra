package tun

import (
	"slices"
	"strings"
)

const (
	chinaTag     = "managed-tun-cn"
	chinaAltTag  = "managed-tun-cn-alt"
	remoteAltTag = "managed-tun-remote-alt"
)

var (
	domesticPrimary   = Resolver{IP: "223.5.5.5", ServerName: "dns.alidns.com", Path: "/dns-query"}
	domesticAlternate = Resolver{IP: "223.6.6.6", ServerName: "dns.alidns.com", Path: "/dns-query"}
	remoteAlternate   = Resolver{IP: "1.0.0.1", ServerName: "cloudflare-dns.com", Path: "/dns-query"}
)

// Use the intersection of known domestic suffixes and the actual compiled
// direct routes. Never classify arbitrary user or corporate direct names as
// public domestic sites. A global proxy has no matching direct rules.
type dnsScope struct {
	allow                       []string
	deny, denySuffix, denyLists []string
}

func domainList(x any) []string {
	if s, ok := x.(string); ok {
		return []string{strings.ToLower(s)}
	}
	var names []string
	if list, ok := x.([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok {
				names = append(names, strings.ToLower(s))
			}
		}
	}
	return names
}

func domesticScope(routes []any, direct bool) *dnsScope {
	// Includes the domain suffixes in the embedded "绕过中国大陆" preset.
	known := []string{"cn", "xn--fiqs8s", "xn--fiqz9s", "qq.com", "baidu.com", "bilibili.com", "aliyun.com", "taobao.com", "jd.com", "alipay.com", "163.com", "weixin.com", "douyin.com", "zhihu.com"}
	scope := new(dnsScope)
	if direct {
		scope.allow = known
	}
	for _, item := range routes {
		r, ok := item.(map[string]any)
		if !ok || r["invert"] == true || r["domain_regex"] != nil || r["domain_keyword"] != nil {
			return nil
		}
		if r["type"] == "logical" {
			return nil
		}
		if lists := domainList(r["rule_set"]); len(lists) > 0 {
			for _, tag := range lists {
				if tag == "applications" || strings.HasSuffix(tag, "cidr") {
					if r["outbound"] != "direct" && tag == "applications" {
						return nil
					}
					continue
				}
				if r["outbound"] != "direct" {
					scope.denyLists = append(scope.denyLists, tag)
				}
			}
			continue
		}
		suffixes := domainList(r["domain_suffix"])
		if r["outbound"] == "direct" && r["action"] == "route" {
			// Conditional process/port rules do not authorize an entire suffix.
			if len(r) == 3 {
				for _, name := range suffixes {
					if slices.Contains(known, name) && !slices.Contains(scope.allow, name) {
						scope.allow = append(scope.allow, name)
					}
				}
			}
		} else {
			// Even a more specific proxy, group or block beats domestic DNS.
			// A DNS query cannot establish which process, destination port
			// or address a subsequent connection will use.
			if r["domain"] == nil && len(suffixes) == 0 || r["ip_cidr"] != nil {
				return nil
			}
			scope.deny = append(scope.deny, domainList(r["domain"])...)
			scope.denySuffix = append(scope.denySuffix, suffixes...)
		}
	}
	if len(scope.allow) == 0 {
		return nil
	}
	return scope
}

func (s *dnsScope) rule(action map[string]any, addresses bool) map[string]any {
	match := map[string]any{"inbound": InboundTag}
	if addresses {
		match["query_type"] = []string{"A", "AAAA"}
	}
	if s != nil {
		match["domain_suffix"] = s.allow
		if len(s.deny)+len(s.denySuffix) > 0 {
			except := map[string]any{"invert": true}
			if len(s.deny) > 0 {
				except["domain"] = s.deny
			}
			if len(s.denySuffix) > 0 {
				except["domain_suffix"] = s.denySuffix
			}
			match = map[string]any{"type": "logical", "mode": "and", "rules": []any{match, except}}
		}
		if len(s.denyLists) > 0 {
			match = map[string]any{"type": "logical", "mode": "and", "rules": []any{match, map[string]any{"invert": true, "rule_set": s.denyLists}}}
		}
	}
	for key, value := range action {
		match[key] = value
	}
	return match
}

// sing-box 1.14 starts both tagged evaluations, responds to the first
// successful address and cancels the other. Negative/empty responses wait for
// both candidates. Do not retry through a different region or plaintext DNS.
func raceRules(scope *dnsScope, primary, alternate string) []any {
	pair := []string{primary, alternate}
	var rules []any
	for _, server := range pair {
		rules = append(rules, scope.rule(map[string]any{"action": "evaluate", "server": server, "tag": server, "timeout": "5s"}, true))
	}
	for _, server := range pair {
		rules = append(rules, map[string]any{"match_response": server, "response_rcode": "NOERROR", "ip_accept_any": true, "action": "respond", "race": true})
	}
	for _, rcode := range []string{"NOERROR", "NXDOMAIN"} {
		for _, server := range pair {
			rules = append(rules, map[string]any{"match_response": server, "response_rcode": rcode, "action": "respond"})
		}
	}
	return append(rules, scope.rule(map[string]any{"action": "predefined", "rcode": "SERVFAIL"}, true))
}
