package connections

import (
	"testing"
	"veyra/internal/api"
	"veyra/internal/storage"
	"veyra/internal/store"
)

func TestAssignmentScopesUseObservedMetadata(t *testing.T) {
	c := api.ActiveConnection{ProcessName: "browser.exe", ProcessPath: "C:\\App\\browser.exe", Domain: "EXAMPLE.org", DestinationIP: "2001:db8::1"}
	choices := assignmentChoices(c)
	if len(choices) != 3 || choices[0].Kind != "process_path" || choices[1].Value != "example.org" || choices[2].Value != "2001:db8::1/128" {
		t.Fatalf("unexpected scopes: %+v", choices)
	}
	if len(assignmentChoices(api.ActiveConnection{Host: "unverified.example:443"})) != 0 {
		t.Fatal("unverified fallback should not create rules")
	}
	snap := store.Snapshot{Policy: storage.PolicyDocument{Revision: 1, Rules: []storage.PolicyRule{{Kind: "process_path", Value: c.ProcessPath, Target: "profile:2"}}}}
	s := State{}
	beginAssignment(&s, snap, c, "", "process_path")
	if s.Assignment.Target != "profile:2" || s.Assignment.Kind != "process_path" {
		t.Fatalf("did not load existing rule: %+v", s.Assignment)
	}
	beginAssignment(&s, snap, c, "direct", "")
	if s.Assignment.Kind != "domain" || s.Assignment.Target != "direct" {
		t.Fatalf("did not select domain route: %+v", s.Assignment)
	}
}
