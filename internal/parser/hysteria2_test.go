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

func TestClashMultiProtocolNodeImport(t *testing.T) {
	p, errs := ParseBatch(`proxies:
  - name: HK-VLESS-Reality
    type: vless
    server: hk.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
    servername: www.microsoft.com
    client-fingerprint: chrome
    flow: xtls-rprx-vision
    reality-opts:
      public-key: testpubkey123
      short-id: 1a2b3c
  - name: JP-VMess-WS
    type: vmess
    server: jp.example.com
    port: 443
    uuid: 22222222-2222-2222-2222-222222222222
    alterId: 0
    cipher: auto
    tls: true
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: cdn.example.com
  - name: SG-Trojan
    type: trojan
    server: sg.example.com
    port: 443
    password: secretpassword
    sni: sg.example.com
  - name: US-SS
    type: ss
    server: us.example.com
    port: 8388
    cipher: aes-128-gcm
    password: sspassword
  - name: TW-TUIC
    type: tuic
    server: tw.example.com
    port: 443
    uuid: 33333333-3333-3333-3333-333333333333
    password: tuicpassword
    congestion-controller: bbr
`)
	if len(errs) != 0 || len(p) != 5 {
		t.Fatalf("expected 5 Clash nodes without error, got count=%d errs=%v", len(p), errs)
	}
	c0, err := DecodeNodeConfig(p[0].ConfigJSON)
	if err != nil || !c0.Reality || c0.RealityPubKey != "testpubkey123" || c0.Flow != "xtls-rprx-vision" {
		t.Fatalf("VLESS Reality fields lost: %+v %v", c0, err)
	}
	c1, err := DecodeNodeConfig(p[1].ConfigJSON)
	if err != nil || c1.Network != "ws" || c1.Path != "/ws" || c1.Host != "cdn.example.com" {
		t.Fatalf("VMess WS fields lost: %+v %v", c1, err)
	}
}
