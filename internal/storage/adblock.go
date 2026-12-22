package storage

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var domainLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeAdBlockDomains accepts finite DNS suffixes only, not regexes,
// wildcards, IP networks or executable rules. A domain covers itself and
// subdomains, never lookalike names such as notexample.com.
func NormalizeAdBlockDomains(domains []string) ([]string, error) {
	if len(domains) > 2000 {
		return nil, errors.New("最多支持 2000 个本地域名")
	}
	out := make([]string, 0, len(domains))
	seen := map[string]bool{}
	for _, raw := range domains {
		d := strings.Trim(strings.ToLower(strings.TrimSpace(raw)), ".")
		if d == "" {
			continue
		}
		if len(d) > 253 || !strings.Contains(d, ".") {
			return nil, errors.New("请输入完整域名后缀，不支持 URL、IP 或通配符")
		}
		if _, e := netip.ParseAddr(d); e == nil {
			return nil, errors.New("域名拦截列表不支持 IP")
		}
		for _, part := range strings.Split(d, ".") {
			if !domainLabel.MatchString(part) {
				return nil, errors.New("域名格式无效；国际域名请使用 Punycode")
			}
		}
		if !seen[d] {
			out = append(out, d)
			seen[d] = true
		}
	}
	sort.Strings(out)
	return out, nil
}

func MatchAdBlock(s GlobalSettings, target string) string {
	if !s.AdBlockEnabled {
		return ""
	}
	host := strings.TrimSpace(target)
	if strings.Contains(host, "://") {
		if u, e := url.Parse(host); e == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
	}
	if h, _, e := net.SplitHostPort(host); e == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, suffix := range s.AdBlockDomains {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return suffix
		}
	}
	return ""
}
