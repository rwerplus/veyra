package parser

import (
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"veyra/internal/storage"
)

// Only import the explicitly supported HY2 node fields, never activate the
// subscription's routing, providers, listeners, or downloaded code. Refuse
// unsupported entries, not a silently lossy native configuration conversion.
func parseClashHY2(input string) ([]*storage.Profile, []error, bool) {
	looksLikeYAML := false
	for _, line := range strings.Split(input, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "proxies:") || strings.HasPrefix(line, "proxy-providers:") {
			looksLikeYAML = true
			break
		}
	}
	if !looksLikeYAML && !(strings.HasPrefix(strings.TrimSpace(input), "{") && strings.Contains(input, `"proxies"`)) {
		return nil, nil, false
	}
	var doc yaml.Node
	dec := yaml.NewDecoder(strings.NewReader(input))
	if err := dec.Decode(&doc); err != nil {
		return nil, []error{ImportIssue("Clash YAML/JSON 订阅格式无效")}, true
	}
	var extra yaml.Node
	if e := dec.Decode(&extra); e != io.EOF {
		return nil, []error{ImportIssue("Clash 订阅必须只有一个文档")}, true
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, []error{ImportIssue("Clash 订阅需要顶层对象")}, true
	}
	root, e := yamlMap(doc.Content[0])
	if e != nil {
		return nil, []error{e}, true
	}
	seq := root["proxies"]
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, []error{ImportIssue("Clash 订阅缺少内联 proxies 列表；远程 provider 暂不导入")}, true
	}
	if len(seq.Content) > 20000 {
		return nil, []error{ImportIssue("Clash 节点数量超过限制")}, true
	}
	var profiles []*storage.Profile
	var errs []error
	if p := root["proxy-providers"]; p != nil && (p.Kind != yaml.MappingNode || len(p.Content) > 0) {
		errs = append(errs, ImportIssue("远程 proxy-providers 不会自动下载或展开；请使用完整节点订阅"))
	}
	for i, node := range seq.Content {
		p, e := parseClashHY2Node(node)
		if e != nil {
			errs = append(errs, fmt.Errorf("第 %d 个 Clash 节点：%s", i+1, SafeImportError(e)))
			continue
		}
		profiles = append(profiles, p)
	}
	return profiles, errs, true
}

