package policies

import (
	"reflect"
	"testing"

	"veyra/internal/storage"
)

func TestEditLegacyOrderAndDefault(t *testing.T) {
	legacy := storage.PolicyGroup{ID: "a", Name: "测试", Type: "selector", Members: []int64{9, 2}, Selected: 2}
	got := editable(legacy)
	if !reflect.DeepEqual(got.Outbounds, []string{"profile:9", "profile:2"}) || got.DefaultOutbound != "profile:2" || got.Members != nil || got.Selected != 0 {
		t.Fatalf("legacy fields not migrated: %#v", got)
	}
	if legacy.Members[0] != 9 || legacy.Selected != 2 {
		t.Fatal("original mutated")
	}
}
func TestDraftFailureKeepsCandidate(t *testing.T) {
	p := storage.PolicyDocument{Revision: 10}
	var s State
	s.openGroup(p, nil)
	s.GroupDraft.Name = "测速"
	s.changeType("urltest")
	s.GroupDraft.Outbounds = []string{"direct"}
	s.GroupTolerance = "70000"
	if _, err := s.groupCandidate(p, nil); err == nil {
		t.Fatal("invalid tolerance accepted")
	}
	if s.GroupTolerance != "70000" || s.GroupDraft.Name != "测速" {
		t.Fatal("draft was discarded")
	}
	if len(p.Groups) != 0 {
		t.Fatal("the original document was modified")
	}
}
func TestSaveFailureKeepsImportPreview(t *testing.T) {
	p := storage.PolicyDocument{Revision: 2}
	var s State
	s.openImport(p)
	s.ImportCandidate = &p
	s.ImportSaving = true
	s.FinishSave(assertError{})
	if !s.ImportOpen || s.ImportCandidate == nil || s.ImportError == "" {
		t.Fatal("failed import preview lost")
	}
}

type assertError struct{}

func (assertError) Error() string { return "application failed" }
