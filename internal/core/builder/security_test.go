package builder

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestMixedProxyNeverExposed(t *testing.T) {
	profile, err := parser.ParseLink("socks5://127.0.0.1:12345")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		addr    string
		lan, ok bool
	}{{"", false, true}, {"127.0.0.1", false, true}, {"::1", false, true}, {"0.0.0.0", false, false}, {"::", false, false}, {"192.168.1.1", false, false}, {"127.0.0.1", true, false}} {
		settings := storage.DefaultSettings()
		settings.AllowLAN = tc.lan
		settings.MixedListenAddr = tc.addr
		_, err := Build(BuildInput{Profile: profile, Settings: settings})
		if (err == nil) != tc.ok {
			t.Fatalf("mixed bind %q (lan=%t) expected valid=%t: %v", tc.addr, tc.lan, tc.ok, err)
		}
	}
}
func TestRejectImportedTLSBypass(t *testing.T) {
	profile, err := parser.ParseLink("trojan://fake@localhost:443?allowInsecure=1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Build(BuildInput{Profile: profile, Settings: storage.DefaultSettings()}); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatal("insecure TLS profile accepted")
	}
}

func TestAttachTLSNeverEmitsCertificateBypass(t *testing.T) {
	out := map[string]any{}
	attachTLS(out, parser.NodeConfig{Insecure: true}, true)
	tls, ok := out["tls"].(map[string]any)
	if !ok || tls["enabled"] != true || tls["insecure"] == true {
		t.Fatalf("unexpected TLS settings: %v", tls)
	}
}

func TestAuthenticatedLANCreatesOnlySeparateRestrictedListener(t *testing.T) {
	p, e := parser.ParseLink("socks5://127.0.0.1:1080")
	if e != nil {
		t.Fatal(e)
	}
	s := storage.DefaultSettings()
	s.AllowLAN = true
	s.LANListenAddr = "192.168.1.33"
	s.LANPort = 2081
	s.LANUsername = "veyra"
	s.LANPassword = "OnlySyntheticPassword123"
	raw, e := Build(BuildInput{Profile: p, Settings: s})
	if e != nil {
		t.Fatal(e)
	}
	var doc struct {
		Inbounds []struct {
			Type   string                                `json:"type"`
			Listen string                                `json:"listen"`
			Port   int                                   `json:"listen_port"`
			Users  []struct{ Username, Password string } `json:"users"`
		} `json:"inbounds"`
	}
	if e = json.Unmarshal(raw, &doc); e != nil {
		t.Fatal(e)
	}
	if len(doc.Inbounds) != 2 || doc.Inbounds[0].Listen != "127.0.0.1" || len(doc.Inbounds[0].Users) != 0 ||
		doc.Inbounds[1].Listen != s.LANListenAddr || doc.Inbounds[1].Port != s.LANPort || len(doc.Inbounds[1].Users) != 1 ||
		doc.Inbounds[1].Users[0].Password != s.LANPassword {
		t.Fatal("incorrect local or LAN security binding")
	}
	if _, e = ParseAndValidate(context.Background(), raw); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []func(*storage.GlobalSettings){
		func(s *storage.GlobalSettings) { s.LANListenAddr = "0.0.0.0" },
		func(s *storage.GlobalSettings) { s.LANListenAddr = "8.8.8.8" },
		func(s *storage.GlobalSettings) { s.LANListenAddr = "127.0.0.1" },
		func(s *storage.GlobalSettings) { s.LANPort = s.MixedPort },
		func(s *storage.GlobalSettings) { s.LANPassword = "" },
		func(s *storage.GlobalSettings) { s.LANPassword = "weak" },
	} {
		v := s
		bad(&v)
		if _, e := Build(BuildInput{Profile: p, Settings: v}); e == nil {
			t.Fatal("unsafe LAN settings accepted")
		}
	}
}

func TestTLSRecordFragmentRejectsUnsupportedAndInsecureModes(t *testing.T) {
	for _, link := range []string{"hy2://pass@192.0.2.2:443?sni=example.com", "socks5://127.0.0.1:1080", "http://127.0.0.1:8080", "https://127.0.0.1:443"} {
		p, e := parser.ParseLink(link)
		if e != nil {
			t.Fatal(e)
		}
		c, e := parser.DecodeNodeConfig(p.ConfigJSON)
		if e != nil {
			t.Fatal(e)
		}
		c.TLSRecordFragment = true
		p.ConfigJSON, _ = c.Marshal()
		if _, e = Build(BuildInput{Profile: p, Settings: storage.DefaultSettings()}); e == nil {
			t.Fatalf("unsupported fragmentation accepted: %s", p.Protocol)
		}
	}
	p, e := parser.ParseLink("https://proxy.example.com:443#tls")
	if e != nil {
		t.Fatal(e)
	}
	c, _ := parser.DecodeNodeConfig(p.ConfigJSON)
	c.TLSRecordFragment = true
	c.Insecure = true
	p.ConfigJSON, _ = c.Marshal()
	if _, e = Build(BuildInput{Profile: p, Settings: storage.DefaultSettings()}); e == nil {
		t.Fatal("TLS fragment must not bypass certificate validation")
	}
}
