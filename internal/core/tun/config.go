// Package tun builds an actual embedded sing-box TUN configuration. It does
// not create interfaces or mutate the OS; the daemon owns that lifecycle.
package tun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"veyra/internal/core/rulesets"

	"veyra/internal/tunname"

	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
)

const (
	InboundTag   = "managed-tun-in"
	DNSTag       = "managed-tun-dns"
	BootstrapTag = "managed-tun-bootstrap"
)

type Resolver struct {
	IP         string
	ServerName string
	Path       string
}
type Spec struct {
	Platform      string
	InterfaceName string
	IPv4          netip.Prefix
	IPv6          netip.Prefix
	// Linux-only table/rule IDs, reserved after preflight.
	TableIndex int
	RuleIndex  int
}
type Options struct {
	Spec      Spec
	Stack     string
	DNS       Resolver
	Bootstrap Resolver
	// Set only for an explicitly selected direct mode; never infer from a
	// routing rule or failed proxy.
	DirectDNS bool
	// Only client DNS intercepted on the managed TUN can use Fake-IP.
	FakeIP       bool
	ParallelDNS  bool
	SplitDNS     bool
	MTU          int
	LocalDomains []string
}

// DefaultOptions provides explicit encrypted DNS endpoints. The UI may
// replace either Resolver with a trusted/user-selected DoH IP + TLS name.
// Bootstrap resolves proxy server names only, via the physical interface.
// It is deliberately never system DNS or a fallback to unencrypted UDP.
func DefaultOptions() Options {
	resolver := Resolver{IP: "1.1.1.1", ServerName: "cloudflare-dns.com", Path: "/dns-query"}
	name := tunname.Default
	if runtime.GOOS == "darwin" {
		name = ""
	} // native utun naming chosen by core
	return Options{
		Spec:  Spec{Platform: runtime.GOOS, InterfaceName: name, IPv4: netip.MustParsePrefix("198.19.0.1/30"), IPv6: netip.MustParsePrefix("fdfe:dcba:9876::1/126"), TableIndex: 28742, RuleIndex: 18742},
		Stack: "mixed", MTU: 1400, DNS: resolver, Bootstrap: resolver,
	}
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func (s Spec) Validate() error {
	if s.Platform != "windows" && s.Platform != "linux" && s.Platform != "darwin" {
		return errors.New("当前系统不支持受控 TUN")
	}
	if s.Platform == "darwin" {
		if s.InterfaceName != "" {
			return errors.New("macOS TUN 设备名称必须由系统分配")
		}
	} else if err := tunname.Validate(s.InterfaceName); err != nil {
		return err
	}
	if !s.IPv4.IsValid() || !s.IPv4.Addr().Is4() || s.IPv4.Bits() != 30 || !s.IPv4.Addr().IsGlobalUnicast() || !netip.MustParsePrefix("198.18.0.0/15").Contains(s.IPv4.Addr()) {
		return errors.New("TUN IPv4 必须使用独立的测试保留地址段 /30")
	}
	if !s.IPv6.IsValid() || !s.IPv6.Addr().Is6() || s.IPv6.Bits() != 126 || !netip.MustParsePrefix("fc00::/7").Contains(s.IPv6.Addr()) {
		return errors.New("TUN IPv6 必须使用独立 ULA /126")
	}
	if s.IPv4.Addr() != s.IPv4.Masked().Addr().Next() || s.IPv6.Addr() != s.IPv6.Masked().Addr().Next() {
		return errors.New("TUN 网卡需要使用所选网段首个主机地址")
	}
	if s.Platform == "linux" && (s.TableIndex < 1024 || s.TableIndex > 65500 || s.RuleIndex < 10000 || s.RuleIndex > 30000) {
		return errors.New("Linux TUN 路由表或策略索引无效")
	}
	return nil
}
func validateResolver(r Resolver) error {
	ip, err := netip.ParseAddr(r.IP)
	if err != nil || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.Zone() != "" {
		return errors.New("TUN DNS 服务器必须为有效的固定 TLS 端点 IP")
	}
	if !validDomain(r.ServerName) {
		return errors.New("TUN DNS 必须指定有效的 TLS 服务器名称")
	}
	if !strings.HasPrefix(r.Path, "/") || strings.HasPrefix(r.Path, "//") || strings.ContainsAny(r.Path, "?#\r\n\t ") {
		return errors.New("TUN DNS HTTPS 路径无效")
	}
	return nil
}
func validDomain(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(s), ".") {
		if !dnsLabel.MatchString(part) {
			return false
		}
	}
	return true
}
func dnsServer(tag string, r Resolver, detour string) map[string]any {
	server := map[string]any{"type": "https", "tag": tag, "server": r.IP, "server_port": 443, "path": r.Path, "tls": map[string]any{"enabled": true, "server_name": r.ServerName, "insecure": false}}
	// New-style sing-box DNS (1.12) rejects detours to an empty direct
	// outbound (common/dialer/detour.go). Omitting detour selects the
	// native direct dialer; common/dialer/default.go applies the route
	// auto-detect interface bind to its TCP/UDP sockets. Because this
	// endpoint is always a validated fixed IP, no system DNS lookup is
	// involved. Ordinary application DoH still detours explicitly to proxy.
	if detour != "" {
		server["detour"] = detour
	}
	return server
}

