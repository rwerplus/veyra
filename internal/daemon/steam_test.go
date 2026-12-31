package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/core/rulesets"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

func TestSteamMatching(t *testing.T) {
	rp := &storage.RoutingProfile{Name: "绕过中国大陆", IsPreset: true, FinalOutbound: "proxy"}
	rules, err := builder.RoutingLists(rp, nil, storage.PolicyDocument{}, nil)
	if err != nil || len(rules) != 3 {
		t.Fatalf("expected three offline groups: %v, %v", rules, err)
	}
	match := func(host, name, action string) {
		t.Helper()
		req := api.TestRuleReq{Target: host, ProcessName: "steam.exe"}
		got := evaluateRoutingTarget(req, rp, rules, nil)
		if got.MatchedRule != name || got.Action != action {
			t.Fatalf("%s: got %+v, want %s → %s", host, got, name, action)
		}
	}
	for i, g := range builder.SteamGroups() {
		if n := len(g.Domains) + len(g.DomainSuffixes); n != []int{2, 25, 12}[i] {
			t.Fatalf("%s: unexpected domain count %d", g.Name, n)
		}
		for _, name := range g.DomainSuffixes {
			match(name, g.Name, g.DefaultOutbound)
			match("edge."+name, g.Name, g.DefaultOutbound)
		}
		for _, name := range g.Domains {
			match(name, g.Name, g.DefaultOutbound)
			match("other."+name, "默认兜底策略 (Final)", "proxy")
		}
	}
	match("CM.STEAMPOWERED.COM.:27017", "Steam 客户端连接", "direct")
	match("cache10-lax1.steamcontent.com", "Steam 游戏下载", "direct")
	match("https://store.steampowered.com/login/", "Steam 商店与社区", "proxy")
	for _, other := range []string{"notsteamcontent.com", "steamserver.net.example", "other.akamaized.net", "127.0.0.1"} {
		match(other, "默认兜底策略 (Final)", "proxy")
	}

	custom := storage.RoutingRule{Enabled: true, Name: "用户规则", Action: "block", ConditionsJSON: `{"domains":["store.steampowered.com"]}`}
	p := storage.PolicyDocument{Steam: map[string]string{"steam-download": "proxy"}}
	rules, err = builder.RoutingLists(rp, []storage.RoutingRule{custom}, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	match("store.steampowered.com", "用户规则", "block")
	match("cache.steamcontent.com", "Steam 游戏下载", "proxy")
	match("cmp3-hkg1.steamserver.net", "Steam 客户端连接", "direct")
	match("steamcommunity.com", "Steam 商店与社区", "proxy")
	for _, other := range []*storage.RoutingProfile{{Name: "全局代理", IsPreset: true}, {Name: "直连模式", IsPreset: true}, {Name: "自定义"}} {
		if got, err := builder.RoutingLists(other, nil, p, nil); err != nil || len(got) != 0 {
			t.Fatalf("Steam rules leaked into %s: %v, %v", other.Name, got, err)
		}
	}
}

func TestSteamPolicyValidation(t *testing.T) {
	for _, choices := range []map[string]string{
		{"steam-download": "block"}, {"steam-session": ""}, {"steam-store": "group:other"}, {"typo": "direct"},
	} {
		if _, err := builder.ValidatePolicy(storage.PolicyDocument{Steam: choices}, nil); err == nil {
			t.Fatalf("accepted invalid choices: %v", choices)
		}
	}
	doc := storage.PolicyDocument{Steam: map[string]string{"steam-download": "proxy"}}
	doc.Clone().Steam["steam-download"] = "direct"
	if doc.Steam["steam-download"] != "proxy" {
		t.Fatal("editing a draft changed the original policy")
	}
}

// Send a real SOCKS request to a loopback IP and let the core sniff its Host.
// The two independent listeners identify the actual exit without external DNS,
// Steam credentials, or any change to the machine's proxy or TUN.
func TestSteamLiveSwitch(t *testing.T) {
	var lists *rulesets.Collection
	var err error
	if dir := os.Getenv("VELORA_TEST_RULE_DIRECTORY"); dir != "" {
		lists, err = rulesets.Load(dir)
	} else {
		lists, err = rulesets.Bootstrap(t.Context(), t.TempDir())
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, host, next   string
		initial, changed byte
	}{
		{"steam-session", "cmp3-hkg1.steamserver.net", "proxy", 'D', 'P'},
		{"steam-download", "cache10-lax1.steamcontent.com", "proxy", 'D', 'P'},
		{"steam-store", "store.steampowered.com", "direct", 'P', 'D'},
	} {
		t.Run(tc.id, func(t *testing.T) {
			ctx := t.Context()
			payload := "GET /fixture HTTP/1.1\r\nHost: " + tc.host + "\r\n\r\n"
			direct := markerEndpointWithPayload(t, 'D', false, payload)
			proxy := markerEndpointWithPayload(t, 'P', true, payload)
			d, err := New(ctx, Options{Endpoint: api.DefaultEndpoint(filepath.Join(t.TempDir(), "private")), DBPath: ":memory:", SysProxy: sysproxy.NewMemoryManager()})
			if err != nil {
				t.Fatal(err)
			}
			defer d.Shutdown(context.Background())
			d.lists.active.Store(lists)
			settings := storage.DefaultSettings()
			settings.AutoSetSystemProxy = false
			settings.MixedPort = pickFreePort(t)
			if err := d.repo.SaveSettings(ctx, settings); err != nil {
				t.Fatal(err)
			}
			p, err := d.repo.CreateProfile(ctx, &storage.Profile{GroupID: 1, Name: "Steam QA", Protocol: "socks", Address: "127.0.0.1", Port: proxy.Addr().(*net.TCPAddr).Port, ConfigJSON: "{}"})
			if err != nil {
				t.Fatal(err)
			}
			if w := startFixtureProfile(d, p.ID); w.Code != http.StatusOK {
				t.Fatal(w.Body)
			}
			probe := func(want byte) {
				t.Helper()
				// 127.0.0.1 is covered by the general private list. The Steam
				// group must win both here and in the rule tester.
				routedMarkerWithPayload(t, settings.MixedPort, "127.0.0.1", direct.Addr().(*net.TCPAddr).Port, want, payload).Close()
				req, err := json.Marshal(api.TestRuleReq{Target: tc.host, DestinationIP: "127.0.0.1", ProcessName: "steam.exe"})
				if err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				d.handleTestRule(w, httptest.NewRequest(http.MethodPost, "/v1/routing/test", bytes.NewReader(req)))
				var result api.TestRuleResp
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Action != map[byte]string{'D': "direct", 'P': "proxy"}[want] {
					t.Fatalf("rule test disagrees with exit %c: %s", want, w.Body)
				}
				t.Log(tc.host, result.MatchedRule, result.Action)
			}
			probe(tc.initial)
			body, err := json.Marshal(storage.PolicyDocument{Steam: map[string]string{tc.id: tc.next}})
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			d.handlePolicy(w, httptest.NewRequest(http.MethodPost, "/v1/policy", bytes.NewReader(body)))
			if w.Code != http.StatusOK {
				t.Fatal(w.Body)
			}
			probe(tc.changed)
			doc, err := d.repo.LoadPolicy(ctx)
			if err != nil || doc.Steam[tc.id] != tc.next || doc.Revision != 1 {
				t.Fatal(doc, err)
			}
		})
	}
}
