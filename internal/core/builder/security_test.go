package builder

import (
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