func yamlMap(node *yaml.Node) (map[string]*yaml.Node, error) {
	if node == nil || node.Kind != yaml.MappingNode || node.Tag != "!!map" {
		return nil, ImportIssue("Clash 代理项必须是对象")
	}
	out := map[string]*yaml.Node{}
	for i := 0; i < len(node.Content); i += 2 {
		k, v := node.Content[i], node.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || out[k.Value] != nil || v.Kind == yaml.AliasNode {
			return nil, ImportIssue("Clash 订阅含重复字段或 YAML 引用")
		}
		out[k.Value] = v
	}
	return out, nil
}
func parseClashHY2Node(node *yaml.Node) (*storage.Profile, error) {
	fields, e := yamlMap(node)
	if e != nil {
		return nil, e
	}
	scalar := func(key string) (string, error) {
		n := fields[key]
		if n == nil {
			return "", nil
		}
		if n.Kind != yaml.ScalarNode || (n.Tag != "!!str" && n.Tag != "!!int" && n.Tag != "!!bool") {
			return "", ImportIssue("Clash HY2 参数类型无效")
		}
		return n.Value, nil
	}
	typ, e := scalar("type")
	if e != nil {
		return nil, e
	}
	lowerType := strings.ToLower(strings.TrimSpace(typ))
	if lowerType != "hysteria2" && lowerType != "hy2" {
		return parseClashStandardNode(lowerType, fields, scalar)
	}
	for k := range fields {
		switch k {
		case "name", "type", "server", "port", "ports", "mport", "hop-interval", "password", "sni", "servername",
			"skip-cert-verify", "obfs", "obfs-password", "up", "down", "up-mbps", "down-mbps", "upmbps", "downmbps",
			"alpn", "udp", "tfo", "fast-open", "mptcp", "disable-mtu-discovery", "cwnd",
			"init-stream-receive-window", "max-stream-receive-window", "init-conn-receive-window", "max-conn-receive-window",
			"client-fingerprint":
		case "fingerprint", "pinSHA256", "ech-opts", "ech", "ca", "ca-str":
			return nil, ImportIssue("Clash HY2 证书指纹或 ECH 需要原生内核配置，禁止静默忽略")
		default:
			return nil, ImportIssue("Clash HY2 含当前未接入的配置字段；请使用原生 Mihomo 配置")
		}
	}
	for k, v := range fields {
		if k != "alpn" && (v.Kind != yaml.ScalarNode || (v.Tag != "!!str" && v.Tag != "!!int" && v.Tag != "!!bool")) {
			return nil, ImportIssue("Clash HY2 参数类型无效")
		}
	}
	host, _ := scalar("server")
	port, _ := scalar("port")
	ports, _ := scalar("ports")
	mport, _ := scalar("mport")
	pw, _ := scalar("password")
	name, _ := scalar("name")
	if host == "" || pw == "" || strings.ContainsAny(host, "/@?# []\r\n\t") {
		return nil, ImportIssue("Clash HY2 缺少服务器地址或密码")
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if ports != "" {
		port = ports
	}
	if port == "" {
		port = "443"
	}
	q := url.Values{}
	if v, _ := scalar("sni"); v != "" {
		q.Set("sni", v)
	} else if v, _ := scalar("servername"); v != "" {
		q.Set("sni", v)
	}
	if mport != "" {
		q.Set("mport", mport)
	}
	if v, _ := scalar("obfs"); v != "" {
		q.Set("obfs", v)
	}
	if v, _ := scalar("obfs-password"); v != "" {
		q.Set("obfs-password", v)
	}
	if v, _ := scalar("up"); v != "" {
		q.Set("up", v)
	} else if v, _ := scalar("up-mbps"); v != "" {
		q.Set("up", v)
	} else if v, _ := scalar("upmbps"); v != "" {
		q.Set("up", v)
	}
	if v, _ := scalar("down"); v != "" {
		q.Set("down", v)
	} else if v, _ := scalar("down-mbps"); v != "" {
		q.Set("down", v)
	} else if v, _ := scalar("downmbps"); v != "" {
		q.Set("down", v)
	}
	for _, k := range []string{
		"tfo", "fast-open", "disable-mtu-discovery", "cwnd",
		"init-stream-receive-window", "max-stream-receive-window",
		"init-conn-receive-window", "max-conn-receive-window",
		"client-fingerprint",
	} {
		if v, _ := scalar(k); v != "" {
			q.Set(k, v)
		}
	}
	if skip, _ := scalar("skip-cert-verify"); skip != "" {
		if skip != "true" && skip != "false" {
			return nil, ImportIssue("Clash HY2 skip-cert-verify 必须为布尔值")
		}
		q.Set("insecure", skip)
	}
	if udp, _ := scalar("udp"); udp == "false" {
		return nil, ImportIssue("Clash HY2 udp=false 暂不支持转换为内嵌配置")
	}
	if n := fields["alpn"]; n != nil {
		if n.Kind != yaml.SequenceNode {
			return nil, ImportIssue("Clash HY2 alpn 必须为列表")
		}
		var alpn []string
		for _, v := range n.Content {
			if v.Kind != yaml.ScalarNode || v.Tag != "!!str" {
				return nil, ImportIssue("Clash HY2 alpn 无效")
			}
			alpn = append(alpn, v.Value)
		}
		q.Set("alpn", strings.Join(alpn, ","))
	}
	if hop, _ := scalar("hop-interval"); hop != "" {
		lo, hi, err := parseHY2HopInterval(hop)
		if err != nil {
			return nil, ImportIssue("Clash HY2 跳跃间隔须为 1–86400 秒或有效范围")
		}
		if lo != "" {
			q.Set("hop-interval", lo)
		}
		if hi != "" {
			q.Set("hop-interval-max", hi)
		}
	}
	uri := "hy2://" + url.User(pw).String() + "@" + host + ":" + port + "/?" + q.Encode() + "#" + url.PathEscape(name)
	p, e := parseHysteria2(uri)
	if e != nil {
		return nil, e
	}
	return p, nil
}

func yamlStringSeq(n *yaml.Node) ([]string, error) {
	if n == nil {
		return nil, nil
	}
	if n.Kind != yaml.SequenceNode {
		return nil, ImportIssue("Clash 列表字段格式无效")
	}
	var out []string
	for _, item := range n.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return nil, ImportIssue("Clash 列表元素必须为字符串")
		}
		if s := strings.TrimSpace(item.Value); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func yamlStringMap(n *yaml.Node) (map[string]string, error) {
	if n == nil {
		return nil, nil
	}
	m, err := yamlMap(n)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if v.Kind != yaml.ScalarNode {
			return nil, ImportIssue("Clash 映射值必须为标量")
		}
		out[k] = v.Value
	}
	return out, nil
}

