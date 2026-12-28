// Package localdns identifies names that must keep their real addresses in
// managed TUN Fake-IP mode. Discovered suffixes never enter saved settings.
package localdns

import (
	"errors"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

func suffix(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	name = strings.TrimPrefix(strings.TrimPrefix(name, "*."), ".")
	name = strings.TrimSuffix(name, ".")
	ascii, err := idna.Lookup.ToASCII(name)
	if err != nil || ascii == "" || len(ascii) > 253 || strings.HasSuffix(ascii, ".") {
		return "", false
	}
	if _, err := netip.ParseAddr(ascii); err == nil {
		return "", false
	}
	for _, label := range strings.Split(ascii, ".") {
		if label == "" || len(label) > 63 {
			return "", false
		}
	}
	// A DHCP search list or typo must not move an entire public suffix
	// (including shared hosting services) from encrypted DNS to local DNS.
	if ps, icann := publicsuffix.PublicSuffix(ascii); ps == ascii && (icann || strings.Contains(ascii, ".")) {
		return "", false
	}
	return ascii, true
}

// Normalize validates the user's additional suffixes, never arbitrary rules.
func Normalize(domains []string) ([]string, error) {
	if len(domains) > 256 {
		return nil, errors.New("Fake-IP 排除列表最多支持 256 行")
	}
	var out []string
	for _, raw := range domains {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		name, ok := suffix(raw)
		if !ok {
			return nil, errors.New("请每行输入一个内网域名，不能使用 IP、网址或公共后缀")
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func Suffixes(extra []string) []string {
	var names []string
	for _, raw := range append(systemSuffixes(), extra...) {
		if name, ok := suffix(raw); ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
