package builder

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"

	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"

	"veyra/internal/core/rulesets"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

// BuildInput bundles all domain entities needed to compile a sing-box configuration.
type BuildInput struct {
	Profile        *storage.Profile
	RoutingProfile *storage.RoutingProfile
	RoutingRules   []storage.RoutingRule
	RuleSets       *rulesets.Collection
	Settings       storage.GlobalSettings
	Policy         storage.PolicyDocument
	PolicyProfiles []storage.Profile
}

// SafeListenAddr keeps the unauthenticated mixed proxy strictly local.
func SafeListenAddr(settings storage.GlobalSettings) (string, error) {
	if err := storage.ValidateLAN(settings); err != nil {
		return "", err
	}
	addr := settings.MixedListenAddr
	if addr == "" {
		return "127.0.0.1", nil
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Zone() != "" || !ip.IsLoopback() {
		return "", fmt.Errorf("本地混合代理监听地址必须是 127.0.0.1 或 ::1")
	}
	return ip.String(), nil
}

// Build compiles BuildInput into deterministic, formatted sing-box JSON bytes.
func Build(in BuildInput) ([]byte, error) {
	if in.Profile == nil {
		return nil, fmt.Errorf("builder: profile is required")
	}

	listenAddr, err := SafeListenAddr(in.Settings)
	if err != nil {
		return nil, err
	}
	listenPort := in.Settings.MixedPort
	if listenPort <= 0 || listenPort > 65535 {
		listenPort = 2080
	}
	logLevel := in.Settings.LogLevel
	if logLevel == "" {
		logLevel = "info"
	}

	proxyOutbound, err := buildOutbound(in.Profile)
	if err != nil {
		return nil, err
	}

	baseRules, err := RoutingLists(in.RoutingProfile, in.RoutingRules, in.Policy, in.RuleSets)
	if err != nil {
		return nil, err
	}
	routeObj := buildRoute(in, baseRules)
	routeObj["find_process"] = true
	outbounds := []any{proxyOutbound, map[string]any{"type": "direct", "tag": "direct"}}
	if IsRuleMode(in.RoutingProfile) {
		extra, overrides, err := compilePolicy(in.Policy, in.PolicyProfiles)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, extra...)
		base := routeObj["rules"].([]any)
		routeObj["rules"] = append(append([]any{base[0]}, overrides...), base[1:]...)
		if target := FinalTarget(in.RoutingProfile, in.Policy); target != "" {
			routeObj["final"] = resolvePolicyTag(in.Policy, target)
		}
	}

	if in.Settings.AdBlockEnabled {
		domains, err := storage.NormalizeAdBlockDomains(in.Settings.AdBlockDomains)
		if err != nil || len(domains) == 0 {
			return nil, fmt.Errorf("广告域名过滤需要有效的域名列表")
		}
		base := routeObj["rules"].([]any)
		block := map[string]any{"domain_suffix": domains, "action": "reject"}
		routeObj["rules"] = append(append([]any{base[0]}, block), base[1:]...)
	}
	inbounds := []any{map[string]any{"type": "mixed", "tag": "mixed-in", "listen": listenAddr, "listen_port": listenPort}}
	if in.Settings.AllowLAN {
		inbounds = append(inbounds, map[string]any{
			"type": "mixed", "tag": "lan-auth-in", "listen": in.Settings.LANListenAddr, "listen_port": in.Settings.LANPort,
			"users": []any{map[string]any{"username": in.Settings.LANUsername, "password": in.Settings.LANPassword}},
		})
	}
	doc := map[string]any{
		"log": map[string]any{
			"level":     logLevel,
			"timestamp": true,
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route":     routeObj,
	}

	return json.MarshalIndent(doc, "", "  ")
}

// ParseAndValidate validates compiled sing-box JSON against the real sing-box option registry.
func ParseAndValidate(ctx context.Context, rawJSON []byte) (option.Options, error) {
	regCtx := include.Context(ctx)
	opts, err := singjson.UnmarshalExtendedContext[option.Options](regCtx, rawJSON)
	if err != nil {
		return option.Options{}, fmt.Errorf("sing-box config validation failed: %w", err)
	}
	return opts, nil
}

// ValidateTransport prevents silent fallback to RAW/TCP when a share link
// specifies a transport that this embedded core cannot generate.
func ValidateTransport(p *storage.Profile) error {
	switch strings.ToLower(p.Protocol) {
	case "vless", "vmess", "trojan":
	default:
		return nil
	}
	cfg, err := parser.DecodeNodeConfig(p.ConfigJSON)
	if err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Network)) {
	case "", "tcp", "raw", "ws", "grpc", "http", "h2", "httpupgrade":
		return nil
	case "xhttp", "splithttp":
		return fmt.Errorf("XHTTP 传输要求 Xray 内核，内嵌 sing-box 不支持")
	default:
		return fmt.Errorf("内嵌 sing-box 不支持此传输类型")
	}
}

