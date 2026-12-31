package tun

import (
	"strconv"
	"strings"

	"veyra/internal/core/rulesets"
)

const (
	chinaTag     = "managed-tun-cn"
	chinaAltTag  = "managed-tun-cn-alt"
	remoteAltTag = "managed-tun-remote-alt"
)

var (
	domesticPrimary = Resolver{IP: "223.5.5.5", ServerName: "dns.alidns.com", Path: "/dns-query"}
	remoteAlternate = Resolver{IP: "1.0.0.1", ServerName: "cloudflare-dns.com", Path: "/dns-query"}
)

// One ordered run of routes that share a resolver. Adjacent matches may
// be ORed, but collapsing non-adjacent runs would lose first-match priority.
type dnsScope struct {
	server  string
	matches []any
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

// Group selection can change without a DNS reload. Only groups whose every
// member ultimately uses the validated direct outbound are safe for direct
// DNS. Preserve the original tags and selectors for connection routing.
func directDNSOutbounds(outbounds []any) map[string]bool {
	groups := make(map[string][]any)
	for _, item := range outbounds {
		o, _ := item.(map[string]any)
		if o["type"] != "selector" && o["type"] != "urltest" {
			continue
		}
		tag, _ := o["tag"].(string)
		members, _ := o["outbounds"].([]any)
		if tag != "" && len(members) > 0 {
			groups[tag] = members
		}
	}
	direct := map[string]bool{"direct": true}
	var resolve func(string) bool
	resolve = func(tag string) bool {
		if result, seen := direct[tag]; seen {
			return result
		}
		direct[tag] = false // Unknown references and cycles cannot authorize DNS.
		members := groups[tag]
		for _, member := range members {
			next, ok := member.(string)
			if !ok || !resolve(next) {
				return false
			}
		}
		direct[tag] = len(members) > 0
		return direct[tag]
	}
	for tag := range groups {
		resolve(tag)
	}
	return direct
}

// A nil condition never matches, an empty condition matches every name.
// DNS lacks the destination port, resolved IP and reliable application
// identity. A direct rule must match without those facts. A rule capable of
// proxying or blocking traffic takes precedence if it could match. Inverting
// a condition also inverts which of those guarantees is needed.
func domainCondition(r map[string]any, definite bool) map[string]any {
	invert := r["invert"] == true
	c := positiveDomainCondition(r, definite != invert)
	if !invert {
		return c
	}
	if c == nil {
		return map[string]any{}
	}
	if len(c) == 0 {
		return nil
	}
	c["invert"] = true
	return c
}

func positiveDomainCondition(r map[string]any, definite bool) map[string]any {
	if r["type"] == "logical" {
		// The builder emits AND for a field match combined with a rule set.
		var conditions []any
		children, _ := r["rules"].([]any)
		for _, child := range children {
			part, _ := child.(map[string]any)
			c := domainCondition(part, definite)
			if c == nil {
				return nil
			}
			if len(c) != 0 {
				conditions = append(conditions, c)
			}
		}
		if len(conditions) == 0 {
			return map[string]any{}
		}
		return map[string]any{"type": "logical", "mode": "and", "rules": conditions}
	}

	if definite && (r["port"] != nil || r["process_name"] != nil || r["process_path"] != nil) {
		return nil
	}
	// IP and domain are alternative destination matches in sing-box.
	if !definite && r["ip_cidr"] != nil {
		return map[string]any{}
	}
	c := map[string]any{}
	for _, key := range []string{"domain", "domain_suffix", "domain_keyword", "domain_regex"} {
		if value, ok := r[key]; ok {
			c[key] = value
		}
	}
	var lists []string
	for _, tag := range domainList(r["rule_set"]) {
		if rulesets.DomainList(tag) {
			lists = append(lists, tag)
		} else if !definite {
			return map[string]any{}
		}
	}
	if len(lists) != 0 {
		c["rule_set"] = lists
	}
	if len(c) == 0 && definite {
		return nil
	}
	return c
}

type dnsPlan struct {
	scopes        []dnsScope
	resolveDirect bool
}

func planDNS(routes, outbounds []any, final string) dnsPlan {
	direct := directDNSOutbounds(outbounds)
	plan := dnsPlan{resolveDirect: direct[final]}
	var scopes []dnsScope
	add := func(server string, condition map[string]any) {
		if len(scopes) == 0 || scopes[len(scopes)-1].server != server {
			scopes = append(scopes, dnsScope{server: server})
		}
		last := &scopes[len(scopes)-1]
		if len(condition) == 0 {
			last.matches = nil
		} else {
			last.matches = append(last.matches, condition)
		}
	}
	protectedRemainder := false
	for _, item := range routes {
		r, _ := item.(map[string]any)
		tag, _ := r["outbound"].(string)
		isDirect := r["action"] == "route" && direct[tag]
		plan.resolveDirect = plan.resolveDirect || isDirect
		if protectedRemainder {
			continue
		}
		c := domainCondition(r, isDirect)
		if c == nil {
			continue
		}
		server := DNSTag
		if isDirect {
			server = chinaTag
			// The private list includes router names and reverse zones.
			if tags := domainList(r["rule_set"]); len(tags) == 1 && tags[0] == "private" && r["invert"] != true {
				server = localTag
			}
		}
		add(server, c)
		if len(c) == 0 {
			// An unresolved proxy/process condition protects the remainder,
			// without cancelling earlier, unconditional domain decisions.
			protectedRemainder = true
		}
	}
	if !protectedRemainder && direct[final] {
		add(chinaTag, nil)
	}
	// The normal Fake-IP / remote DNS fallback covers the trailing run.
	if n := len(scopes); n != 0 && scopes[n-1].server == DNSTag {
		scopes = scopes[:n-1]
	}
	plan.scopes = scopes
	return plan
}

func (s dnsScope) rule(action map[string]any, queries ...string) map[string]any {
	match := map[string]any{"inbound": InboundTag}
	if len(queries) > 0 {
		match["query_type"] = queries
	}
	if len(s.matches) > 0 {
		condition := s.matches[0]
		if len(s.matches) > 1 {
			condition = map[string]any{"type": "logical", "mode": "or", "rules": s.matches}
		}
		match = map[string]any{"type": "logical", "mode": "and", "rules": []any{match, condition}}
	}
	for key, value := range action {
		match[key] = value
	}
	return match
}

// sing-box 1.14 starts both tagged evaluations, responds to the first
// successful address and cancels the other. Negative/empty responses wait for
// both candidates. Do not retry through a different region or plaintext DNS.
func raceRules(scope dnsScope, alternate string, index int) []any {
	pair := []string{scope.server, alternate}
	suffix := "-" + strconv.Itoa(index)
	var rules []any
	for _, server := range pair {
		rules = append(rules, scope.rule(map[string]any{"action": "evaluate", "server": server, "tag": server + suffix, "timeout": "5s"}, "A", "AAAA"))
	}
	for _, server := range pair {
		rules = append(rules, map[string]any{"match_response": server + suffix, "response_rcode": "NOERROR", "ip_accept_any": true, "action": "respond", "race": true})
	}
	for _, rcode := range []string{"NOERROR", "NXDOMAIN"} {
		for _, server := range pair {
			rules = append(rules, map[string]any{"match_response": server + suffix, "response_rcode": rcode, "action": "respond"})
		}
	}
	return append(rules, scope.rule(map[string]any{"action": "predefined", "rcode": "SERVFAIL"}, "A", "AAAA"))
}
