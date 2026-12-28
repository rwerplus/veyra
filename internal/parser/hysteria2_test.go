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

func TestHY2ExtendedURIParametersAndRejections(t *testing.T) {
	// 1. Combined real-world parameters from 3x-ui / Shadowrocket / Hiddify / v2rayN
	uri := "hysteria2://pw%40secret@example.invalid:443?" +
		"SNI=sni.example.invalid&security=tls&type=udp&protocol=hysteria2&fp=chrome" +
		"&upmbps=0&downmbps=1Gbps&fastopen=1&tfo=1&lazy=1&udp=1&cwnd=32" +
		"&ports=20000:20010;30000-30010&hop-interval=15-30&disable_mtu_discovery=1" +
		"&idle_timeout=30s&keep_alive_period=10s&recv_window=15728640&recv_window_conn=64MiB" +
		"&bbr_profile=standard&initial_packet_size=1280&max_concurrent_streams=64" +
		"&obfs=salamander&obfsParam=obfs-pw&flag=HK#香港 100%"
	p, err := ParseLink(uri)
	if err != nil {
		t.Fatalf("extended HY2 URI rejected: %v", err)
	}
	if p.Name != "香港 100%" {
		t.Fatalf("unescaped percent in fragment lost: got %q", p.Name)
	}
	c, err := DecodeNodeConfig(p.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	if c.SNI != "sni.example.invalid" || c.UpMbps != 0 || c.DownMbps != 1000 ||
		c.Obfs != "salamander" || c.ObfsPassword != "obfs-pw" ||
		strings.Join(c.ServerPorts, ",") != "20000:20010,30000:30010" ||
		c.HopInterval != "15s" || c.HopIntervalMax != "30s" ||
		!c.DisablePathMTUDiscovery || c.IdleTimeout != "30s" || c.KeepAlivePeriod != "10s" ||
		c.StreamReceiveWindow != 15728640 || c.ConnectionReceiveWindow != 64<<20 ||
		c.BBRProfile != "standard" || c.InitialPacketSize != 1280 || c.MaxConcurrentStreams != 64 ||
		c.Fingerprint != "" || c.RawURI != uri {
		t.Fatalf("extended HY2 config mismatch: %+v", c)
	}

	// 2. peer alias, obfs=none, kbps rounding, udp=0 -> network=tcp, remarks fallback
	p2, err := ParseLink("hy2://secret@example.invalid:8443?peer=peer.example.invalid&up=500kbps&down=0Mbps&obfs=none&udp=0&remarks=My%20HY2")
	if err != nil {
		t.Fatalf("peer/obfs=none/remarks URI rejected: %v", err)
	}
	c2, err := DecodeNodeConfig(p2.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Name != "My HY2" || c2.SNI != "peer.example.invalid" || c2.UpMbps != 1 || c2.DownMbps != 0 || c2.Obfs != "" || c2.Network != "tcp" {
		t.Fatalf("peer/obfs=none/udp=0 mismatch: name=%q cfg=%+v", p2.Name, c2)
	}

	// 3. 3x-ui v3.5+ finalmask (fm) with salamander + udphop
	fmJSON := `{"udp":[{"type":"salamander","settings":{"password":"fm-obfs-pw"}},{"type":"udphop","settings":{"remotePorts":"20000-20020","intervalMin":10,"intervalMax":25}}]}`
	p3, err := ParseLink("hysteria2://secret@example.invalid:443?obfs=salamander&obfs-password=fm-obfs-pw&fm=" + strings.ReplaceAll(strings.ReplaceAll(fmJSON, "{", "%7B"), "}", "%7D"))
	if err != nil {
		t.Fatalf("3x-ui fm URI rejected: %v", err)
	}
	c3, err := DecodeNodeConfig(p3.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	if c3.Obfs != "salamander" || c3.ObfsPassword != "fm-obfs-pw" ||
		strings.Join(c3.ServerPorts, ",") != "20000:20020" ||
		c3.HopInterval != "10s" || c3.HopIntervalMax != "25s" {
		t.Fatalf("3x-ui fm fields mismatch: %+v", c3)
	}

	// 4. Strict rejections without credential or value leakage
	badURIs := []string{
		"hy2://secret@example.invalid:443?sni=a&SNI=b",
		"hy2://secret@example.invalid:443?pcs=deadbeef",
		"hy2://secret@example.invalid:443?vcn=example.invalid",
		"hy2://secret@example.invalid:443?fingerprint=deadbeef",
		"hy2://secret@example.invalid:443?fp=deadbeef1234",
		"hy2://secret@example.invalid:443?ca=private-ca",
		"hy2://secret@example.invalid:443?ca_str=private-ca",
		"hy2://secret@example.invalid:443?disable_sni=1",
		"hy2://secret@example.invalid:443?obfs=gecko&obfs-password=private",
		"hy2://secret@example.invalid:443?realm=private",
		"hy2://secret@example.invalid:443?unknown=private",
		"hy2://secret@example.invalid:443?hop-interval=30-10",
		"hy2://secret@example.invalid:443?fm=%7B%22udp%22%3A%5B%7B%22type%22%3A%22gecko%22%7D%5D%7D",
		"hy2://secret@example.invalid:443?fm=%7B%22udp%22%3A%5B%7B%22type%22%3A%22sudoku%22%7D%5D%7D",
		"hy2://secret@example.invalid:443?obfs=salamander&obfs-password=one&fm=%7B%22udp%22%3A%5B%7B%22type%22%3A%22salamander%22%2C%22settings%22%3A%7B%22password%22%3A%22two%22%7D%7D%5D%7D",
	}
	for _, bad := range badURIs {
		ps, errs := ParseBatch(bad)
		if len(ps) != 0 || len(errs) != 1 {
			t.Fatalf("expected rejection for %q, got %d profiles / %v", bad, len(ps), errs)
		}
		msg := errs[0].Error()
		for _, leaked := range []string{"secret", "private", "deadbeef", "example.invalid"} {
			if strings.Contains(msg, leaked) {
				t.Fatalf("error leaked sensitive token %q: %s", leaked, msg)
			}
		}
	}
}

func TestClashHY2ExtendedFields(t *testing.T) {
	p, errs := ParseBatch(`proxies:
  - name: Extended
    type: hysteria2
    server: example.invalid
    port: 443
    mport: 20000:20010
    hop-interval: 15-30
    password: fixture
    servername: sni.example.invalid
    up: 0
    down: 200 Mbps
    obfs: none
    tfo: true
    fast-open: true
    disable-mtu-discovery: true
    client-fingerprint: chrome
    init-stream-receive-window: 8388608
    max-stream-receive-window: 16777216
    init-conn-receive-window: 20971520
    max-conn-receive-window: 67108864
`)
	if len(errs) != 0 || len(p) != 1 {
		t.Fatalf("expected extended Clash HY2 node, got %d %v", len(p), errs)
	}
	c, err := DecodeNodeConfig(p[0].ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	if p[0].Port != 443 || c.SNI != "sni.example.invalid" || c.UpMbps != 0 || c.DownMbps != 200 ||
		c.Obfs != "" || !c.DisablePathMTUDiscovery || c.HopInterval != "15s" || c.HopIntervalMax != "30s" ||
		strings.Join(c.ServerPorts, ",") != "20000:20010" ||
		c.StreamReceiveWindow != 16777216 || c.ConnectionReceiveWindow != 67108864 {
		t.Fatalf("extended Clash HY2 fields mismatch: %+v", c)
	}

	// Single-port Clash HY2 with hop-interval is accepted (builder emits hop_interval only with server_ports)
	p2, errs := ParseBatch(`proxies:
  - name: SingleHop
    type: hy2
    server: example.invalid
    port: 443
    hop-interval: 30
    password: fixture
`)
	if len(errs) != 0 || len(p2) != 1 {
		t.Fatalf("expected single-port Clash HY2 with hop-interval, got %d %v", len(p2), errs)
	}
}
