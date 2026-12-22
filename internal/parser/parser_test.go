package parser

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestParseAllProtocols(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"JP-Tokyo-VMess","add":"jp.example.com","port":443,"id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"auto","net":"ws","host":"ws.example.com","path":"/vmess","tls":"tls","sni":"jp.example.com"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	ssSIP002 := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:secretpass")) + "@sg.example.com:8388#SG-Node-01"
	ssLegacy := "ss://" + base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:mypass@de.example.com:9000")) + "#DE-Legacy"

	cases := []struct {
		name     string
		uri      string
		wantProt string
		wantHost string
		wantPort int
		wantCC   string
	}{
		{
			name:     "vless reality",
			uri:      "vless://22222222-2222-2222-2222-222222222222@hk.example.com:443?security=reality&sni=www.cloudflare.com&fp=chrome&pbk=AbCdEf1234567890&sid=a1b2&flow=xtls-rprx-vision#HK-IEPL-01",
			wantProt: "vless",
			wantHost: "hk.example.com",
			wantPort: 443,
			wantCC:   "HK",
		},
		{
			name:     "vmess ws tls",
			uri:      vmessURI,
			wantProt: "vmess",
			wantHost: "jp.example.com",
			wantPort: 443,
			wantCC:   "JP",
		},
		{
			name:     "ss sip002",
			uri:      ssSIP002,
			wantProt: "ss",
			wantHost: "sg.example.com",
			wantPort: 8388,
			wantCC:   "SG",
		},
		{
			name:     "ss legacy",
			uri:      ssLegacy,
			wantProt: "ss",
			wantHost: "de.example.com",
			wantPort: 9000,
			wantCC:   "DE",
		},
		{
			name:     "trojan grpc",
			uri:      "trojan://supersecret@us.example.com:443?sni=us.example.com&type=grpc&serviceName=tun#US-West-Trojan",
			wantProt: "trojan",
			wantHost: "us.example.com",
			wantPort: 443,
			wantCC:   "US",
		},
		{
			name:     "hysteria2",
			uri:      "hy2://hy2pass@tw.example.com:8443?sni=tw.example.com&obfs=salamander&obfs-password=obfspw&insecure=1#TW-HY2",
			wantProt: "hy2",
			wantHost: "tw.example.com",
			wantPort: 8443,
			wantCC:   "TW",
		},
		{
			name:     "tuic",
			uri:      "tuic://33333333-3333-3333-3333-333333333333:tuicpw@uk.example.com:443?sni=uk.example.com&congestion_control=bbr&alpn=h3#UK-TUIC",
			wantProt: "tuic",
			wantHost: "uk.example.com",
			wantPort: 443,
			wantCC:   "GB",
		},
		{
			name:     "socks5",
			uri:      "socks5://alice:bob@127.0.0.1:1080#Local-SOCKS",
			wantProt: "socks",
			wantHost: "127.0.0.1",
			wantPort: 1080,
		},
		{
			name:     "http",
			uri:      "http://user:pass@proxy.example.com:8080#Corp-HTTP",
			wantProt: "http",
			wantHost: "proxy.example.com",
			wantPort: 8080,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := ParseLink(tc.uri)
			if err != nil {
				t.Fatalf("ParseLink failed: %v", err)
			}
			if p.Protocol != tc.wantProt || p.Address != tc.wantHost || p.Port != tc.wantPort {
				t.Fatalf("got (%s, %s:%d), want (%s, %s:%d)", p.Protocol, p.Address, p.Port, tc.wantProt, tc.wantHost, tc.wantPort)
			}
			if tc.wantCC != "" && p.CountryCode != tc.wantCC {
				t.Fatalf("got country %q, want %q", p.CountryCode, tc.wantCC)
			}
			cfg, err := DecodeNodeConfig(p.ConfigJSON)
			if err != nil {
				t.Fatalf("DecodeNodeConfig failed: %v", err)
			}
			if cfg.RawURI != tc.uri {
				t.Fatalf("RawURI not preserved")
			}
		})
	}
}

func TestParseBatchPlainAndBase64(t *testing.T) {
	lines := strings.Join([]string{
		"# comment line",
		"socks5://127.0.0.1:1080#NodeA",
		"not-a-valid-uri",
		"trojan://pass@example.com:443#NodeB",
	}, "\n")

	profiles, errs := ParseBatch(lines)
	if len(profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(profiles))
	}
	if len(errs) != 1 {
		t.Fatalf("expected 1 error for malformed line, got %d", len(errs))
	}

	// Base64 subscription blob
	b64 := base64.StdEncoding.EncodeToString([]byte("socks5://10.0.0.1:1080#Sub1\nhttp://10.0.0.2:8080#Sub2\n"))
	subProfiles, subErrs := ParseBatch(b64)
	if len(subErrs) != 0 || len(subProfiles) != 2 {
		t.Fatalf("expected 2 base64 profiles with 0 errs, got %d profiles, %d errs", len(subProfiles), len(subErrs))
	}
}
