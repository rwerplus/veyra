package builder

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestPolicyRoutesToIndependentGroups(t *testing.T) {
	a, err := parser.ParseLink("socks5://127.0.0.1:1080#Node-A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := parser.ParseLink("socks5://127.0.0.1:1081#Node-B")
	if err != nil {
		t.Fatal(err)
	}
	a.ID = 1
	b.ID = 2
	nodes := []storage.Profile{*a, *b}
	policy := storage.PolicyDocument{
		Groups: []storage.PolicyGroup{
			{ID: "dev", Name: "开发", Type: "selector", Members: []int64{1, 2}, Selected: 2},
			{ID: "auto", Name: "测速", Type: "urltest", Members: []int64{2}},
		},
		Rules:         []storage.PolicyRule{{Kind: "domain", Value: "api.example.com", Target: "group:dev"}, {Kind: "ip_cidr", Value: "192.0.2.10/32", Target: "direct"}},
		DefaultTarget: "group:auto",
	}
	check := func(rp *storage.RoutingProfile) (map[string]any, string) {
		t.Helper()
		raw, err := Build(BuildInput{Profile: a, RoutingProfile: rp, Settings: storage.DefaultSettings(), Policy: policy, PolicyProfiles: nodes})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ParseAndValidate(context.Background(), raw); err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err = json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc, string(raw)
	}
	rule, raw := check(&storage.RoutingProfile{Name: "绕过中国大陆", IsPreset: true, FinalOutbound: "proxy"})
	route := rule["route"].(map[string]any)
	if route["final"] != "policy-auto" {
		t.Fatal("wrong default policy")
	}
	rules := route["rules"].([]any)
	if rules[1].(map[string]any)["outbound"] != "policy-dev" {
		t.Fatal("group target fell back to global proxy")
	}
	if !strings.Contains(raw, `"default": "node-2"`) {
		t.Fatal("selector does not have selected member")
	}
	global, _ := check(&storage.RoutingProfile{Name: "全局代理", IsPreset: true, FinalOutbound: "proxy"})
	if len(global["route"].(map[string]any)["rules"].([]any)) != 1 {
		t.Fatal("global incorrectly applies local rules")
	}
	direct, _ := check(&storage.RoutingProfile{Name: "直连模式", IsPreset: true, FinalOutbound: "direct"})
	if direct["route"].(map[string]any)["final"] != "direct" {
		t.Fatal("direct mode overridden")
	}
	policy.Groups[0].Members = []int64{99}
	if _, err := ValidatePolicy(policy, nodes); err == nil {
		t.Fatal("dangling node accepted")
	}
}

func TestConnectionTargetIsExact(t *testing.T) {
	for _, c := range []struct{ input, kind, value string }{
		{"API.Example.com:443", "domain", "api.example.com"},
		{"192.0.2.10:443", "ip_cidr", "192.0.2.10/32"},
		{"[2001:db8::1]:443", "ip_cidr", "2001:db8::1/128"},
	} {
		r, err := TargetFromConnection(c.input)
		if err != nil || r.Kind != c.kind || r.Value != c.value {
			t.Fatalf("%s => %+v %v", c.input, r, err)
		}
	}
}
