package cores

import (
	"strings"
	"testing"
)

func TestNativeGroupDraftEditorPreservesExactValues(t *testing.T) {
	source := "proxy-groups:\n  - name: Test\n    type: select\n    proxies: [DIRECT]\n    future-field: 900719925474099312345\nrules: [\"MATCH,DIRECT\"]\n"
	var g nativeGroupEditor
	g.begin(source)
	if g.Error != "" || len(g.Groups) != 1 {
		t.Fatalf("cannot read groups: %s", g.Error)
	}
	g.edit(0)
	var found bool
	for _, f := range g.Fields {
		if f.Key == "future-field" {
			found = true
			if f.Value != "900719925474099312345" {
				t.Fatal("precision lost")
			}
		}
	}
	if !found {
		t.Fatal("unknown field not displayed")
	}
	g.Name = "Renamed"
	g.finishEdit()
	if g.Error != "" || g.Groups[0].Name != "Renamed" {
		t.Fatalf("edit failed: %s", g.Error)
	}
	g.edit(-1)
	g.Name = "Second"
	g.finishEdit()
	if g.Error != "" || len(g.Groups) != 2 {
		t.Fatalf("create failed: %s", g.Error)
	}
	g.edit(-1)
	g.Name = "Second"
	g.finishEdit()
	if !strings.Contains(g.Error, "重复") {
		t.Fatal("duplicate group accepted")
	}
}