func buildOutbound(p *storage.Profile) (map[string]any, error) {
	if err := ValidateTransport(p); err != nil {
		return nil, err
	}
	cfg, err := parser.DecodeNodeConfig(p.ConfigJSON)
	if err != nil {
		return nil, fmt.Errorf("decode profile config: %w", err)
	}

	// Imported links may request a certificate-verification bypass. The
	// beta has no explicit trusted-user approval workflow for that downgrade.
	if cfg.Insecure {
		return nil, fmt.Errorf("节点要求跳过 TLS 证书验证；当前安全测试版不允许")
	}
	proto := strings.ToLower(p.Protocol)
	if cfg.TLSRecordFragment {
		if err := ValidateTLSRecordFragment(*p, cfg); err != nil {
			return nil, err
		}
	}
	switch proto {
	case "vless":
		out := map[string]any{
			"type":        "vless",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
			"uuid":        cfg.UUID,
		}
		if cfg.Flow != "" {
			out["flow"] = cfg.Flow
		}
		attachTLS(out, cfg, false)
		attachTransport(out, cfg)
		return out, nil

	case "vmess":
		out := map[string]any{
			"type":        "vmess",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
			"uuid":        cfg.UUID,
			"security":    nonEmpty(cfg.Security, "auto"),
			"alter_id":    cfg.AlterID,
		}
		attachTLS(out, cfg, false)
		attachTransport(out, cfg)
		return out, nil

	case "ss", "shadowsocks":
		return map[string]any{
			"type":        "shadowsocks",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
			"method":      nonEmpty(cfg.Method, "aes-256-gcm"),
			"password":    cfg.Password,
		}, nil

	case "trojan":
		out := map[string]any{
			"type":        "trojan",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
			"password":    cfg.Password,
		}
		attachTLS(out, cfg, true)
		attachTransport(out, cfg)
		return out, nil

	case "hy2", "hysteria2":
		out := map[string]any{
			"type":        "hysteria2",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
			"password":    cfg.Password,
		}
		if len(cfg.ServerPorts) > 0 {
			delete(out, "server_port")
			out["server_ports"] = cfg.ServerPorts
			if cfg.HopInterval != "" {
				out["hop_interval"] = cfg.HopInterval
			}
			if cfg.HopIntervalMax != "" {
				out["hop_interval_max"] = cfg.HopIntervalMax
			}
		}
		if cfg.Network == "tcp" {
			out["network"] = "tcp"
		}
		if cfg.UpMbps > 0 {
			out["up_mbps"] = cfg.UpMbps
		}
		if cfg.DownMbps > 0 {
			out["down_mbps"] = cfg.DownMbps
		}
		if cfg.BBRProfile != "" {
			out["bbr_profile"] = cfg.BBRProfile
		}
		if cfg.IdleTimeout != "" {
			out["idle_timeout"] = cfg.IdleTimeout
		}
		if cfg.KeepAlivePeriod != "" {
			out["keep_alive_period"] = cfg.KeepAlivePeriod
		}
		if cfg.StreamReceiveWindow > 0 {
			out["stream_receive_window"] = cfg.StreamReceiveWindow
		}
		if cfg.ConnectionReceiveWindow > 0 {
			out["connection_receive_window"] = cfg.ConnectionReceiveWindow
		}
		if cfg.MaxConcurrentStreams > 0 {
			out["max_concurrent_streams"] = cfg.MaxConcurrentStreams
		}
		if cfg.InitialPacketSize > 0 {
			out["initial_packet_size"] = cfg.InitialPacketSize
		}
		if cfg.DisablePathMTUDiscovery {
			out["disable_path_mtu_discovery"] = true
		}
		if cfg.Obfs != "" {
			out["obfs"] = map[string]any{
				"type":     cfg.Obfs,
				"password": cfg.ObfsPassword,
			}
		}
		hyCfg := cfg
		hyCfg.Fingerprint = ""
		attachTLS(out, hyCfg, true)
		return out, nil

	case "tuic":
		out := map[string]any{
			"type":               "tuic",
			"tag":                "proxy",
			"server":             p.Address,
			"server_port":        p.Port,
			"uuid":               cfg.UUID,
			"password":           cfg.Password,
			"congestion_control": nonEmpty(cfg.CongestionControl, "bbr"),
			"udp_relay_mode":     nonEmpty(cfg.UDPRelayMode, "native"),
			"zero_rtt_handshake": cfg.ZeroRTT,
		}
		attachTLS(out, cfg, true)
		return out, nil

	case "socks", "socks5":
		out := map[string]any{
			"type":        "socks",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
		}
		if cfg.Username != "" {
			out["username"] = cfg.Username
		}
		if cfg.Password != "" {
			out["password"] = cfg.Password
		}
		return out, nil

	case "http", "https":
		out := map[string]any{
			"type":        "http",
			"tag":         "proxy",
			"server":      p.Address,
			"server_port": p.Port,
		}
		if cfg.Username != "" {
			out["username"] = cfg.Username
		}
		if cfg.Password != "" {
			out["password"] = cfg.Password
		}
		attachTLS(out, cfg, false)
		return out, nil

	default:
		return nil, fmt.Errorf("builder: unsupported protocol %q", p.Protocol)
	}
}

