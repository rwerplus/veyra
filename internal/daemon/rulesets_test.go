package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/core/rulesets"
	"veyra/internal/core/singbox"
	"veyra/internal/core/tun"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

func TestFavoritesStayIndependent(t *testing.T) {
	d, err := New(t.Context(), Options{DBPath: ":memory:", SysProxy: sysproxy.NewMemoryManager()})
	if err != nil {
		t.Fatal(err)
	}
	defer d.repo.Close()
	p, err := d.repo.CreateProfile(t.Context(), &storage.Profile{GroupID: 1, Name: "test", Protocol: "socks", Address: "127.0.0.1", Port: 1234, ConfigJSON: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, true, false} {
		req := httptest.NewRequest(http.MethodPost, "/v1/profiles/favorite", strings.NewReader(fmt.Sprintf(`{"id":%d,"favorite":%t}`, p.ID, want)))
		w := httptest.NewRecorder()
		d.handleFavorite(w, req)
		cfg, err := d.repo.LoadSettings(t.Context())
		if err != nil || w.Code != 200 || len(cfg.FavoriteIDs) > 1 || (len(cfg.FavoriteIDs) == 1) != want {
			t.Fatal(err, w.Code, cfg.FavoriteIDs)
		}
	}
}

// A release check using the actual background worker. The caller opts into a
// network download by supplying an empty, isolated staging directory.
func TestReleaseRuleBootstrap(t *testing.T) {
	dir := os.Getenv("VELORA_TEST_RULE_BOOTSTRAP")
	if dir == "" {
		t.Skip("requires empty release rule directory")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("need an empty staging folder")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 130*time.Second)
	defer cancel()
	d, err := New(ctx, Options{DBPath: ":memory:", SysProxy: sysproxy.NewMemoryManager(), RuleDirectory: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer d.repo.Close()
	d.startRuleSets(ctx)
	defer func() { cancel(); d.wg.Wait() }()
	for {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		state := d.ruleSetStatus()
		if state.Error != "" {
			t.Fatal(state.Error)
		}
		if !state.Updating && !state.Bundled && state.Updated > 0 {
			if state.Applied || len(state.Lists) != len(rulesets.Providers()) {
				t.Fatal("incorrect state for idle engine", state)
			}
			count := 0
			for _, list := range state.Lists {
				if list.Count <= 0 {
					t.Fatal("missing list", list)
				}
				count += list.Count
			}
			t.Logf("automatic download: %d lists, %d entries", len(state.Lists), count)
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/routing/sets?tag=direct&query=taobao.com&offset=0", nil)
	w := httptest.NewRecorder()
	d.handleRuleSets(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "taobao.com") {
		t.Fatal("local list search failed", w.Code)
	}
}

func TestReleaseRouting(t *testing.T) {
	dir := os.Getenv("VELORA_TEST_RULE_DIRECTORY")
	if dir == "" {
		t.Skip("requires prepared release rule directory")
	}
	lists, err := rulesets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// The sniffed HTTP Host must agree with CONNECT. The old test marker's
	// .invalid suffix is itself a real match for the private network list.
	const payload = "GET /fixture HTTP/1.1\r\nHost: www.wikipedia.org\r\n\r\n"
	proxy, direct := markerEndpointWithPayload(t, 'P', true, payload), markerEndpoint(t, 'D', false)
	settings := storage.DefaultSettings()
	settings.MixedPort = pickFreePort(t)
	profile := &storage.Profile{ID: 1, Name: "QA", Protocol: "socks", Address: "127.0.0.1", Port: proxy.Addr().(*net.TCPAddr).Port, ConfigJSON: "{}"}
	rp := &storage.RoutingProfile{Name: "绕过中国大陆", IsPreset: true, FinalOutbound: "proxy"}
	input := builder.BuildInput{Profile: profile, Settings: settings, RoutingProfile: rp, RuleSets: lists}
	raw, err := builder.Build(input)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(raw, []byte(".srs")) != len(rulesets.Providers()) {
		t.Fatal("incomplete rule set references")
	}
	opts := tun.DefaultOptions()
	opts.FakeIP = true
	opts.SplitDNS = true
	tunConfig, err := tun.Build(ctx, raw, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := builder.ParseAndValidate(ctx, tunConfig); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(tunConfig, []byte("fakeip")) || bytes.Count(tunConfig, []byte(".srs")) != len(rulesets.Providers()) {
		t.Fatal("TUN lost rule sets or Fake-IP")
	}
	engine := singbox.NewEngine(func(level, msg string) {
		if level == "error" {
			t.Log(msg)
		}
	})
	if err := engine.Start(ctx, raw); err != nil {
		t.Fatal(err)
	}
	defer engine.Stop()
	// Only loopback endpoints are reachable in this test. The SOCKS marker
	// acknowledges a destination without resolving it or connecting upstream.
	routedMarker(t, settings.MixedPort, "127.0.0.1", direct.Addr().(*net.TCPAddr).Port, 'D').Close()
	routedMarkerWithPayload(t, settings.MixedPort, "www.wikipedia.org", 443, 'P', payload).Close()
	blocked, err := lists.Search("reject", "", 0)
	if err != nil || blocked.Total == 0 {
		t.Fatal("no blocked domain", err)
	}
	ad := strings.TrimPrefix(blocked.Entries[0], "+.")
	expectSocksRejected(t, settings.MixedPort, ad, direct, proxy)
	rules, err := builder.RoutingLists(rp, nil, storage.PolicyDocument{}, lists)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"www.wikipedia.org": "proxy", "www.taobao.com": "direct", "223.5.5.5": "direct", ad: "block"} {
		result := evaluateRoutingTarget(api.TestRuleReq{Target: host}, rp, rules, lists)
		if result.Action != want || !strings.Contains(result.Reason, "本地规则集") {
			t.Fatalf("unexpected rule for %s: %+v", host, result)
		}
		t.Log(host, result.MatchedRule, result.Action)
	}
	custom := storage.RoutingRule{Name: "manual", Enabled: true, Action: "block", ConditionsJSON: `{"rule_sets":["direct"],"ports":[8443]}`}
	input.RoutingRules = []storage.RoutingRule{custom}
	raw, err = builder.Build(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = builder.ParseAndValidate(ctx, raw); err != nil {
		t.Fatal(err)
	}
	rules, err = builder.RoutingLists(rp, input.RoutingRules, input.Policy, lists)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"www.taobao.com:8443": "block", "www.taobao.com:443": "direct"} {
		if got := evaluateRoutingTarget(api.TestRuleReq{Target: host}, rp, rules, lists); got.Action != want {
			t.Fatal(host, got)
		}
	}
	for _, name := range []string{"全局代理", "直连模式"} {
		rp.Name = name
		b, e := builder.Build(input)
		if e != nil || !json.Valid(b) || bytes.Contains(b, []byte("rule_set")) {
			t.Fatalf("rule sets leaked into %s", name)
		}
	}
}
