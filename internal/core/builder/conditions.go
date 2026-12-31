package builder

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	boxrule "github.com/sagernet/sing-box/route/rule"
	M "github.com/sagernet/sing/common/metadata"
	"io"
	"net/netip"
	"strings"
	"veyra/internal/storage"
)

// Both the preview and route builder use the same field mapping. sing-box
// implements OR across destination address alternatives, not across ports.
func headless(c storage.RoutingConditions) (adapter.HeadlessRule, error) {
	fields := conditionFields(c)
	if len(fields) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var opt option.HeadlessRule
	if err = json.Unmarshal(raw, &opt); err != nil {
		return nil, err
	}
	return boxrule.NewHeadlessRule(context.Background(), opt)
}
func ValidatedConditions(r storage.RoutingRule) (storage.RoutingConditions, error) {
	var c storage.RoutingConditions
	dec := json.NewDecoder(strings.NewReader(r.ConditionsJSON))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil || dec.Decode(new(any)) != io.EOF {
		return c, fmt.Errorf("匹配条件格式错误")
	}
	for _, values := range [][]string{c.Domains, c.DomainSuffixes, c.DomainRegexes, c.DomainKeywords, c.ProcessNames, c.ProcessPaths, c.RuleSets} {
		for _, v := range values {
			if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\x00\r\n") {
				return c, fmt.Errorf("匹配条件含空值或换行")
			}
		}
	}
	for _, port := range c.Ports {
		if port == 0 {
			return c, fmt.Errorf("端口不能为零")
		}
	}
	for _, v := range c.IPCIDRs {
		if _, err := netip.ParsePrefix(v); err != nil {
			return c, fmt.Errorf("IP 网段格式错误")
		}
	}
	m, err := headless(c)
	if err != nil {
		return c, fmt.Errorf("内核拒绝匹配条件，请检查正则、域名和网段：%w", err)
	}
	if m == nil && len(c.RuleSets) == 0 {
		return c, fmt.Errorf("至少需要一个匹配条件")
	}
	return c, nil
}
func MatchFields(c storage.RoutingConditions, host string, ip netip.Addr, port uint16, processName, processPath string) bool {
	m, err := headless(c)
	if err != nil {
		return false
	}
	if m == nil {
		return len(c.RuleSets) > 0
	}
	md := adapter.InboundContext{Domain: host, Destination: M.Socksaddr{Addr: ip, Port: port}}
	if !ip.IsValid() {
		md.Destination.Fqdn = host
	} else if host == ip.String() {
		md.Domain = ""
	}
	if processPath == "" {
		processPath = processName
	}
	if processPath != "" {
		md.ProcessInfo = &adapter.ConnectionOwner{ProcessPath: processPath}
	}
	return m.Match(&md)
}
