package builder

import (
	"context"
	"encoding/json"
	"testing"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestConnectionPolicyNodeAndApplication(t *testing.T) {
	a, err := parser.ParseLink("socks5://127.0.0.1:1080#Node-A")
	if err != nil {
		t.Fatal(err)
	}
	a.ID = 1
	b, err := parser.ParseLink("socks5://127.0.0.1:1081#Node-B")
	if err != nil {
		t.Fatal(err)
	}
	b.ID = 2
	p := storage.PolicyDocument{Rules: []storage.PolicyRule{
		{Kind: "process_path", Value: "C:\\App\\browser.exe", Target: "profile:2"},
		{Kind: "domain", Value: "example.org", Target: "profile:2"},
		{Kind: "ip_cidr", Value: "192.0.2.1/32", Target: "direct"},
	}}
	profiles := []storage.Profile{*a, *b}
	raw, err := Build(BuildInput{Profile: a, Policy: p, PolicyProfiles: profiles})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ParseAndValidate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	route := doc["route"].(map[string]any)
	if route["find_process"] != true {
		t.Fatal("process lookup not enabled")
	}
	if route["rules"].([]any)[1].(map[string]any)["outbound"] != "node-2" {
		t.Fatal("app target is not selected real node")
	}
	count := 0
	for _, obj := range doc["outbounds"].([]any) {
		if obj.(map[string]any)["tag"] == "node-2" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one independent node outbound, got %d", count)
	}
	if r := MatchPolicyMetadata(p, "other.example", "", "browser.exe", "C:\\App\\browser.exe"); r == nil || r.Target != "profile:2" {
		t.Fatalf("app route not matched: %+v", r)
	}
	if r := MatchPolicyMetadata(p, "other.example", "192.0.2.1", "", ""); r == nil || r.Target != "direct" {
		t.Fatalf("address route not matched: %+v", r)
	}
	if MatchPolicy(p, "other.example") != nil {
		t.Fatal("unknown process cannot match")
	}
	p.Rules[0].Target = "profile:99"
	if _, err = ValidatePolicy(p, profiles); err == nil {
		t.Fatal("dangling target accepted")
	}
}
