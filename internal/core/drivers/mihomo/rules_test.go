package mihomo

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const ruleFixture = `# original header
mode: rule
find-process-mode: strict
proxies:
  - {name: upstream, type: socks5, server: 127.0.0.1, port: 1080, password: fixture-value}
proxy-groups:
  - name: Policy A
    type: select
    proxies: [upstream, DIRECT]
    hidden: true
dns:
  enable: true
  nameserver: [1.1.1.1]
rules:
  - DOMAIN-SUFFIX,example.test,DIRECT
  - DOMAIN,api.example.test,upstream # existing exact route
  - IP-CIDR,192.0.2.5/32,DIRECT
  - IP-CIDR,192.0.2.5/32,upstream,no-resolve
  - IP-CIDR,192.0.2.5/32,REJECT,src,no-resolve
  - IP-CIDR,192.0.2.0/24,DIRECT,no-resolve
  - PROCESS-PATH,C:\Apps\Browser.exe,DIRECT
  - MATCH,DIRECT
`

func decodeRuleFixture(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := yaml.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func rulesOf(t *testing.T, raw []byte) []string {
	t.Helper()
	doc := decodeRuleFixture(t, raw)
	seq, ok := doc["rules"].([]any)
	if !ok {
		t.Fatal("not a native rule sequence")
	}
	out := make([]string, 0, len(seq))
	for _, r := range seq {
		v, ok := r.(string)
		if !ok {
			t.Fatal("not a string rule")
		}
		out = append(out, v)
	}
	return out
}

func TestNativeConnectionRuleTargets(t *testing.T) {
	got, err := RuleTargets([]byte(ruleFixture))
	want := []string{"DIRECT", "REJECT", "REJECT-DROP", "GLOBAL", "Policy A", "upstream"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("targets=%v err=%v", got, err)
	}
}
func TestNativeAssignmentUpdatesOnlyExactConditionAndKeepsOtherFields(t *testing.T) {
	raw := []byte(ruleFixture)
	got, err := AssignRule(raw, "domain", "API.Example.Test.", "Policy A")
	if err != nil {
		t.Fatal(err)
	}
	orig, changed := decodeRuleFixture(t, raw), decodeRuleFixture(t, got)
	for k, v := range orig {
		if k != "rules" && !reflect.DeepEqual(v, changed[k]) {
			t.Fatalf("native field changed: %s", k)
		}
	}
	origRules := rulesOf(t, raw)
	want := append([]string{"DOMAIN,api.example.test,Policy A", origRules[0]}, origRules[2:]...)
	if result := rulesOf(t, got); !reflect.DeepEqual(result, want) {
		t.Fatalf("rules changed unexpectedly: %v", result)
	}
	if !strings.Contains(string(got), "existing exact route") {
		t.Fatal("comment lost")
	}
	got, err = AssignRule(got, "domain", "api.example.test", "REJECT")
	if err != nil {
		t.Fatal(err)
	}
	want[0] = "DOMAIN,api.example.test,REJECT"
	if result := rulesOf(t, got); !reflect.DeepEqual(result, want) {
		t.Fatalf("duplicate or reordered rule: %v", result)
	}
}
func TestNativeConnectionRuleIPAndProcessSemantics(t *testing.T) {
	raw := []byte(ruleFixture)
	got, err := AssignRule(raw, "ip_cidr", "192.0.2.5/32", "GLOBAL")
	if err != nil {
		t.Fatal(err)
	}
	orig := rulesOf(t, raw)
	want := append([]string{"IP-CIDR,192.0.2.5/32,GLOBAL,no-resolve"}, orig[:3]...)
	want = append(want, orig[4:]...)
	if result := rulesOf(t, got); !reflect.DeepEqual(result, want) {
		t.Fatalf("resolving IP or source rules modified: %v", result)
	}
	got, err = AssignRule(got, "ip_cidr", "2001:db8::5/128", "upstream")
	if err != nil {
		t.Fatal(err)
	}
	if first := rulesOf(t, got)[0]; first != "IP-CIDR6,2001:db8::5/128,upstream,no-resolve" {
		t.Fatalf("IPv6: %s", first)
	}
	got, err = AssignRule(got, "process_path", `c:\apps\browser.exe`, "Policy A")
	if err != nil {
		t.Fatal(err)
	}
	result := rulesOf(t, got)
	if result[0] != `PROCESS-PATH,c:\apps\browser.exe,Policy A` {
		t.Fatalf("process path: %v", result)
	}
	for _, r := range result {
		if r == `PROCESS-PATH,C:\Apps\Browser.exe,DIRECT` {
			t.Fatal("same native case-insensitive process rule not updated")
		}
	}
	got, err = AssignRule(got, "process_name", "browser.exe", "DIRECT")
	if err != nil {
		t.Fatal(err)
	}
	if rulesOf(t, got)[0] != "PROCESS-NAME,browser.exe,DIRECT" {
		t.Fatal("native process name syntax wrong")
	}
}
func TestNativeSelectionRejectsAmbiguousOrInjectedRule(t *testing.T) {
	cases := []struct{ kind, match, target string }{
		{"domain", "example.test,MATCH", "DIRECT"},
		{"domain", "example.test\nMATCH,REJECT", "DIRECT"},
		{"domain", "*.example.test", "DIRECT"},
		{"domain", "192.0.2.2", "DIRECT"},
		{"domain", "host:443", "DIRECT"},
		{"domain", "bad..test", "DIRECT"},
		{"domain", "example.test", "unknown"},
		{"domain", "example.test", "upstream,REJECT"},
		{"domain", "example.test", "DIRECT\r\n"},
		{"ip_cidr", "192.0.2.0/24", "DIRECT"},
		{"ip_cidr", "192.0.2.99/31", "DIRECT"},
		{"ip_cidr", "fe80::1%eth0", "DIRECT"},
		{"process_path", "../browser", "DIRECT"},
		{"process_path", `C:browser.exe`, "DIRECT"},
		{"process_path", "/opt/../browser", "DIRECT"},
		{"process_name", "/opt/browser", "DIRECT"},
		{"process_name", "browser.exe,REJECT", "DIRECT"},
		{"domain_suffix", "example.test", "DIRECT"},
	}
	for i, c := range cases {
		if got, err := AssignRule([]byte(ruleFixture), c.kind, c.match, c.target); err == nil || len(got) != 0 {
			t.Errorf("case %d accepted", i)
		}
	}
	off := strings.Replace(ruleFixture, "find-process-mode: strict", "find-process-mode: off", 1)
	if got, err := AssignRule([]byte(off), "process_path", "/opt/browser", "DIRECT"); err == nil || len(got) != 0 {
		t.Fatal("disabled process detection falsely allowed")
	}
	duplicate := strings.Replace(ruleFixture, "name: Policy A", "name: upstream", 1)
	if _, err := RuleTargets([]byte(duplicate)); err == nil {
		t.Fatal("ambiguous duplicated route name accepted")
	}
}
func TestNativeRuleJSONInputNoPhantomFallback(t *testing.T) {
	raw := []byte(`{"mode":"rule","proxies":[],"rules":["MATCH,DIRECT"]}`)
	got, err := AssignRule(raw, "domain", "api.example.test", "REJECT-DROP")
	if err != nil {
		t.Fatal(err)
	}
	if actual := rulesOf(t, got); !reflect.DeepEqual(actual, []string{"DOMAIN,api.example.test,REJECT-DROP", "MATCH,DIRECT"}) {
		t.Fatal(actual)
	}
}
