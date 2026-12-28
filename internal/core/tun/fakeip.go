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
func enableFakeIP(dns map[string]any, opts Options) error {
	if netip.MustParsePrefix(fakeIPv4).Overlaps(opts.Spec.IPv4) || netip.MustParsePrefix(fakeIPv6).Overlaps(opts.Spec.IPv6) {
		return errors.New("Fake-IP 地址池与 TUN 网卡地址冲突")
	}
	suffixes := []string{"localhost", "local", "localdomain", "lan", "home", "home.arpa", "internal", "intranet", "corp"}
	for _, name := range opts.LocalDomains {
		if !validDomain(name) {
			return errors.New("Fake-IP 排除域名无效")
		}
		suffixes = append(suffixes, name)
	}
	dns["servers"] = append(dns["servers"].([]any),
		// The built-in hosts transport follows changes to the system file.
		// preferred_by checks exact names and aliases before suffix matching.
		map[string]any{"type": "hosts", "tag": hostsTag, "predefined": map[string][]string{"localhost": {"127.0.0.1", "::1"}}},
		map[string]any{"type": "local", "tag": localTag},
		map[string]any{"type": "fakeip", "tag": fakeTag, "inet4_range": fakeIPv4, "inet6_range": fakeIPv6},
	)
	dns["rules"] = []any{
		map[string]any{"inbound": InboundTag, "preferred_by": hostsTag, "query_type": []string{"A", "AAAA"}, "action": "route", "server": hostsTag, "disable_cache": true},
		// Do not leak hosts-only names or return a contradictory NXDOMAIN
		// when a browser asks for HTTPS/SVCB alongside A/AAAA.
		map[string]any{"inbound": InboundTag, "preferred_by": hostsTag, "action": "predefined", "rcode": "NOERROR"},
		map[string]any{"inbound": InboundTag, "domain_regex": []string{`^[^.]+$`}, "action": "route", "server": localTag},
		map[string]any{"inbound": InboundTag, "domain_suffix": suffixes, "action": "route", "server": localTag},
		map[string]any{"inbound": InboundTag, "domain_suffix": []string{"msftconnecttest.com", "msftncsi.com"}, "action": "route", "server": DNSTag},
		// FakeIP maps A/AAAA and returns empty HTTPS/SVCB responses so
		// address hints cannot bypass the mapping. Keep OS cache lifetime
		// short because this engine's mappings are scoped to its instance.
		map[string]any{"inbound": InboundTag, "query_type": []string{"A", "AAAA", "HTTPS", "SVCB"}, "action": "route", "server": fakeTag, "rewrite_ttl": 1},
	}
	return nil
}
