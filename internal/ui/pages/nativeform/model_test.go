package nativeform

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestRoundTripPreservesAllTypesNumbersAndOrder(t *testing.T) {
	raw := []byte(`{"network":{"enabled":false,"port":9007199254740993,"huge":123456789012345678901234567890,"decimal":0.00000000000000001234567890123456789,"number_text":"01","null_key":null,"nested":[{"unknown":"v"},true,2e99999,null]},"empty":[],"未知":{"z":1,"a":2}}`)
	m, err := ParseJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	n := m.Root.Child("network")
	if n.Child("huge").Text != "123456789012345678901234567890" || n.Child("port").Text != "9007199254740993" || n.Child("number_text").Kind != Text || n.Child("enabled").Bool || n.Child("null_key").Kind != Null {
		t.Fatal("types/precision lost")
	}
	out, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, out); err != nil {
		t.Fatal(err)
	}
	if compact.String() != string(raw) {
		t.Fatal("JSON ordering or exact values were lost")
	}
}
func TestEditNestedCollectionsAndExactValues(t *testing.T) {
	m, err := ParseJSON([]byte(`{"proxies":[{"name":"A"},{"name":"B"}],"dns":{"enable":true,"unknown":["x",null]},"n":123}`))
	if err != nil {
		t.Fatal(err)
	}
	proxies := m.Root.Child("proxies")
	a := proxies.Items[0].ID
	b := proxies.Items[1].ID
	if err = m.Move(proxies, b, -1); err != nil || proxies.Items[0].ID != b || proxies.Items[1].ID != a {
		t.Fatal("array order edit failed")
	}
	child, err := m.Add(proxies, "", Object)
	if err != nil {
		t.Fatal(err)
	}
	name, err := m.Add(child, "name", Text)
	if err != nil {
		t.Fatal(err)
	}
	name.Text = "C"
	if err := m.Remove(proxies, a); err != nil {
		t.Fatal(err)
	}
	dns := m.Root.Child("dns")
	dns.Child("enable").Bool = false
	if err = m.Rename(dns, dns.Child("unknown").ID, "extension"); err != nil {
		t.Fatal(err)
	}
	if err = m.ChangeKind(m.Root.Child("n"), Text); err != nil {
		t.Fatal(err)
	}
	m.Root.Child("n").Text = "123"
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ParseJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Root.Child("n").Kind != Text || decoded.Root.Child("dns").Child("enable").Bool || decoded.Root.Child("dns").Child("extension") == nil {
		t.Fatal("typed updates lost")
	}
	p := decoded.Root.Child("proxies")
	got := []string{p.Items[0].Child("name").Text, p.Items[1].Child("name").Text}
	if !reflect.DeepEqual(got, []string{"B", "C"}) {
		t.Fatalf("array edits wrong: %v", got)
	}
}
func TestRejectAmbiguousAndInvalidInput(t *testing.T) {
	for _, raw := range []string{`[]`, `{"x":1,"x":2}`, `{"nested":{"key":1,"KEY":2}}`, `{"x":"\ud800"}`, `{}{}`, `{"x":NaN}`} {
		if _, err := ParseJSON([]byte(raw)); err == nil {
			t.Fatalf("ambiguous input accepted")
		}
	}
	m, err := ParseJSON([]byte(`{"n":1,"s":"123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Add(m.Root, "N", Text); err == nil {
		t.Fatal("duplicate key accepted")
	}
	if err = m.Rename(m.Root, m.Root.Child("s").ID, "n"); err == nil {
		t.Fatal("duplicate rename accepted")
	}
	m.Root.Child("n").Text = "1.2."
	if _, err = m.Encode(); err == nil {
		t.Fatal("invalid number encoded")
	}
	m.Root.Child("n").Text = "1e444444444444444"
	if _, err = m.Encode(); err != nil {
		t.Fatal("valid large lexical number unexpectedly converted")
	}
	if err = m.ChangeKind(m.Root, Array); err == nil {
		t.Fatal("root type change accepted")
	}
}
func TestStateMihomoNoChangeAndStaleDraft(t *testing.T) {
	original := "# important comment\nproxies: []\nproxy-groups: []\nrules: [MATCH,DIRECT]\ndns:\n  enable: false\n  extra: [1, '01']\n"
	var s State
	if err := s.Begin("mihomo", original); err != nil {
		t.Fatal(err)
	}
	draft := original
	if err := s.commit("mihomo", &draft); err != nil || draft != original {
		t.Fatal("no-op changed original formatting")
	}
	s.Model.Root.Child("dns").Child("enable").Bool = true
	newer := "{}"
	if err := s.commit("mihomo", &newer); err == nil || newer != "{}" {
		t.Fatal("stale draft overwritten")
	}
	if err := s.commit("xray", &draft); err == nil {
		t.Fatal("cross-core draft overwritten")
	}
	if err := s.commit("mihomo", &draft); err != nil {
		t.Fatal(err)
	}
	if !json.Valid([]byte(draft)) || !strings.Contains(draft, "\"extra\"") || !strings.Contains(draft, "\"01\"") {
		t.Fatal("Mihomo form changed or lost unrelated field")
	}
}
func TestInvalidMihomoDraftRemainsUntouched(t *testing.T) {
	raw := "dns: &shared {}\nother: *shared\n"
	var s State
	if err := s.Begin("mihomo", raw); err == nil || s.Model != nil {
		t.Fatal("lossy YAML alias was accepted")
	}
	draft := raw
	if err := s.commit("mihomo", &draft); err == nil || draft != raw {
		t.Fatal("unsupported source overwritten")
	}
}
func TestSectionsAndTypedEnumSuggestions(t *testing.T) {
	var s State
	if err := s.Begin("mihomo", `{"proxy-groups":[{"type":"future-type","name":"new"}]}`); err != nil {
		t.Fatal(err)
	}
	g := s.Model.Root.Child("proxy-groups")
	s.viewNode("proxy-groups", g)
	s.viewNode("[0]", g.Items[0])
	opts := s.enumOptions("type")
	if len(opts) == 0 || g.Items[0].Child("type").Text != "future-type" {
		t.Fatal("enum suggestion erased unknown existing value")
	}
	s.back()
	if s.current() != g {
		t.Fatal("back navigation failed")
	}
	s.root()
	if s.current() != s.Model.Root {
		t.Fatal("root navigation failed")
	}
}
