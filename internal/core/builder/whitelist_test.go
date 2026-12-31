package builder

import (
	"net/netip"
	"testing"
	"veyra/internal/storage"
)

func TestWhitelistFallbackAndAddressAlternatives(t *testing.T) {
	route := &storage.RoutingProfile{IsPreset: true, Name: "绕过中国大陆", FinalOutbound: "direct"}
	policy := storage.PolicyDocument{DefaultTarget: "group:a", Groups: []storage.PolicyGroup{
		{ID: "a", Type: "selector", Outbounds: []string{"group:b", "direct"}},
		{ID: "b", Type: "selector", Outbounds: []string{"direct", "proxy"}},
	}}
	if got := FinalTarget(route, policy); got != "proxy" {
		t.Fatal("mixed group allowed direct final", got)
	}
	policy.Groups[1].Outbounds = []string{"proxy"}
	if got := FinalTarget(route, policy); got != "group:b" {
		t.Fatal("safe branch lost", got)
	}
	route.Name = "全局代理"
	if got := FinalTarget(route, policy); got != "proxy" {
		t.Fatal("global must ignore groups", got)
	}
	c := storage.RoutingConditions{Domains: []string{"different.example"}, IPCIDRs: []string{"192.0.2.0/24"}, Ports: []uint16{443}}
	ip := netip.MustParseAddr("192.0.2.7")
	if !MatchFields(c, "example.com", ip, 443, "", "") || MatchFields(c, "example.com", ip, 80, "", "") {
		t.Fatal("sing-box address/port grouping")
	}
	for _, raw := range []string{`{"domain_regexes":["["]}`, `{"ip_cidrs":["10.0.0.0/99"]}`, `{"ports":[443],"bad_key":true}`, `{}`} {
		if _, err := ValidatedConditions(storage.RoutingRule{ConditionsJSON: raw}); err == nil {
			t.Fatal("invalid condition", raw)
		}
	}
}
