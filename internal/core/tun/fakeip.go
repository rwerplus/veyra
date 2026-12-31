package tun

import (
	"errors"
	"net/netip"
)

const (
	fakeTag  = "managed-tun-fakeip"
	hostsTag = "managed-tun-hosts"
	localTag = "managed-tun-local"
	fakeIPv4 = "198.18.0.0/16"
	fakeIPv6 = "2001:2::/48"
)

// Keep the real DoH transport as both final and default_domain_resolver.
// In particular, a proxy endpoint or outbound dial must never resolve to a
// synthetic address. No additional OS listener is needed.
func configureDNS(dns map[string]any, opts Options, routes, outbounds []any, final, detour string) error {
	var plan dnsPlan
	if opts.SplitDNS {
		plan = planDNS(routes, outbounds, final)
	}
	if !opts.FakeIP && !opts.ParallelDNS && !plan.resolveDirect {
		return nil
	}
	if opts.FakeIP && (netip.MustParsePrefix(fakeIPv4).Overlaps(opts.Spec.IPv4) || netip.MustParsePrefix(fakeIPv6).Overlaps(opts.Spec.IPv6)) {
		return errors.New("Fake-IP 地址池与 TUN 网卡地址冲突")
	}
	suffixes := []string{"localhost", "local", "localdomain", "lan", "home", "home.arpa", "internal", "intranet", "corp"}
	for _, name := range opts.LocalDomains {
		if !validDomain(name) {
			return errors.New("Fake-IP 排除域名无效")
		}
		suffixes = append(suffixes, name)
	}
	servers := append(dns["servers"].([]any),
		// The built-in hosts transport follows changes to the system file.
		// preferred_by checks exact names and aliases before suffix matching.
		map[string]any{"type": "hosts", "tag": hostsTag, "predefined": map[string][]string{"localhost": {"127.0.0.1", "::1"}}},
		map[string]any{"type": "local", "tag": localTag},
	)
	rules := []any{
		map[string]any{"inbound": InboundTag, "preferred_by": hostsTag, "query_type": []string{"A", "AAAA"}, "action": "route", "server": hostsTag, "disable_cache": true},
		// Do not leak hosts-only names or return a contradictory NXDOMAIN
		// when a browser asks for HTTPS/SVCB alongside A/AAAA.
		map[string]any{"inbound": InboundTag, "preferred_by": hostsTag, "action": "predefined", "rcode": "NOERROR"},
		map[string]any{"inbound": InboundTag, "domain_regex": []string{`^[^.]+$`}, "action": "route", "server": localTag},
		map[string]any{"inbound": InboundTag, "domain_suffix": suffixes, "action": "route", "server": localTag},
		map[string]any{"inbound": InboundTag, "domain_suffix": []string{"msftconnecttest.com", "msftncsi.com"}, "action": "route", "server": DNSTag},
	}
	if plan.resolveDirect {
		// A process or port can select direct only after a connection arrives.
		// Resolve the restored Fake-IP name at that point, on direct only.
		for _, item := range outbounds {
			outbound := item.(map[string]any)
			if outbound["tag"] == "direct" {
				outbound["domain_resolver"] = map[string]any{"server": chinaTag}
			}
		}
		servers = append(servers, dnsServer(chinaTag, domesticPrimary, ""))
		if opts.ParallelDNS {
			// DNSPod publishes a hostname, not a stable address. Resolve that
			// hostname through the pinned domestic DoH, never through Fake-IP.
			servers = append(servers, map[string]any{
				"type": "https", "tag": chinaAltTag, "server": "doh.pub", "server_port": 443, "path": "/dns-query",
				"domain_resolver": map[string]any{"server": chinaTag},
				"tls":             map[string]any{"enabled": true, "server_name": "doh.pub", "insecure": false},
			})
		}
	}
	if opts.FakeIP {
		servers = append(servers, map[string]any{"type": "fakeip", "tag": fakeTag, "inet4_range": fakeIPv4, "inet6_range": fakeIPv6})
	} else if opts.ParallelDNS {
		servers = append(servers, dnsServer(remoteAltTag, remoteAlternate, detour))
	}
	// End every matching run, including non-address queries, before considering
	// later rules. A proxy override must not fall through to a direct suffix.
	for i, scope := range append(plan.scopes, dnsScope{server: DNSTag}) {
		switch {
		case scope.server == DNSTag && opts.FakeIP:
			// Empty HTTPS/SVCB answers prevent address hints bypassing Fake-IP.
			rules = append(rules, scope.rule(map[string]any{"action": "route", "server": fakeTag, "rewrite_ttl": 1}, "A", "AAAA", "HTTPS", "SVCB"))
		case opts.ParallelDNS && scope.server != localTag:
			alternate := remoteAltTag
			if scope.server == chinaTag {
				alternate = chinaAltTag
			}
			rules = append(rules, raceRules(scope, alternate, i)...)
		}
		if i < len(plan.scopes) {
			rules = append(rules, scope.rule(map[string]any{"action": "route", "server": scope.server}))
		}
	}
	dns["servers"], dns["rules"] = servers, rules
	return nil
}
