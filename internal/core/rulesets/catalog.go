// Package rulesets maintains the embedded engine's local Loyalsoldier lists.
// Only fixed providers and typed payloads are accepted, never executable config.
package rulesets

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

type Provider struct {
	Tag    string `json:"tag"`
	Label  string `json:"label"`
	Action string `json:"action"`
	Group  string `json:"-"`
}

// Order matters. Keep specific services before the general lists.
var providers = []Provider{
	{"applications", "直连应用", "direct", "direct"},
	{"private", "私有网络域名", "direct", "direct"},
	{"reject", "广告与追踪", "block", ""},
	{"icloud", "iCloud", "direct", "apple"},
	{"apple", "Apple 服务", "direct", "apple"},
	{"google", "Google 服务", "proxy", "google"},
	{"proxy", "境外代理域名", "proxy", "choice"},
	{"direct", "国内直连域名", "direct", "direct"},
	{"lancidr", "局域网地址", "direct", "direct"},
	{"cncidr", "中国大陆 IP", "direct", "direct"},
	{"telegramcidr", "Telegram IP", "proxy", "telegram"},
}

func Providers() []Provider { return slices.Clone(providers) }

func Known(tag string) bool {
	for _, p := range providers {
		if p.Tag == tag {
			return true
		}
	}
	return false
}

var domainPattern = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*$`)
var processPattern = regexp.MustCompile(`^[A-Za-z0-9_.% -]+$`)

// DomainList reports whether this provider is compiled exclusively from
// domains. Process and CIDR lists cannot be evaluated from a DNS name.
func DomainList(tag string) bool {
	return Known(tag) && tag != "applications" && !strings.HasSuffix(tag, "cidr")
}

// A release may quote a plain scalar with either YAML delimiter. Do not
// interpret escapes, tags or aliases. The field-specific validators below
// reject nested, mismatched and escaped delimiters.
func scalarValue(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[0] == s[len(s)-1] {
		return s[1 : len(s)-1]
	}
	return s
}

// Parse just the flat scalar list emitted by the release feed. Reject a changed
// grammar, unsupported matches or a single malformed line as a failed update.
func compile(tag string, payload []byte) ([]byte, int, error) {
	var opts option.DefaultHeadlessRule
	sc := bufio.NewScanner(bytes.NewReader(payload))
	if !sc.Scan() || sc.Text() != "payload:" {
		return nil, 0, errors.New("缺少 payload")
	}
	count := 0
	for sc.Scan() {
		row := sc.Text()
		if row == "" {
			continue
		}
		item, ok := strings.CutPrefix(row, "  - ")
		if !ok || len(item) > 300 || count >= 1000000 {
			return nil, 0, fmt.Errorf("第 %d 行格式或数量异常", count+2)
		}
		item = scalarValue(item)
		switch {
		case tag == "applications":
			name, ok := strings.CutPrefix(item, "PROCESS-NAME,")
			if !ok || !processPattern.MatchString(name) {
				return nil, 0, errors.New("无效进程规则")
			}
			opts.ProcessName = append(opts.ProcessName, name)
		case strings.HasSuffix(tag, "cidr"):
			prefix, err := netip.ParsePrefix(item)
			if err != nil || prefix.Masked() != prefix {
				return nil, 0, fmt.Errorf("第 %d 行不是有效网段", count+2)
			}
			opts.IPCIDR = append(opts.IPCIDR, item)
		default:
			host, suffix := strings.CutPrefix(strings.ToLower(item), "+.")
			if len(host) > 253 || !domainPattern.MatchString(host) {
				return nil, 0, fmt.Errorf("第 %d 行不是有效域名", count+2)
			}
			if suffix {
				opts.DomainSuffix = append(opts.DomainSuffix, host)
			} else {
				opts.Domain = append(opts.Domain, host)
			}
		}
		count++
	}
	if sc.Err() != nil || count == 0 {
		return nil, 0, errors.New("规则集为空或内容损坏")
	}
	var data bytes.Buffer
	err := srs.Write(&data, option.PlainRuleSet{Rules: []option.HeadlessRule{{Type: C.RuleTypeDefault, DefaultOptions: opts}}}, C.RuleSetVersionCurrent)
	if err != nil {
		return nil, 0, err
	}
	return data.Bytes(), count, nil
}

type Collection struct {
	Directory string
	Updated   int64
	Bundled   bool
	lists     map[string]list
}

type list struct {
	file  fileRecord
	match option.DefaultHeadlessRule
}

func (c *Collection) Count(tag string) int {
	if c == nil {
		return 0
	}
	return c.lists[tag].file.Count
}

func (c *Collection) Match(tag, host string, ip netip.Addr, process string) bool {
	if c == nil {
		return false
	}
	rule := c.lists[tag].match
	switch {
	case rule.DomainMatcher != nil:
		return rule.DomainMatcher.Match(host)
	case rule.IPSet != nil:
		return ip.IsValid() && rule.IPSet.Contains(ip)
	default:
		return process != "" && slices.Contains(rule.ProcessName, process)
	}
}

type Page struct {
	Total   int      `json:"total"`
	Entries []string `json:"entries"`
}

// Read a bounded page on demand. Do not copy entire lists into the UI snapshot.
func (c *Collection) Search(tag, query string, offset int) (Page, error) {
	var page Page
	if c == nil || c.Count(tag) == 0 || offset < 0 || len(query) > 256 {
		return page, errors.New("规则集或查询条件无效")
	}
	data, err := readChecked(c.Directory, tag+".yaml", c.lists[tag].file.Source)
	if err != nil {
		return page, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Scan()
	page.Entries = []string{}
	for sc.Scan() {
		row := scalarValue(strings.TrimPrefix(sc.Text(), "  - "))
		if row == "" || query != "" && !strings.Contains(strings.ToLower(row), query) {
			continue
		}
		if page.Total >= offset && len(page.Entries) < 50 {
			page.Entries = append(page.Entries, row)
		}
		page.Total++
	}
	return page, sc.Err()
}
