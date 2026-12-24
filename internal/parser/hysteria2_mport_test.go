package parser

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestHY2MPortImport(t *testing.T) {
	for _, tc := range []struct {
		name, scheme, host, query, want string
		port                            int
	}{
		{"range", "hysteria2", "192.0.2.1:23501", "23000-23999", "23000:23999", 23501},
		{"mixed", "hy2", "[2001:db8::1]:443", "8443%2C9000-9100", "8443:8443,9000:9100", 443},
		{"single", "hy2", "example.invalid", "8443", "8443:8443", 443},
		{"matching", "hy2", "example.invalid:5000-5010", "5000-5010", "5000:5010", 5000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uri := tc.scheme + "://demo%40value@" + tc.host + "?mport=" + tc.query + "&sni=example.invalid&insecure=0#sample"
			for _, input := range []string{uri, "\ufeff \u200b" + uri, "\u2060" + base64.StdEncoding.EncodeToString([]byte("\ufeff"+uri))} {
				ps, errs := ParseBatch(input)
				if len(ps) != 1 || len(errs) != 0 {
					t.Fatalf("import: %d nodes, %v", len(ps), errs)
				}
				p := ps[0]
				c, e := DecodeNodeConfig(p.ConfigJSON)
				if e != nil || p.Protocol != "hy2" || p.Port != tc.port || c.RawURI != uri || c.Password != "demo@value" ||
					!c.TLS || c.Insecure || c.SNI != "example.invalid" || strings.Join(c.ServerPorts, ",") != tc.want {
					t.Fatal("HY2 authority, hopping ports, TLS or original URI changed")
				}
			}
		})
	}
}

func TestHY2MPortRejected(t *testing.T) {
	for _, tail := range []string{"443?mport=", "443?mport=0", "443?mport=65536", "443?mport=600-500",
		"443?mport=1,,2", "443?mport=1-&insecure=0", "443?mport=1000&mport=2000",
		"443?mport=1000-2000&pinSHA256=private", "443?mport=1000-2000&unknown=private",
		"1000-2000?mport=3000-4000", "443?mport=private", "443?mport=" + strings.Repeat("12,", 128) + "13"} {
		ps, errs := ParseBatch("hy2://secret@demo.invalid:" + tail)
		if len(ps) != 0 || len(errs) != 1 {
			t.Fatal("invalid or conflicting port configuration accepted")
		}
		for _, bad := range []string{"secret", "demo.invalid", "private", "Realm"} {
			if strings.Contains(errs[0].Error(), bad) {
				t.Fatal("sensitive or misleading diagnostics")
			}
		}
	}
}

func TestImportClipboardPrefix(t *testing.T) {
	const uri = "hy2://example%20value@demo.invalid:443?sni=example.invalid"
	p, e := ParseLink("\u200e\ufeff" + uri)
	if e != nil || p.Protocol != "hy2" {
		t.Fatal("clipboard marks hide valid scheme")
	}
	profiles, errs := ParseBatch("# group\n \u200b" + uri + "\n\ufeffsocks5://127.0.0.1:1080")
	if len(profiles) != 2 || len(errs) != 0 {
		t.Fatalf("per-line cleanup failed: %v", errs)
	}
	for _, input := range []string{"secret " + uri, "other://secret@demo.invalid:443"} {
		p, errs := ParseBatch(input)
		if len(p) != 0 || len(errs) != 1 || strings.Contains(errs[0].Error(), "secret") || strings.Contains(errs[0].Error(), "Realm") {
			t.Fatal("a prefixed link must not be guessed, logged or misidentified")
		}
	}
}
