package xray

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const minimal = `{"outbounds":[{"protocol":"freedom","tag":"direct"}],"routing":{"rules":[{"type":"field","network":"tcp","outboundTag":"direct"}]}}`

func TestNativePrepared(t *testing.T) {
	raw := []byte(`{"inbounds":[{"protocol":"mixed","tag":"client","listen":"127.0.0.1","port":10001,"settings":{"auth":"noauth","udp":false},"sniffing":{"enabled":true,"destOverride":["http","tls"]}}],"outbounds":[{"tag":"proxy","protocol":"vless","settings":{"vnext":[{"address":"example.invalid","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]}]},"streamSettings":{"network":"ws","security":"tls","tlsSettings":{"serverName":"example.invalid","allowInsecure":false},"wsSettings":{"path":"/native"}}},{"protocol":"freedom","tag":"direct"}],"routing":{"rules":[{"type":"field","inboundTag":["client"],"domain":["geosite:cn"],"outboundTag":"direct"}]}}`)
	got, err := Prepare(raw, 2080, 9090, "do-not-serialize-secret")
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &after); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"outbounds", "routing"} {
		if !reflect.DeepEqual(before[key], after[key]) {
			t.Fatalf("%s was changed", key)
		}
	}
	i := after["inbounds"].([]any)[0].(map[string]any)
	if i["listen"] != "127.0.0.1" || i["port"] != float64(2080) || i["protocol"] != "socks" || i["tag"] != "client" {
		t.Fatal("managed listener not correctly configured")
	}
	if i["settings"].(map[string]any)["udp"] != false {
		t.Fatal("UDP enabled")
	}
	if !reflect.DeepEqual(i["sniffing"], before["inbounds"].([]any)[0].(map[string]any)["sniffing"]) {
		t.Fatal("sniffing was dropped")
	}
	if strings.Contains(string(got), "do-not-serialize-secret") || after["api"] != nil || after["metrics"] != nil {
		t.Fatal("controller or secret leaked")
	}
}
func TestRejectUnsafe(t *testing.T) {
	entries := []string{
		`{"api":{"tag":"admin"},"outbounds":[{"protocol":"freedom"}]}`,
		`{"metrics":{"listen":"0.0.0.0:9090"},"outbounds":[{"protocol":"freedom"}]}`,
		`{"env":{},"outbounds":[{"protocol":"freedom"}]}`,
		`{"reverse":{},"outbounds":[{"protocol":"freedom"}]}`,
		`{"inbounds":[{"protocol":"socks","listen":"0.0.0.0"}],"outbounds":[{"protocol":"freedom"}]}`,
		`{"inbounds":[{"protocol":"tun"}],"outbounds":[{"protocol":"freedom"}]}`,
		`{"inbounds":[{"protocol":"socks"},{"protocol":"http"}],"outbounds":[{"protocol":"freedom"}]}`,
		`{"inbounds":[{"protocol":"socks","settings":{"auth":"password","accounts":[{"user":"x","pass":"y"}]}}],"outbounds":[{"protocol":"freedom"}]}`,
		`{"inbounds":[{"protocol":"socks","settings":{"udp":true}}],"outbounds":[{"protocol":"freedom"}]}`,
		`{"inbounds":[{"protocol":"socks","streamSettings":{"sockopt":{}}}],"outbounds":[{"protocol":"freedom"}]}`,
		`{"log":{"access":"C:\\private\\file"},"outbounds":[{"protocol":"freedom"}]}`,
		`{"outbounds":[{"protocol":"wireguard"}]}`,
		`{"outbounds":[{"protocol":"vless","settings":{"reverse":{"tag":"hidden"}}}]}`,
		`{"outbounds":[{"protocol":"freedom","streamSettings":{"sockopt":{"tproxy":"tproxy"}}}]}`,
		`{"outbounds":[{"protocol":"freedom","streamSettings":{"tlsSettings":{"allowInsecure":true}}}]}`,
		`{"outbounds":[{"protocol":"freedom","streamSettings":{"tlsSettings":{"certificates":[{"certificateFile":"secret.pem"}]}}}]}`,
		`{"outbounds":[{"protocol":"freedom","streamSettings":{"domainSocketSettings":{"path":"/private.sock"}}}]}`,
		`{"outbounds":[{"protocol":"freedom","settings":{"redirect":"unix:/private.sock"}}]}`,
		`{"outbounds":[{"protocol":"freedom"}],"routing":{"rules":[{"domain":["ext:/private.dat:rule"]}]}}`,
		`{"outbounds":[{"protocol":"freedom","protocol":"socks"}]}`,
		`{"outbounds":[{"protocol":"freedom","Protocol":"socks"}]}`,
		`{"outbounds":[{"protocol":"freedom"}],"routing":{"rules":[{"inboundTag":["ghost"],"outboundTag":"other"}]}}`,
		`{"outbounds":[{"protocol":"freedom"}]} {}`,
	}
	for i, input := range entries {
		if got, e := Prepare([]byte(input), 2080, 9090, ""); e == nil || got != nil {
			t.Fatalf("unsafe fixture %d was accepted", i)
		}
	}
}
func TestCommandArgsNoShell(t *testing.T) {
	if !reflect.DeepEqual(RunArgs("/tmp/with space.json", "/tmp"), []string{"run", "-config=/tmp/with space.json", "-format=json"}) {
		t.Fatal("unexpected run args")
	}
	if !reflect.DeepEqual(CheckArgs("config.json", "."), []string{"run", "-config=config.json", "-format=json", "-test"}) {
		t.Fatal("unexpected check args")
	}
	if !reflect.DeepEqual(VersionArgs(), []string{"version"}) {
		t.Fatal("unexpected version args")
	}
}
func TestManagedPort(t *testing.T) {
	for _, port := range []int{-1, 0, 65536, 9090} {
		if _, err := Prepare([]byte(minimal), port, 9090, ""); err == nil {
			t.Fatal("invalid/conflicting port accepted")
		}
	}
	if _, err := Prepare([]byte(minimal), 2080, 0, ""); err != nil {
		t.Fatal(err)
	}
}