func attachTLS(out map[string]any, cfg parser.NodeConfig, forceTLS bool) {
	if !cfg.TLS && !cfg.Reality && !forceTLS {
		return
	}
	tlsObj := map[string]any{
		"enabled": true,
	}
	if cfg.SNI != "" {
		tlsObj["server_name"] = cfg.SNI
	}
	if len(cfg.ALPN) > 0 {
		tlsObj["alpn"] = cfg.ALPN
	}
	if cfg.Fingerprint != "" {
		tlsObj["utls"] = map[string]any{
			"enabled":     true,
			"fingerprint": cfg.Fingerprint,
		}
	}
	if cfg.TLSRecordFragment {
		tlsObj["record_fragment"] = true
	}
	if cfg.Reality {
		tlsObj["reality"] = map[string]any{
			"enabled":    true,
			"public_key": cfg.RealityPubKey,
			"short_id":   cfg.RealityShortID,
		}
	}
	out["tls"] = tlsObj
}

func attachTransport(out map[string]any, cfg parser.NodeConfig) {
	switch strings.ToLower(cfg.Network) {
	case "ws":
		tr := map[string]any{
			"type": "ws",
		}
		if cfg.Path != "" {
			tr["path"] = cfg.Path
		}
		if cfg.Host != "" {
			tr["headers"] = map[string]any{"Host": cfg.Host}
		}
		out["transport"] = tr
	case "grpc":
		out["transport"] = map[string]any{
			"type":         "grpc",
			"service_name": nonEmpty(cfg.ServiceName, cfg.Path),
		}
	case "http", "h2":
		tr := map[string]any{
			"type": "http",
		}
		if cfg.Host != "" {
			tr["host"] = []string{cfg.Host}
		}
		if cfg.Path != "" {
			tr["path"] = cfg.Path
		}
		out["transport"] = tr
	case "httpupgrade":
		tr := map[string]any{
			"type": "httpupgrade",
		}
		if cfg.Host != "" {
			tr["host"] = cfg.Host
		}
		if cfg.Path != "" {
			tr["path"] = cfg.Path
		}
		out["transport"] = tr
	}
}

func buildRoute(in BuildInput, rules []storage.RoutingRule) map[string]any {
	rp := in.RoutingProfile
	used := map[string]bool{}
	finalOutbound := "proxy"
	if rp != nil && rp.FinalOutbound != "" && (!rp.IsPreset || isDirectMode(rp)) {
		if rp.FinalOutbound == "direct" || rp.FinalOutbound == "proxy" {
			finalOutbound = rp.FinalOutbound
		}
	}

	compiled := make([]any, 0, len(rules)+1)
	compiled = append(compiled, map[string]any{
		"action": "sniff",
	})

	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		cond, err := rule.ParseConditions()
		if err != nil {
			continue
		}
		entry := conditionFields(cond)
		if len(cond.RuleSets) > 0 {
			for _, tag := range cond.RuleSets {
				used[tag] = true
			}
			if len(entry) > 0 {
				entry = map[string]any{"type": "logical", "mode": "and", "rules": []any{entry, map[string]any{"rule_set": cond.RuleSets}}}
			} else {
				entry["rule_set"] = cond.RuleSets
			}
		}
		if len(entry) == 0 {
			continue
		}
		if rule.Invert {
			entry["invert"] = true
		}

		switch strings.ToLower(rule.Action) {
		case "block", "reject":
			entry["action"] = "reject"
		case "direct":
			entry["action"] = "route"
			entry["outbound"] = "direct"
		default:
			entry["action"] = "route"
			entry["outbound"] = "proxy"
			if rule.ID == 0 && strings.HasPrefix(rule.Action, "group:") {
				entry["outbound"] = resolvePolicyTag(in.Policy, rule.Action)
			}
		}
		compiled = append(compiled, entry)
	}

	result := map[string]any{"rules": compiled, "final": finalOutbound}
	if len(used) > 0 {
		result["rule_set"] = localLists(in.RuleSets, used)
	}
	return result
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func conditionFields(cond storage.RoutingConditions) map[string]any {
	entry := map[string]any{}
	if len(cond.Domains) > 0 {
		entry["domain"] = cond.Domains
	}
	if len(cond.DomainSuffixes) > 0 {
		entry["domain_suffix"] = cond.DomainSuffixes
	}
	if len(cond.DomainKeywords) > 0 {
		entry["domain_keyword"] = cond.DomainKeywords
	}
	if len(cond.DomainRegexes) > 0 {
		entry["domain_regex"] = cond.DomainRegexes
	}
	if len(cond.IPCIDRs) > 0 {
		entry["ip_cidr"] = cond.IPCIDRs
	}
	if len(cond.Ports) > 0 {
		entry["port"] = cond.Ports
	}
	if len(cond.ProcessNames) > 0 {
		entry["process_name"] = cond.ProcessNames
	}
	if len(cond.ProcessPaths) > 0 {
		entry["process_path"] = cond.ProcessPaths
	}
	return entry
}