func parseClashTransportOpts(fields map[string]*yaml.Node, cfg *NodeConfig) error {
	netType := strings.ToLower(strings.TrimSpace(cfg.Network))
	if netType == "" {
		netType = "tcp"
	}
	if netType == "h2" {
		netType = "http"
	}
	cfg.Network = netType

	if wsNode := fields["ws-opts"]; wsNode != nil {
		wsMap, err := yamlMap(wsNode)
		if err != nil {
			return err
		}
		if p := wsMap["path"]; p != nil && p.Kind == yaml.ScalarNode {
			cfg.Path = p.Value
		}
		if h := wsMap["headers"]; h != nil {
			hdrs, err := yamlStringMap(h)
			if err != nil {
				return err
			}
			for hk, hv := range hdrs {
				if strings.EqualFold(hk, "Host") {
					cfg.Host = hv
				}
			}
			if len(hdrs) > 0 {
				cfg.Headers = hdrs
			}
		}
	}
	if grpcNode := fields["grpc-opts"]; grpcNode != nil {
		grpcMap, err := yamlMap(grpcNode)
		if err != nil {
			return err
		}
		if sn := grpcMap["grpc-service-name"]; sn != nil && sn.Kind == yaml.ScalarNode {
			cfg.ServiceName = sn.Value
		}
	}
	if h2Node := fields["h2-opts"]; h2Node != nil {
		h2Map, err := yamlMap(h2Node)
		if err != nil {
			return err
		}
		if p := h2Map["path"]; p != nil && p.Kind == yaml.ScalarNode {
			cfg.Path = p.Value
		}
		if h := h2Map["host"]; h != nil {
			hosts, err := yamlStringSeq(h)
			if err != nil {
				return err
			}
			if len(hosts) > 0 {
				cfg.Host = hosts[0]
			}
		}
	}
	if httpNode := fields["http-opts"]; httpNode != nil {
		httpMap, err := yamlMap(httpNode)
		if err != nil {
			return err
		}
		if p := httpMap["path"]; p != nil {
			if p.Kind == yaml.ScalarNode {
				cfg.Path = p.Value
			} else if paths, err := yamlStringSeq(p); err == nil && len(paths) > 0 {
				cfg.Path = paths[0]
			}
		}
		if h := httpMap["headers"]; h != nil {
			if hdrMap, err := yamlMap(h); err == nil {
				for hk, hv := range hdrMap {
					if strings.EqualFold(hk, "Host") {
						if hv.Kind == yaml.ScalarNode {
							cfg.Host = hv.Value
						} else if hosts, err := yamlStringSeq(hv); err == nil && len(hosts) > 0 {
							cfg.Host = hosts[0]
						}
					}
				}
			}
		}
	}
	if realityNode := fields["reality-opts"]; realityNode != nil {
		rMap, err := yamlMap(realityNode)
		if err != nil {
			return err
		}
		cfg.Reality = true
		cfg.TLS = true
		if pk := rMap["public-key"]; pk != nil && pk.Kind == yaml.ScalarNode {
			cfg.RealityPubKey = pk.Value
		}
		if sid := rMap["short-id"]; sid != nil && sid.Kind == yaml.ScalarNode {
			cfg.RealityShortID = sid.Value
		}
	}
	return nil
}

