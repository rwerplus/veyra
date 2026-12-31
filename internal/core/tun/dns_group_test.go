package tun

import (
	"context"
	"encoding/json"
	"net/netip"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/miekg/dns"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"

	"veyra/internal/core/builder"
	"veyra/internal/core/rulesets"
	"veyra/internal/storage"
)

func TestDirectDNSOutbounds(t *testing.T) {
	group := func(tag string, targets ...any) map[string]any {
		return map[string]any{"type": "selector", "tag": tag, "outbounds": targets}
	}
	mixed := group("policy-velora-direct", "direct", "proxy")
	mixed["default"] = "direct"
	outbounds := []any{
		group("nested", "direct", "Custom"),
		map[string]any{"type": "urltest", "tag": "Custom", "outbounds": []any{"direct"}},
		mixed, group("nested-mixed", "Custom", "policy-velora-direct"),
		group("cycle", "cycle2"), group("cycle2", "cycle", "direct"),
		group("unknown", "absent"), group("empty"), group("bad", "direct", 1),
		group("case-sensitive", "custom"),
	}
	got := directDNSOutbounds(outbounds)
	for _, tag := range []string{"direct", "Custom", "nested"} {
		if !got[tag] {
			t.Errorf("missing direct-only outbound %s", tag)
		}
	}
	for _, tag := range []string{"policy-velora-direct", "nested-mixed", "cycle", "cycle2", "unknown", "empty", "bad", "case-sensitive"} {
		if got[tag] {
			t.Errorf("%s incorrectly authorized direct DNS", tag)
		}
	}
	routes := []any{
		map[string]any{"domain_suffix": "qq.com", "action": "route", "outbound": "nested"},
		map[string]any{"rule_set": "applications", "action": "route", "outbound": "Custom"},
	}
	if scope := domesticScope(routes, outbounds, false); scope == nil || !reflect.DeepEqual(scope.allow, []string{"qq.com"}) {
		t.Fatal("nested direct-only group did not authorize its suffix")
	}
	routes[1].(map[string]any)["outbound"] = "nested-mixed"
	if domesticScope(routes, outbounds, false) != nil {
		t.Fatal("process list with a selectable proxy must remain protected")
	}
}

// Compile the real preset, including the applications and direct lists, then
// exercise the embedded DNS router without a TUN adapter or external traffic.
func TestGroupedPresetSplitDNS(t *testing.T) {
	ctx := include.Context(t.Context())
	dir := t.TempDir()
	base, err := builder.Build(builder.BuildInput{
		Profile:        &storage.Profile{Protocol: "socks", Address: "192.0.2.1", Port: 1080, ConfigJSON: "{}"},
		Settings:       storage.DefaultSettings(),
		RoutingProfile: &storage.RoutingProfile{Name: "绕过中国大陆", IsPreset: true, FinalOutbound: "proxy"},
		RuleSets:       &rulesets.Collection{Directory: dir},
		Policy: storage.PolicyDocument{
			Groups: []storage.PolicyGroup{
				{ID: "velora-direct", Name: "直连", Type: "selector", Outbounds: []string{"direct"}},
				{ID: "velora-choice", Name: "选择", Type: "selector", Outbounds: []string{"direct", "proxy"}},
			},
			Rules: []storage.PolicyRule{
				{Kind: "domain", Value: "via-proxy.qq.com", Target: "group:velora-choice"},
				{Kind: "domain_suffix", Value: "blocked.qq.com", Target: "block"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.SplitDNS, opts.ParallelDNS, opts.FakeIP = true, true, true
	raw, err := Build(ctx, base, opts)
	if err != nil {
		t.Fatal(err)
	}
	original, got := decode(t, base), decode(t, raw)
	before := original["route"].(map[string]any)["rules"].([]any)
	after := got["route"].(map[string]any)["rules"].([]any)
	if !reflect.DeepEqual(before[1:], after[3:]) || !reflect.DeepEqual(original["outbounds"], got["outbounds"]) {
		t.Fatal("DNS analysis changed the connection rules or group membership")
	}

	// Stand in for the provider lists and encrypted upstreams with local data.
	var lists []any
	for _, provider := range rulesets.Providers() {
		rule := map[string]any{"domain": "unrelated.example"}
		switch provider.Tag {
		case "direct":
			rule = map[string]any{"domain_suffix": []string{"qq.com", "qq-web.cdn-go.cn"}}
		case "proxy":
			rule = map[string]any{"domain": "proxy-list.cn"}
		}
		lists = append(lists, map[string]any{"type": "inline", "tag": provider.Tag, "rules": []any{rule}})
	}
	config := got["dns"].(map[string]any)
	servers := config["servers"].([]any)
	for i, item := range servers {
		s := item.(map[string]any)
		tag := s["tag"].(string)
		if tag == fakeTag {
			continue
		}
		fake := map[string]any{"type": "hosts", "tag": tag, "path": filepath.Join(dir, "empty")}
		if tag == chinaTag || tag == chinaAltTag {
			fake["predefined"] = map[string]string{
				"wx.mail.qq.com": "192.0.2.4", "res.wx.qq.com": "192.0.2.5", "qq-web.cdn-go.cn": "192.0.2.6",
				"via-proxy.qq.com": "192.0.2.7", "blocked.qq.com": "192.0.2.8", "proxy-list.cn": "192.0.2.9",
			}
		}
		servers[i] = fake
	}
	data, err := json.Marshal(map[string]any{"dns": config, "route": map[string]any{"rule_set": lists}, "log": map[string]any{"disabled": true}})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := singjson.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := box.New(box.Options{Context: ctx, Options: parsed})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	if err = instance.Start(); err != nil {
		t.Fatal(err)
	}
	router := service.FromContext[adapter.DNSRouter](ctx)
	for _, tc := range []struct{ host, want string }{
		{"wx.mail.qq.com", "192.0.2.4/32"}, {"res.wx.qq.com", "192.0.2.5/32"}, {"qq-web.cdn-go.cn", "192.0.2.6/32"},
		{"via-proxy.qq.com", fakeIPv4}, {"blocked.qq.com", fakeIPv4}, {"proxy-list.cn", fakeIPv4}, {"other.example", fakeIPv4},
	} {
		req, cancel := context.WithTimeout(adapter.WithContext(ctx, &adapter.InboundContext{Inbound: InboundTag}), 3*time.Second)
		msg, err := router.Exchange(req, new(dns.Msg).SetQuestion(dns.Fqdn(tc.host), dns.TypeA), adapter.DNSQueryOptions{})
		cancel()
		if err != nil || msg == nil || len(msg.Answer) != 1 {
			t.Fatalf("%s DNS result %v, err=%v", tc.host, msg, err)
		}
		a, ok := msg.Answer[0].(*dns.A)
		if !ok || !netip.MustParsePrefix(tc.want).Contains(netip.MustParseAddr(a.A.String())) {
			t.Errorf("%s got %v, want %s", tc.host, msg.Answer, tc.want)
		}
	}
}
