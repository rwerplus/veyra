package tun

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// This validates native option types and generated semantics only. It never
// starts sing-box, touches OS networking or attempts permission escalation.
const embeddedFixture = `{
  "log":{"level":"warn"},
  "inbounds":[{"type":"mixed","tag":"mixed-in","listen":"127.0.0.1","listen_port":2080}],
  "outbounds":[
    {"type":"socks","tag":"proxy","server":"upstream.example.test","server_port":1080},
    {"type":"direct","tag":"direct"},
    {"type":"socks","tag":"node-2","server":"192.0.2.7","server_port":1081},
    {"type":"selector","tag":"policy-group","outbounds":["node-2","proxy"],"default":"proxy"}
  ],
  "route":{"rules":[{"action":"sniff"},{"domain":["example.test"],"action":"route","outbound":"policy-group"}],"find_process":true,"final":"proxy"}
}`

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal(b, &data); err != nil {
		t.Fatal(err)
	}
	return data
}
func TestDualStackNativeConfigAndProtectedBootstrap(t *testing.T) {
	opts := DefaultOptions()
	// Independent fixed encrypted resolver for node hostname bootstrap.
	opts.Bootstrap = Resolver{IP: "9.9.9.9", ServerName: "dns.quad9.net", Path: "/dns-query"}
	raw, err := Build(context.Background(), []byte(embeddedFixture), opts)
	if err != nil {
		t.Fatal(err)
	}
	original, got := decode(t, []byte(embeddedFixture)), decode(t, raw)
	in := got["inbounds"].([]any)
	tun := in[1].(map[string]any)
	if tun["auto_route"] != true || tun["strict_route"] != true || tun["type"] != "tun" {
		t.Fatal("missing actual TUN configuration")
	}
	if !reflect.DeepEqual(tun["address"], []any{opts.Spec.IPv4.String(), opts.Spec.IPv6.String()}) ||
		!reflect.DeepEqual(tun["route_address"], []any{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"}) {
		t.Fatal("dual-stack route incomplete")
	}
	if !reflect.DeepEqual(original["inbounds"].([]any)[0], in[0]) {
		t.Fatal("mixed inbound unexpectedly modified")
	}
	out := got["outbounds"].([]any)
	if !reflect.DeepEqual(out[0].(map[string]any)["domain_resolver"], map[string]any{"server": BootstrapTag}) {
		t.Fatal("domain proxy not using explicit bootstrap")
	}
	if _, exists := out[2].(map[string]any)["domain_resolver"]; exists {
		t.Fatal("IP node requires no bootstrap")
	}
	if !reflect.DeepEqual(original["outbounds"].([]any)[3], out[3]) {
		t.Fatal("policy group modified")
	}
	dns := got["dns"].(map[string]any)
	servers := dns["servers"].([]any)
	if dns["final"] != DNSTag || len(servers) != 2 {
		t.Fatal("unexpected DNS default/fallback")
	}
	normal, bootstrap := servers[0].(map[string]any), servers[1].(map[string]any)
	if normal["type"] != "https" || normal["detour"] != "proxy" || bootstrap["type"] != "https" {
		t.Fatal("DNS routing is not explicit and encrypted")
	}
	if _, exists := bootstrap["detour"]; exists {
		t.Fatal("sing-box 1.12 rejects detours to an empty direct outbound; bootstrap must use its bound native direct dialer")
	}
	if bootstrap["server"] != opts.Bootstrap.IP || bootstrap["path"] != opts.Bootstrap.Path || bootstrap["tls"].(map[string]any)["server_name"] != opts.Bootstrap.ServerName {
		t.Fatal("bootstrap did not preserve its separate fixed IP and TLS verification identity")
	}
	for _, s := range []map[string]any{normal, bootstrap} {
		if s["tls"].(map[string]any)["insecure"] != false || s["tls"].(map[string]any)["enabled"] != true {
			t.Fatal("TLS verification weakened")
		}
	}
	route := got["route"].(map[string]any)
	rules := route["rules"].([]any)
	if route["auto_detect_interface"] != true || !reflect.DeepEqual(route["default_domain_resolver"], map[string]any{"server": DNSTag}) || rules[1].(map[string]any)["action"] != "hijack-dns" || rules[2].(map[string]any)["action"] != "hijack-dns" {
		t.Fatal("routing loop/DNS interception configuration incomplete")
	}
	if !reflect.DeepEqual(rules[3], original["route"].(map[string]any)["rules"].([]any)[1]) {
		t.Fatal("existing rule changed")
	}
}
func TestIPOnlyAndDirectModeNativeDNS(t *testing.T) {
	opts := DefaultOptions()
	opts.DirectDNS = true
	raw := strings.Replace(embeddedFixture, "upstream.example.test", "192.0.2.6", 1)
	data, err := Build(context.Background(), []byte(raw), opts)
	if err != nil {
		t.Fatal(err)
	}
	dns := decode(t, data)["dns"].(map[string]any)
	servers := dns["servers"].([]any)
	if len(servers) != 1 {
		t.Fatal("direct mode should use encrypted direct DNS, without a redundant bootstrap")
	}
	server := servers[0].(map[string]any)
	if _, exists := server["detour"]; exists || server["type"] != "https" || server["tls"].(map[string]any)["insecure"] != false {
		t.Fatal("direct mode must use the pinned native direct DNS dialer, not an empty direct outbound, with preserved TLS verification")
	}
}
func TestTUNRejectsUnsafeOrAmbiguousConfigs(t *testing.T) {
	opts := DefaultOptions()
	for i, raw := range []string{
		strings.Replace(embeddedFixture, `"listen":"127.0.0.1"`, `"listen":"0.0.0.0"`, 1),
		strings.Replace(embeddedFixture, `"log":{"level":"warn"}`, `"log":{"level":"warn"},"dns":{"servers":[]}`, 1),
		strings.Replace(embeddedFixture, `"server":"upstream.example.test"`, `"server":"upstream.example.test","domain_resolver":"other"`, 1),
		strings.Replace(embeddedFixture, `"find_process":true`, `"find_process":true,"default_interface":"eth0"`, 1),
	} {
		if b, err := Build(context.Background(), []byte(raw), opts); err == nil || len(b) != 0 {
			t.Fatalf("case %d accepted", i)
		}
	}
	for i, r := range []Resolver{{IP: "127.0.0.1", ServerName: "cloudflare-dns.com", Path: "/dns-query"}, {IP: "resolver.example.test", ServerName: "resolver.example.test", Path: "/dns-query"}, {IP: "1.1.1.1", ServerName: "", Path: "/dns-query"}, {IP: "1.1.1.1", ServerName: "cloudflare-dns.com", Path: "/dns-query?secret=bad"}} {
		opts.DNS = r
		if b, err := Build(context.Background(), []byte(embeddedFixture), opts); err == nil || len(b) != 0 {
			t.Fatalf("unsafe resolver %d accepted", i)
		}
	}
}

func TestCustomInterfaceNameInSingBoxConfig(t *testing.T) {
	for _, platform := range []string{"windows", "linux", "darwin"} {
		opts := DefaultOptions()
		opts.Spec.Platform = platform
		opts.Spec.InterfaceName = "Office_2-VPN"
		if platform == "darwin" {
			opts.Spec.InterfaceName = ""
		}
		raw, err := Build(context.Background(), []byte(embeddedFixture), opts)
		if err != nil {
			t.Fatal(err)
		}
		in := decode(t, raw)["inbounds"].([]any)[1].(map[string]any)
		name, present := in["interface_name"]
		if platform == "darwin" && present || platform != "darwin" && name != "Office_2-VPN" {
			t.Fatalf("%s: unexpected interface %v", platform, name)
		}
	}
}
