package mihomo

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const nativeGroupFixture = `# root comment
mode: rule
proxies:
  - name: node1 # upstream comment
    type: ss
    server: example.invalid
    port: 8443
    cipher: aes-128-gcm
    password: synthetic
proxy-groups:
  # choice comment
  - name: Auto
    type: url-test
    proxies: [node1, DIRECT] # ordered members
    url: https://example.invalid/check
    interval: 300
    lazy: true
    hidden: false
    extension:
      threshold: 0.125
      large: 9007199254740993
      extra: [null, false, "01"]
rules: # original rules
  - MATCH,Auto
dns:
  enable: true
  nameserver:
    - https://example.invalid/dns-query
`

func TestGroupCRUDPreservesOtherSections(t *testing.T) {
	raw := []byte(nativeGroupFixture)
	groups, err := ParseGroups(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Name != "Auto" {
		t.Fatal("missing native group")
	}
	g := groups[0]
	ext := g.Fields["extension"].(map[string]any)
	if ext["large"] != json.Number("9007199254740993") || ext["threshold"] != json.Number("0.125") {
		t.Fatal("number precision lost")
	}
	if !reflect.DeepEqual(g.Fields["proxies"], []any{"node1", "DIRECT"}) {
		t.Fatal("member order lost")
	}
	g.Name = "Preferred"
	g.Fields["interval"] = json.Number("120")
	g.Fields["lazy"] = false
	g.Fields["proxies"] = []any{"DIRECT", "node1"}
	groups = []Group{g, {Name: "Backup", Fields: map[string]any{"type": "select", "proxies": []any{"Preferred", "DIRECT"}}, FieldOrder: []string{"type", "proxies"}}}
	next, err := ReplaceGroups(raw, groups)
	if err != nil {
		t.Fatal(err)
	}
	originalDoc, originalRoot, err := groupDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	_ = originalDoc
	_, updatedRoot, err := groupDocument(next)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"mode", "proxies", "rules", "dns"} {
		before, _ := yamlValue(field(originalRoot, key))
		after, _ := yamlValue(field(updatedRoot, key))
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("non-group section %s changed", key)
		}
	}
	for _, comment := range []string{"root comment", "upstream comment", "original rules", "choice comment", "ordered members"} {
		if !bytes.Contains(next, []byte(comment)) {
			t.Fatalf("lost comment: %s", comment)
		}
	}
	updated, err := ParseGroups(next)
	if err != nil || len(updated) != 2 {
		t.Fatalf("updated groups missing: %v", err)
	}
	if updated[0].Name != "Preferred" || updated[0].Fields["interval"] != json.Number("120") || updated[0].Fields["lazy"] != false || !reflect.DeepEqual(updated[0].Fields["extension"], ext) {
		t.Fatal("edited or unknown fields not preserved")
	}
	deleted, err := ReplaceGroups(next, updated[1:])
	if err != nil {
		t.Fatal(err)
	}
	result, err := ParseGroups(deleted)
	if err != nil || len(result) != 1 || result[0].Name != "Backup" {
		t.Fatal("delete failed")
	}
}
func TestGroupJSONExactRoundTrip(t *testing.T) {
	raw := []byte(`[{"name":"Policy","type":"select","proxies":["DIRECT","REJECT"],"future":{"large":184467440737095516160000,"dec":0.0000000000000000001234567890123456789,"scientific":1e400,"false":false,"null":null,"str":"9007199254740993","list":[{"name":"inner"},["x",null]]}}]`)
	groups, err := ImportGroupsJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	v := groups[0].Fields["future"].(map[string]any)
	if v["large"] != json.Number("184467440737095516160000") || v["dec"] != json.Number("0.0000000000000000001234567890123456789") || v["scientific"] != json.Number("1e400") {
		t.Fatal("exact numerical lexemes lost")
	}
	encoded, err := ExportGroupsJSON(groups)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ImportGroupsJSON(encoded)
	if err != nil || !reflect.DeepEqual(decoded[0].Fields, groups[0].Fields) {
		t.Fatal("JSON fields were not preserved")
	}
	// An actual JSON source document must also preserve huge numbers rather
	// than relying on the float64-limited YAML resolver.
	full := append([]byte(`{"proxy-groups":`), raw...)
	full = append(full, '}')
	parsed, err := ParseGroups(full)
	if err != nil || !reflect.DeepEqual(parsed[0].Fields, groups[0].Fields) {
		t.Fatal("native JSON parsing lost values")
	}
}
func TestGroupJSONAndSafetyValidation(t *testing.T) {
	tests := []string{
		`[{"name":"a","type":"select","type":"fallback"}]`,
		`[{"name":"a","Name":"b","type":"select"}]`,
		`[{"name":"a","type":"select"},{"name":"a","type":"url-test"}]`,
		`[{"name":"a","type":"select","nested":{"foo":1,"FOO":2}}]`,
		`[{"name":"a","type":42}]`,
		`{"proxy-groups":[],"rules":["MATCH,DIRECT"]}`,
	}
	for _, raw := range tests {
		if _, err := ImportGroupsJSON([]byte(raw)); err == nil {
			t.Fatalf("ambiguous input accepted")
		}
	}
	// Permit read-only preview/export of unsupported native fields; never apply.
	imported, err := ImportGroupsJSON([]byte(`[{"name":"a","type":"select","use":["provider"],"unknown":{"script":"not executed"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ExportGroupsJSON(imported)
	if err != nil || !bytes.Contains(b, []byte("\"script\"")) {
		t.Fatal("unknown field lost")
	}
	if _, err = ReplaceGroups([]byte(nativeGroupFixture), imported); err == nil {
		t.Fatal("unsupported configuration applied")
	}
	if _, err = ReplaceGroups([]byte(nativeGroupFixture), []Group{{Name: "num", Fields: map[string]any{"type": "select", "bad": float64(9)}}}); err == nil {
		t.Fatal("imprecise float type accepted")
	}
	if _, err = ParseGroups([]byte("proxy-groups: &ref []\nother: *ref\n")); err == nil {
		t.Fatal("YAML aliases accepted")
	}
	if _, err = ParseGroups([]byte("proxy-groups: []\nproxy-groups: []\n")); err == nil {
		t.Fatal("duplicate root accepted")
	}
	if _, err = ParseGroups([]byte("proxy-groups:\n  - name: n\n    type: select\n    metric: .inf\n")); err == nil {
		t.Fatal("nonfinite JSON-inexpressible value accepted")
	}
}
func TestEmptyGroupList(t *testing.T) {
	next, err := ReplaceGroups([]byte("mode: rule\nrules: [\"MATCH,DIRECT\"]\n"), nil)
	if err != nil || !strings.Contains(string(next), "proxy-groups: []") {
		t.Fatalf("empty group list failed: %v", err)
	}
}
