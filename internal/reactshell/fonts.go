package reactshell

import (
	"errors"
	"sort"
	"strings"
	"unicode"
)

// FontFamilies returns actual installed OS font names for a user-opened font
// picker. It never probes documents, paths or remote font services.
func (b *Bridge) FontFamilies() ([]string, error) {
	raw, err := platformFontFamilies()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		name = strings.TrimSpace(name)
		if name == "" || len(name) > 256 || strings.HasPrefix(name, "@") {
			continue
		}
		bad := false
		for _, r := range name {
			if unicode.IsControl(r) {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		key := strings.ToLower(name)
		if !seen[key] {
			seen[key] = true
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("系统未返回可用字体族")
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}
