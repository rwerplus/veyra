package mihomo

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const fixtureSecret = "a-private-generated-control-secret"

func TestPrepareNativeConfigPreservesPolicyAndOwnsListeners(t *testing.T) {
	raw := []byte(`mixed-port: 7890
port: 7891
allow-lan: true
bind-address: "*"
external-controller: "0.0.0.0:9090"
external-controller-tls: "0.0.0.0:9443"
external-controller-unix: "/tmp/unsafe.sock"
external-controller-pipe: "\\unsafe"
external-doh-server: /dns-query
secret: old-user-secret
tun: {enable: true, auto-route: true}
mode: global
dns:
  enable: true
  listen: "0.0.0.0:1053"
  nameserver: [1.1.1.1]
proxies:
  - {name: alpha, type: socks5, server: 127.0.0.1, port: 1080, username: demo, password: private-node-value}
proxy-groups:
  - {name: route, type: select, proxies: [alpha, DIRECT]}
rules: ["DOMAIN,example.test,route", "MATCH,DIRECT"]
`)
	got, err := Prepare(raw, 18080, 19090, fixtureSecret)
	if err != nil {
		t.Fatal(err)
	}
	var original, prepared map[string]any
	if err = yaml.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal(got, &prepared); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mode", "proxies", "proxy-groups", "rules"} {
		if !reflect.DeepEqual(original[k], prepared[k]) {
			t.Fatalf("native %s changed", k)
		}
	}
	if prepared["mixed-port"] != 18080 || prepared["port"] != 0 || prepared["allow-lan"] != false || prepared["bind-address"] != "127.0.0.1" || prepared["external-controller"] != "127.0.0.1:19090" || prepared["secret"] != fixtureSecret {
		t.Fatal("supervisor listener settings not enforced")
	}
	for _, k := range []string{"external-controller-tls", "external-controller-unix", "external-controller-pipe", "external-doh-server"} {
		if prepared[k] != "" {
			t.Fatalf("unsafe controller: %s", k)
		}
	}
	if prepared["tun"].(map[string]any)["enable"] != false {
		t.Fatal("TUN not disabled")
	}
	dns := prepared["dns"].(map[string]any)
	if dns["enable"] != true || dns["listen"] != nil || !reflect.DeepEqual(dns["nameserver"], []any{"1.1.1.1"}) {
		t.Fatal("DNS listener or resolver settings wrong")
	}
	if strings.Contains(string(got), "old-user-secret") {
		t.Fatal("old controller secret retained")
	}
}
func TestPrepareRejectsUnsafeOrAmbiguousNativeConfig(t *testing.T) {
	fixtures := []string{
		"proxies: []\nproxies: []",
		"proxies: &a []\nproxy-groups: *a",
		"proxies: []\n---\nrules: []",
		"external-ui: /tmp/ui",
		"proxy-providers: {p: {type: file, path: /tmp/credentials}}",
		"rule-providers: {r: {type: file, path: /tmp/credentials}}",
		"listeners: [{type: socks, port: 9999}]",
		"iptables: {enable: true}",
		"ntp: {enable: true, write-to-system: true}",
		"proxies: [{name: p, type: ssh, private-key: /tmp/private}]",
		"proxies: [{name: p, type: ss, plugin: custom, password: secret}]",
		"proxies: [{name: p, type: trojan, skip-cert-verify: true}]",
		"proxy-groups: [{name: p, type: select, use: [provider]}]",
		"rules: ['AND,((DOMAIN,a.test),(RULE-SET,missing)),DIRECT']",
		"mode: unknown",
		"proxies: {wrong: shape}",
	}
	for i, raw := range fixtures {
		if got, err := Prepare([]byte(raw), 18080, 19090, fixtureSecret); err == nil || len(got) != 0 {
			t.Errorf("fixture %d accepted", i)
		}
	}
}
func TestNativeCLI(t *testing.T) {
	if got := RunArgs("cfg.yml", "data"); !reflect.DeepEqual(got, []string{"-d", "data", "-f", "cfg.yml"}) {
		t.Fatal(got)
	}
	if got := CheckArgs("cfg.yml", "data"); !reflect.DeepEqual(got, []string{"-d", "data", "-f", "cfg.yml", "-t"}) {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(VersionArgs(), []string{"-v"}) {
		t.Fatal("wrong version arg")
	}
}
