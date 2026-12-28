package localdns

import (
	"slices"
	"strings"
	"testing"
)

func TestSuffixNormalization(t *testing.T) {
	got, err := Normalize([]string{" STAFF.Example.org. ", "*.staff.example.org", "", ".lab.example.org", "研发.example.org"})
	if err != nil || len(got) != 3 || got[0] != "lab.example.org" || got[1] != "staff.example.org" || !strings.HasPrefix(got[2], "xn--") {
		t.Fatalf("got %v: %v", got, err)
	}
	for _, bad := range []string{"*", "*.*", ".", "..", "*.com", "co.uk", "com", "github.io", "https://bad.example", "1.2.3.4", "192.168.0.1/24", "10.1.2.3:53", "::1", "a..b", "foo.example\ncom", "@bad", "*.bad.*", "-bad.example", "360.example:53", strings.Repeat("x", 64) + ".example"} {
		if _, err := Normalize([]string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := Normalize(make([]string, 257)); err == nil {
		t.Error("no size limit")
	}
}

func TestSystemSuffixes(t *testing.T) {
	// The machine-specific names are never printed, persisted or exported.
	names := Suffixes([]string{"LAB.example.org", "lab.example.org.", "co.uk", "."})
	if !slices.Contains(names, "lab.example.org") || slices.Contains(names, "co.uk") || slices.Contains(names, "") {
		t.Error("suffix validation or merge failed")
	}
	if !slices.IsSorted(names) || len(slices.Compact(names)) != len(names) {
		t.Fatal("suffix list not canonical")
	}
}
