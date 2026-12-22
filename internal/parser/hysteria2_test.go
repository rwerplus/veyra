package parser

import (
	"strings"
	"testing"
)

func TestHY2MultiPortAndSensitiveParameters(t *testing.T) {
	p, e := ParseLink("hy2://alice:password@[2001:db8::1]:443,5000-6000/?sni=example.com&obfs=salamander&obfs-password=obfs#A")
	if e != nil {
		t.Fatal(e)
	}
	c, e := DecodeNodeConfig(p.ConfigJSON)
	if e != nil {
		t.Fatal(e)
	}
	if p.Port != 443 || p.Address != "2001:db8::1" || c.Password != "alice:password" || strings.Join(c.ServerPorts, ",") != "443:443,5000:6000" {
		t.Fatal("HY2 authority or ranges not preserved")
	}
	for _, u := range []string{
		"hy2://secret@localhost:70000", "hy2://secret@localhost:123-12", "hy2://secret@localhost:443/?pinSHA256=deadbeef",
		"hy2://secret@localhost:443/?ech=abc", "hy2://secret@localhost:443/?obfs=gecko&obfs-password=private",
		"hy2://secret@localhost:443/?sni=a&sni=b",
	} {
		p, e := ParseBatch(u)
		if len(p) != 0 || len(e) != 1 || strings.Contains(e[0].Error(), "secret") || strings.Contains(e[0].Error(), "private") {
			t.Fatal("unsafe or unsupported HY2 accepted or credential exposed")
		}
	}
}
func TestClashHY2NodeImport(t *testing.T) {
	p, errs := ParseBatch(`proxies:
  - name: Fixture
    type: hysteria2
    server: example.invalid
    port: 443
    ports: 443,5000-6000
    hop-interval: 20
    password: fixture
    sni: example.invalid
    up: 10 Mbps
    down: 50 Mbps
    obfs: salamander
    obfs-password: sample
    alpn: [h3]
`)
	if len(errs) != 0 || len(p) != 1 {
		t.Fatalf("expected real HY2 YAML profile, got %d %v", len(p), errs)
	}
	c, e := DecodeNodeConfig(p[0].ConfigJSON)
	if e != nil || c.HopInterval != "20s" || c.UpMbps != 10 || len(c.ServerPorts) != 2 || c.DownMbps != 50 || c.ObfsPassword != "sample" {
		t.Fatal("HY2 YAML fields were lost")
	}
	_, errs = ParseBatch(`proxies:
  - name: Fixture
    type: hysteria2
    server: example.invalid
    password: fixture
    fingerprint: deadbeef
`)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "指纹") || strings.Contains(errs[0].Error(), "fixture") {
		t.Fatal("security-sensitive field silently dropped")
	}
}
