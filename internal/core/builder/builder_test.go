package builder

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestBuildAndValidateAllProtocols(t *testing.T) {
	ctx := context.Background()
	vmessJSON := `{"v":"2","ps":"JP-VMess","add":"jp.example.com","port":443,"id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"auto","net":"ws","host":"ws.example.com","path":"/vmess","tls":"tls","sni":"jp.example.com"}`
	uris := []string{
		"vless://22222222-2222-2222-2222-222222222222@hk.example.com:443?security=reality&sni=www.cloudflare.com&fp=chrome&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=a1b2&flow=xtls-rprx-vision#HK-VLESS",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON)),
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:secret")) + "@sg.example.com:8388#SG-SS",
		"trojan://secretpw@us.example.com:443?sni=us.example.com&type=grpc&serviceName=tun#US-Trojan",
		"hy2://hy2pw@tw.example.com:8443?sni=tw.example.com&obfs=salamander&obfs-password=opw#TW-HY2",
		"tuic://33333333-3333-3333-3333-333333333333:tpw@uk.example.com:443?sni=uk.example.com&alpn=h3#UK-TUIC",
		"socks5://user:pass@127.0.0.1:1080#Local-SOCKS",
		"http://user:pass@proxy.example.com:8080#HTTP-Node",
	}

	rp := &storage.RoutingProfile{
		Name:          "Test Route",
		FinalOutbound: "proxy",
	}
	rules := []storage.RoutingRule{
		{
			Name:           "Direct LAN",
			Enabled:        true,
			ConditionsJSON: `{"ip_cidrs":["192.168.0.0/16","10.0.0.0/8"]}`,
			Action:         "direct",
		},
		{
			Name:           "Block Ads",
			Enabled:        true,
			ConditionsJSON: `{"domain_suffixes":["ads.example.com"]}`,
			Action:         "block",
		},
		{
			Name:           "Disabled Rule",
			Enabled:        false,
			ConditionsJSON: `{"domains":["ignored.example.com"]}`,
			Action:         "direct",
		},
	}

	settings := storage.DefaultSettings()

	for _, uri := range uris {
		p, err := parser.ParseLink(uri)
		if err != nil {
			t.Fatalf("ParseLink(%q) failed: %v", uri, err)
		}
		raw, err := Build(BuildInput{
			Profile:        p,
			RoutingProfile: rp,
			RoutingRules:   rules,
			Settings:       settings,
		})
		if err != nil {
			t.Fatalf("Build(%s) failed: %v", p.Protocol, err)
		}
		if strings.Contains(string(raw), "ignored.example.com") {
			t.Fatalf("disabled rule should not appear in compiled JSON")
		}
		opts, err := ParseAndValidate(ctx, raw)
		if err != nil {
			t.Fatalf("ParseAndValidate(%s) failed: %v\nJSON:\n%s", p.Protocol, err, string(raw))
		}
		if len(opts.Inbounds) != 1 || len(opts.Outbounds) != 2 {
			t.Fatalf("unexpected inbound/outbound counts for %s: %d / %d", p.Protocol, len(opts.Inbounds), len(opts.Outbounds))
		}
	}
}

func TestRejectUnsupportedTransportInsteadOfSilentFallback(t *testing.T) {
 profile, err := parser.ParseLink("vless://22222222-2222-2222-2222-222222222222@127.0.0.1:443?type=xhttp&security=reality&path=%2Ftest#fixture")
 if err != nil { t.Fatal(err) }
 if _, err = Build(BuildInput{Profile:profile,Settings:storage.DefaultSettings()}); err == nil || !strings.Contains(err.Error(), "XHTTP") { t.Fatalf("unsupported transport accepted: %v",err) }
}

func TestHY2ExtendedOptionsAndNoUTLS(t *testing.T) {
	p, err := parser.ParseLink("hysteria2://hy2pw@tw.example.com:443?sni=tw.example.com&ports=20000-20010&hop-interval=15-30&bbr_profile=standard&disable_mtu_discovery=1&idle_timeout=30s&keep_alive_period=10s&recv_window=16MiB&recv_window_conn=64MiB&initial_packet_size=1280&max_concurrent_streams=64&fp=chrome#HY2-Ext")
	if err != nil {
		t.Fatal(err)
	}
	// Inject a legacy fingerprint manually to confirm builder still strips utls on QUIC.
	cfg, err := parser.DecodeNodeConfig(p.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Fingerprint = "chrome"
	p.ConfigJSON, err = cfg.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Build(BuildInput{Profile: p, Settings: storage.DefaultSettings()})
	if err != nil {
		t.Fatalf("Build extended HY2 failed: %v", err)
	}
	if strings.Contains(string(raw), `"utls"`) {
		t.Fatalf("QUIC outbound must not contain utls block:\n%s", string(raw))
	}
	opts, err := ParseAndValidate(context.Background(), raw)
	if err != nil {
		t.Fatalf("ParseAndValidate extended HY2 failed: %v\nJSON:\n%s", err, string(raw))
	}
	if len(opts.Outbounds) != 2 {
		t.Fatalf("unexpected outbound count: %d", len(opts.Outbounds))
	}
}