// Build augments only the trusted embedded builder output. It does not
// overwrite native external-core configurations or arbitrary existing DNS/TUN
// settings. The resulting document is checked against the pinned sing-box
// option registry; runtime privilege and routing are checked separately.
func Build(ctx context.Context, raw []byte, opts Options) ([]byte, error) {
	if err := opts.Spec.Validate(); err != nil {
		return nil, err
	}
	if opts.Stack != "mixed" && opts.Stack != "system" && opts.Stack != "gvisor" {
		return nil, errors.New("TUN 协议栈无效")
	}
	if opts.MTU == 0 {
		opts.MTU = 1400
	}
	if opts.MTU < 1280 || opts.MTU > 1500 {
		return nil, errors.New("TUN MTU 不在双栈安全范围内")
	}
	if err := validateResolver(opts.DNS); err != nil {
		return nil, err
	}
	if err := validateResolver(opts.Bootstrap); err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, errors.New("TUN 需要有效的内置核心配置")
	}
	if _, exists := doc["dns"]; exists {
		return nil, errors.New("已有独立 DNS 配置，不能静默覆盖")
	}
	// These are the only top-level sections emitted by the embedded builder.
	// Reject arbitrary expert/native features rather than taking ownership.
	for k := range doc {
		switch k {
		case "log", "inbounds", "outbounds", "route":
		default:
			return nil, errors.New("仅支持内置核心生成的 TUN 配置")
		}
	}
	in, ok := doc["inbounds"].([]any)
	if !ok || len(in) != 1 {
		return nil, errors.New("TUN 需要单一受控本地混合入站")
	}
	mixed, ok := in[0].(map[string]any)
	if !ok || mixed["type"] != "mixed" {
		return nil, errors.New("TUN 不能接管第三方入站")
	}
	listen, _ := mixed["listen"].(string)
	ip, err := netip.ParseAddr(listen)
	if err != nil || !ip.IsLoopback() {
		return nil, errors.New("TUN 仅允许本机混合代理")
	}
	if mixed["tag"] == InboundTag {
		return nil, errors.New("TUN 入站标识冲突")
	}
	out, ok := doc["outbounds"].([]any)
	if !ok || len(out) == 0 {
		return nil, errors.New("TUN 缺少出站")
	}
	proxyFound, directFound, needsBootstrap := false, false, false
	tags := map[string]bool{}
	for _, item := range out {
		outbound, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("TUN 出站格式无效")
		}
		tag, _ := outbound["tag"].(string)
		typ, _ := outbound["type"].(string)
		if tag == "" || tags[tag] || tag == DNSTag || tag == BootstrapTag || tag == InboundTag ||
			((opts.FakeIP || opts.ParallelDNS || opts.SplitDNS) && (tag == fakeTag || tag == hostsTag || tag == localTag || tag == remoteAltTag || tag == chinaTag || tag == chinaAltTag)) {
			return nil, errors.New("TUN 出站标识缺失或冲突")
		}
		tags[tag] = true
		for _, key := range []string{"domain_resolver", "domain_strategy", "bind_interface", "inet4_bind_address", "inet6_bind_address", "routing_mark", "netns", "protect_path", "detour", "network_strategy"} {
			if _, exists := outbound[key]; exists {
				return nil, errors.New("已有出站路由/解析参数，不能静默覆盖")
			}
		}
		switch typ {
		case "selector", "urltest":
			if tag == "proxy" || tag == "direct" {
				return nil, errors.New("TUN 基础出站标识无效")
			}
		case "direct":
			if tag == "direct" {
				directFound = true
			}
		case "socks", "http", "vless", "vmess", "trojan", "shadowsocks", "hysteria2", "tuic", "shadowsocksr", "hysteria":
			if tag == "proxy" {
				proxyFound = true
			}
			server, ok := outbound["server"].(string)
			if !ok || server == "" {
				return nil, errors.New("TUN 代理节点缺少服务器地址")
			}
			if _, err := netip.ParseAddr(server); err != nil {
				if !validDomain(server) {
					return nil, errors.New("TUN 代理节点域名无效")
				}
				// Only node hostnames use the dedicated encrypted bootstrap.
				// Physical routing is bound by auto_detect_interface below.
				outbound["domain_resolver"] = map[string]any{"server": BootstrapTag}
				needsBootstrap = true
			}
		default:
			return nil, errors.New("TUN 当前不支持该出站协议")
		}
	}
	if !proxyFound || !directFound {
		return nil, errors.New("TUN 需要有效代理及直连基础出站")
	}
	route, ok := doc["route"].(map[string]any)
	if !ok {
		return nil, errors.New("TUN 缺少路由配置")
	}
	for k := range route {
		switch k {
		case "rules", "final", "find_process":
		case "rule_set":
			if !validLocalLists(route[k]) {
				return nil, errors.New("TUN 仅支持内置本地规则集")
			}
		default:
			return nil, errors.New("已有独立系统路由配置，不能静默覆盖")
		}
	}
	rules, ok := route["rules"].([]any)
	if !ok || len(rules) == 0 {
		return nil, errors.New("TUN 路由规则无效")
	}
	first, ok := rules[0].(map[string]any)
	if !ok || first["action"] != "sniff" {
		return nil, errors.New("TUN 需要内置核心协议识别规则")
	}
	// DNS interception has priority over all application/user/base routes.
	// Sniff is retained first to capture DNS on non-standard ports as well.
	newRules := []any{
		first,
		map[string]any{"port": 53, "network": []string{"tcp", "udp"}, "action": "hijack-dns"},
		map[string]any{"protocol": "dns", "action": "hijack-dns"},
	}
	newRules = append(newRules, rules[1:]...)
	route["rules"] = newRules
	route["auto_detect_interface"] = true
	route["default_domain_resolver"] = map[string]any{"server": DNSTag}
	detour := "proxy"
	if opts.DirectDNS {
		detour = "" // Native direct DNS dialer, bound to the detected physical interface.
	}
	servers := []any{dnsServer(DNSTag, opts.DNS, detour)}
	if needsBootstrap {
		servers = append(servers, dnsServer(BootstrapTag, opts.Bootstrap, ""))
	}
	dns := map[string]any{"servers": servers, "final": DNSTag, "reverse_mapping": true}
	if opts.FakeIP || opts.ParallelDNS || opts.SplitDNS {
		final, _ := route["final"].(string)
		if err := configureDNS(dns, opts, rules[1:], out, final, detour); err != nil {
			return nil, err
		}
	}
	doc["dns"] = dns
	tun := map[string]any{
		"type": "tun", "tag": InboundTag, "address": []string{opts.Spec.IPv4.String(), opts.Spec.IPv6.String()},
		"auto_route": true, "strict_route": true, "stack": opts.Stack, "mtu": opts.MTU,
		"route_address": []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"},
	}
	if opts.Spec.InterfaceName != "" {
		tun["interface_name"] = opts.Spec.InterfaceName
	}
	if opts.Spec.Platform == "linux" {
		tun["iproute2_table_index"] = opts.Spec.TableIndex
		tun["iproute2_rule_index"] = opts.Spec.RuleIndex
		// Explicitly avoid nftables auto_redirect until isolated route and
		// firewall ownership/rollback are independently verified.
		tun["auto_redirect"] = false
	}
	doc["inbounds"] = append(in, tun)
	outJSON, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, errors.New("TUN 配置编码失败")
	}
	if _, err := singjson.UnmarshalExtendedContext[option.Options](include.Context(ctx), outJSON); err != nil {
		// Native decoder errors may contain sensitive proxy configuration.
		return nil, fmt.Errorf("TUN 配置未通过内置核心选项校验")
	}
	return outJSON, nil
}

func validLocalLists(v any) bool {
	sets, ok := v.([]any)
	if !ok || len(sets) == 0 {
		return false
	}
	for _, item := range sets {
		r, ok := item.(map[string]any)
		tag, _ := r["tag"].(string)
		path, _ := r["path"].(string)
		if !ok || len(r) != 4 || r["type"] != "local" || r["format"] != "binary" || !rulesets.Known(tag) || !filepath.IsAbs(path) || filepath.Base(path) != tag+".srs" {
			return false
		}
	}
	return true
}
