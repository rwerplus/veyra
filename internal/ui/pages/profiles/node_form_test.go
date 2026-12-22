package profiles

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTypedNodeFormPreservesUnknownFieldsAndRejectsBadPortRange(t *testing.T) {
	const raw = `{"password":"original","server_ports":["443:443","5000:6000"],"obfs":"salamander","obfs_password":"test","raw_uri":"old","extension":{"number":9007199254740993}}`
	var form nodeForm
	if e := form.load(raw); e != nil {
		t.Fatal(e)
	}
	form.Config.Password = "updated"
	form.Up = "100"
	form.Ports = "443,6000-6500"
	out, e := form.encode()
	if e != nil {
		t.Fatal(e)
	}
	var data map[string]json.RawMessage
	if e = json.Unmarshal([]byte(out), &data); e != nil {
		t.Fatal(e)
	}
	if string(data["password"]) != `"updated"` || !strings.Contains(string(data["extension"]), "9007199254740993") || data["raw_uri"] != nil ||
		!strings.Contains(string(data["server_ports"]), "6000:6500") {
		t.Fatal("typed edit corrupted unknown keys or old secret URI")
	}
	form.Ports = "65536"
	if _, e = form.encode(); e == nil {
		t.Fatal("invalid port accepted")
	}
}