func parseClashStandardNode(typ string, fields map[string]*yaml.Node, scalar func(string) (string, error)) (*storage.Profile, error) {
	if fields["fingerprint"] != nil || fields["pinSHA256"] != nil || fields["ech-opts"] != nil || fields["ech"] != nil {
		return nil, ImportIssue("Clash 证书指纹或 ECH 需要原生内核配置，禁止静默忽略")
	}
	host, err := scalar("server")
	if err != nil {
		return nil, err
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, "/@?# []\r\n\t") {
		return nil, ImportIssue("Clash 节点缺少有效服务器地址")
	}
	portStr, err := scalar("port")
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || port < 1 || port > 65535 {
		return nil, ImportIssue("Clash 节点端口无效")
	}
	name, _ := scalar("name")
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("%s:%d", host, port)
	}
	alpn, err := yamlStringSeq(fields["alpn"])
	if err != nil {
		return nil, err
	}
	skipVerify, err := scalar("skip-cert-verify")
	if err != nil {
		return nil, err
	}
	sniVal, _ := scalar("sni")
	serverNameVal, _ := scalar("servername")
	fpVal, _ := scalar("client-fingerprint")
	tlsVal, _ := scalar("tls")
	netVal, _ := scalar("network")

	cfg := NodeConfig{
		Network:     netVal,
		SNI:         firstNonEmpty(sniVal, serverNameVal),
		ALPN:        alpn,
		Fingerprint: fpVal,
		Insecure:    parseTruthy(skipVerify),
		TLS:         parseTruthy(tlsVal),
	}

	switch typ {
	case "vless":
		uuid, _ := scalar("uuid")
		if strings.TrimSpace(uuid) == "" {
			return nil, ImportIssue("Clash VLESS 节点缺少 uuid")
		}
		flow, _ := scalar("flow")
		cfg.UUID = strings.TrimSpace(uuid)
		cfg.Flow = strings.TrimSpace(flow)
		if err := parseClashTransportOpts(fields, &cfg); err != nil {
			return nil, err
		}
		if cfg.TLS && cfg.SNI == "" {
			cfg.SNI = host
		}
		return buildProfile("vless", name, host, port, cfg)

	case "vmess":
		uuid, _ := scalar("uuid")
		if strings.TrimSpace(uuid) == "" {
			return nil, ImportIssue("Clash VMess 节点缺少 uuid")
		}
		cipher, _ := scalar("cipher")
		aidStr, _ := scalar("alterId")
		aid, _ := strconv.Atoi(strings.TrimSpace(aidStr))
		cfg.UUID = strings.TrimSpace(uuid)
		cfg.AlterID = aid
		cfg.Security = defaultStr(strings.TrimSpace(cipher), "auto")
		if err := parseClashTransportOpts(fields, &cfg); err != nil {
			return nil, err
		}
		if cfg.TLS && cfg.SNI == "" {
			cfg.SNI = host
		}
		return buildProfile("vmess", name, host, port, cfg)

	case "trojan":
		pw, _ := scalar("password")
		if pw == "" {
			return nil, ImportIssue("Clash Trojan 节点缺少密码")
		}
		cfg.Password = pw
		cfg.TLS = true
		if err := parseClashTransportOpts(fields, &cfg); err != nil {
			return nil, err
		}
		if cfg.SNI == "" {
			cfg.SNI = host
		}
		return buildProfile("trojan", name, host, port, cfg)

	case "ss":
		if fields["plugin"] != nil {
			return nil, ImportIssue("Clash Shadowsocks 插件节点请使用原生 Mihomo 内核")
		}
		cipher, _ := scalar("cipher")
		pw, _ := scalar("password")
		if strings.TrimSpace(cipher) == "" || pw == "" {
			return nil, ImportIssue("Clash Shadowsocks 节点缺少加密方式或密码")
		}
		return buildProfile("ss", name, host, port, NodeConfig{
			Method:   strings.TrimSpace(cipher),
			Password: pw,
		})

	case "tuic":
		uuid, _ := scalar("uuid")
		pw, _ := scalar("password")
		if strings.TrimSpace(uuid) == "" {
			return nil, ImportIssue("Clash TUIC 节点缺少 uuid")
		}
		cc, _ := scalar("congestion-controller")
		udpMode, _ := scalar("udp-relay-mode")
		reduceRTT, _ := scalar("reduce-rtt")
		zeroRTT, _ := scalar("fast-open")
		cfg.UUID = strings.TrimSpace(uuid)
		cfg.Password = pw
		cfg.TLS = true
		if cfg.SNI == "" {
			cfg.SNI = host
		}
		cfg.CongestionControl = defaultStr(strings.TrimSpace(cc), "bbr")
		cfg.UDPRelayMode = defaultStr(strings.TrimSpace(udpMode), "native")
		cfg.ZeroRTT = parseTruthy(reduceRTT) || parseTruthy(zeroRTT)
		return buildProfile("tuic", name, host, port, cfg)

	case "socks5", "socks":
		user, _ := scalar("username")
		pw, _ := scalar("password")
		return buildProfile("socks", name, host, port, NodeConfig{
			Username: user,
			Password: pw,
			TLS:      cfg.TLS,
			SNI:      cfg.SNI,
			Insecure: cfg.Insecure,
		})

	case "http", "https":
		user, _ := scalar("username")
		pw, _ := scalar("password")
		isTLS := typ == "https" || cfg.TLS
		sni := cfg.SNI
		if isTLS && sni == "" {
			sni = host
		}
		return buildProfile("http", name, host, port, NodeConfig{
			Username: user,
			Password: pw,
			TLS:      isTLS,
			SNI:      sni,
			Insecure: cfg.Insecure,
		})

	default:
		return nil, ImportIssue("当前内嵌核心暂不支持该 Clash 节点协议类型")
	}
}
