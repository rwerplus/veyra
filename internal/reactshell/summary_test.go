package reactshell

import (
	"strings"
	"testing"
	"veyra/internal/storage"
)

func TestPublicSnapshot(t *testing.T) {
	p := []storage.Profile{{ConfigJSON: `{"network":"xhttp","raw_uri":"proto://SENSITIVE","password":"SENSITIVE","server_ports":["401:403"]}`}}
	groups := []storage.Group{{SubURL: "https://user:SENSITIVE@host.test/SENSITIVE?foo=SENSITIVE#secret"}}
	summarizeProfiles(p)
	summarizeGroups(groups)
	data := p[0].ConfigJSON
	if strings.Contains(data, "SENSITIVE") || !strings.Contains(data, "has_raw_uri") || !strings.Contains(data, "xhttp") || !strings.Contains(data, "401:403") {
		t.Fatal("unsafe or incomplete profile summary")
	}
	if groups[0].SubURL != "https://host.test/…" {
		t.Fatal("subscription credentials not stripped")
	}
	if publicSettings(storage.GlobalSettings{LANPassword: "SENSITIVE"}).LANPassword != savedPassword {
		t.Fatal("LAN password in snapshot")
	}
}
