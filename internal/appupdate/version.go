// Package appupdate checks and stages Velora application updates. It never
// runs an installer, changes the running executable, or modifies OS networking.
package appupdate

import (
	"regexp"
	"strings"
)

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

type semanticVersion struct {
	core [3]string
	pre  []string
	meta string
}

func parseVersion(raw string) (semanticVersion, bool) {
	var v semanticVersion
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if len(raw) > 128 {
		return v, false
	}
	m := semverPattern.FindStringSubmatch(raw)
	if m == nil {
		return v, false
	}
	copy(v.core[:], m[1:4])
	v.meta = m[5]
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
		for _, part := range v.pre {
			if isNumeric(part) && len(part) > 1 && part[0] == '0' {
				return semanticVersion{}, false
			}
		}
	}
	return v, true
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func numberCmp(a, b string) int {
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return strings.Compare(a, b)
}
func (v semanticVersion) compare(w semanticVersion) int {
	for i := range v.core {
		if c := numberCmp(v.core[i], w.core[i]); c != 0 {
			return c
		}
	}
	if len(v.pre) == 0 && len(w.pre) != 0 {
		return 1
	}
	if len(w.pre) == 0 && len(v.pre) != 0 {
		return -1
	}
	for i := 0; i < len(v.pre) && i < len(w.pre); i++ {
		a, b := v.pre[i], w.pre[i]
		na, nb := isNumeric(a), isNumeric(b)
		switch {
		case na && nb:
			if c := numberCmp(a, b); c != 0 {
				return c
			}
		case na:
			return -1
		case nb:
			return 1
		default:
			if c := strings.Compare(a, b); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(v.pre) < len(w.pre):
		return -1
	case len(v.pre) > len(w.pre):
		return 1
	default:
		return 0
	}
}
func canonicalTag(raw string) (string, semanticVersion, bool) {
	tag := strings.TrimSpace(raw)
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	v, ok := parseVersion(tag)
	if !ok || v.meta != "" {
		return "", semanticVersion{}, false
	}
	return tag, v, true
}

// SuggestedChannel keeps pre-release users on the opt-in test channel. Stable
// builds never silently opt in to beta updates. Development builds are not
// semantically comparable and default to stable until the user chooses.
func SuggestedChannel(current string) string {
	v, ok := parseVersion(current)
	if ok && len(v.pre) != 0 {
		return ChannelTest
	}
	return ChannelStable
}
