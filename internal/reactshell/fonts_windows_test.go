//go:build windows

package reactshell

import (
	"strings"
	"testing"
	"unicode"
)

func TestNativeInstalledFontFamilies(t *testing.T) {
	names, err := (&Bridge{}).FontFamilies()
	if err != nil || len(names) == 0 {
		t.Fatalf("actual Windows installed fonts unavailable: %v", err)
	}
	seen := map[string]bool{}
	for _, name := range names {
		key := strings.ToLower(name)
		if strings.TrimSpace(name) != name || name == "" || seen[key] {
			t.Fatalf("invalid or duplicate actual font family")
		}
		for _, r := range name {
			if unicode.IsControl(r) {
				t.Fatal("font family contains control characters")
			}
		}
		seen[key] = true
	}
}
