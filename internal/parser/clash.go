package parser

import (
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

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
	if typ != "hysteria2" && typ != "hy2" {
		return nil, ImportIssue("当前 Clash 节点导入仅支持 Hysteria 2；其他协议请使用分享链接")
	}
	for k := range fields {
		switch k {
		case "name", "type", "server", "port", "ports", "hop-interval", "password", "sni", "skip-cert-verify", "obfs", "obfs-password", "up", "down", "alpn", "udp":
		case "fingerprint", "pinSHA256", "ech-opts", "ech":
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
	for _, k := range []string{"sni", "obfs", "obfs-password", "up", "down"} {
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
	uri := "hy2://" + url.User(pw).String() + "@" + host + ":" + port + "/?" + q.Encode() + "#" + url.PathEscape(name)
	p, e := parseHysteria2(uri)
	if e != nil {
		return nil, e
	}
	cfg, e := DecodeNodeConfig(p.ConfigJSON)
	if e != nil {
		return nil, ImportIssue("Clash HY2 转换失败")
	}
	if hop, _ := scalar("hop-interval"); hop != "" {
		n, e := strconv.Atoi(hop)
		if e != nil || n < 1 || n > 86400 || len(cfg.ServerPorts) == 0 {
			return nil, ImportIssue("Clash HY2 跳跃间隔须为 1–86400 整数秒且配置端口范围")
		}
		cfg.HopInterval = (time.Duration(n) * time.Second).String()
	}
	p.ConfigJSON, e = cfg.Marshal()
	return p, e
}
