package xray

import (
	"encoding/json"
	"strings"
	"testing"

	"veyra/internal/parser"
)

const testTCP = "vless://11111111-1111-1111-1111-111111111111@192.0.2.2:443?type=tcp&security=reality&sni=example.com&fp=chrome&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=abcd&spx=%2Fspider&flow=xtls-rprx-vision&encryption=none"

func TestTCPRealityUsesExplicitRelayOnly(t *testing.T) {
	p, err := parser.ParseLink(testTCP)
	if err != nil {
		t.Fatal(err)
	}
	if UsesRelay(*p, "") || !UsesRelay(*p, "以太网") {
		t.Fatal("unexpected transport selection")
	}
	raw, err := BuildProfile(*p)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{`"flow":"xtls-rprx-vision"`, `"network":"raw"`, `"spiderX":"/spider"`, `"shortId":"abcd"`, `"fingerprint":"chrome"`} {
		if !strings.Contains(string(raw), v) {
			t.Fatal("lost REALITY parameter", v)
		}
	}
	for _, extra := range []string{"&spx=repeat", "&x=1", "&headerType=http", "&allowInsecure=1", "&pqv=unsupported"} {
		q, e := parser.ParseLink(testTCP + extra)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = BuildProfile(*q); e == nil {
			t.Fatal("ignored extension", extra)
		}
	}
	plain, e := parser.ParseLink("vless://11111111-1111-1111-1111-111111111111@192.0.2.2:443?type=tcp&security=tls&sni=example.com")
	if e != nil || UsesRelay(*plain, "Ethernet") {
		t.Fatal("ordinary TLS transport changed")
	}
}

func TestAdapterCanOnlyComeFromLocalSettings(t *testing.T) {
	for _, link := range []string{testTCP, "vless://11111111-1111-1111-1111-111111111111@192.0.2.2:443?type=xhttp&security=tls&sni=example.com&path=%2Fdemo"} {
		p, err := parser.ParseLink(link)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := BuildProfile(*p)
		if err != nil {
			t.Fatal(err)
		}
		bound, err := PrepareBoundProfile(raw, 2080, 2100, "以太网")
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Out []struct {
				Stream struct {
					Socket struct {
						Name string `json:"interface"`
					} `json:"sockopt"`
				} `json:"streamSettings"`
			} `json:"outbounds"`
			In []struct {
				Listen   string
				Settings struct{ UDP bool }
			} `json:"inbounds"`
		}
		if json.Unmarshal(bound, &cfg) != nil || len(cfg.Out) != 1 || cfg.Out[0].Stream.Socket.Name != "以太网" || len(cfg.In) != 1 || cfg.In[0].Listen != "127.0.0.1" || !cfg.In[0].Settings.UDP {
			t.Fatal("incorrect bound relay")
		}
		unbound, e := Prepare(raw, 2080, 2100, "")
		if e != nil || strings.Contains(string(unbound), "sockopt") || strings.Contains(string(unbound), `"udp": true`) {
			t.Fatal("native defaults changed")
		}
		malicious := []byte(strings.Replace(string(raw), `"streamSettings":{`, `"streamSettings":{"sockopt":{"interface":"Injected"},`, 1))
		if _, e = Prepare(malicious, 2080, 2100, ""); e == nil {
			t.Fatal("accepted native sockopt")
		}
		if _, e = PrepareBoundProfile(malicious, 2080, 2100, "Ethernet"); e == nil {
			t.Fatal("accepted injected sockopt")
		}
	}
}
