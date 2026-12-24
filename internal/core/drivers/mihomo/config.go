// Package mihomo implements Veyra's native Mihomo adapter.
package mihomo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const maxConfigBytes = 2 << 20

// Explicitly supported top-level native options. Listener and controller
// settings are handled separately; integrations which can read/write files,
// start another listener, run scripts or mutate OS networking are not accepted.
var nativeFields = set("mode unified-delay log-level ipv6 tcp-concurrent find-process-mode global-client-fingerprint global-ua etag-support keep-alive-idle keep-alive-interval disable-keep-alive proxies proxy-groups rule-providers rules sub-rules hosts dns sniffer profile geodata-mode geodata-loader geosite-matcher")
var ownedFields = set("port socks-port redir-port tproxy-port mixed-port allow-lan bind-address external-controller external-controller-tls external-controller-unix external-controller-pipe external-controller-doh external-doh-server external-controller-routing-mark external-controller-cors secret authentication skip-auth-prefixes lan-allowed-ips lan-disallowed-ips tun ss-config vmess-config tuic-server inbound-tfo inbound-mptcp")
var safeProxyTypes = set("ss ssr vmess vless trojan socks5 http snell hysteria hysteria2 tuic wireguard direct reject dns anytls mieru")
var forbiddenNested = set("plugin plugin-opts private-key private-key-path private-key-file certificate certificate-path certificate-file ca-path ca-file ca ca-str key-file key-path file-path file interface-name routing-mark dialer-interface post-up post-down script scripts")

func set(in string) map[string]bool {
	out := map[string]bool{}
	for _, k := range strings.Fields(in) {
		out[k] = true
	}
	return out
}

// Prepare strictly parses YAML/JSON, validates the adapter's safety boundary,
// and preserves native data and order. The actual core validates this resulting
// config using CheckArgs before any runtime is launched.
func Prepare(raw []byte, mixedPort, controllerPort int, secret string) ([]byte, error) {
	if len(raw) == 0 || len(raw) > maxConfigBytes {
		return nil, errors.New("Mihomo 配置文件为空或超过 2 MiB")
	}
	if mixedPort < 1 || mixedPort > 65535 || controllerPort < 1 || controllerPort > 65535 || mixedPort == controllerPort {
		return nil, errors.New("Mihomo 本地端口无效或重复")
	}
	if len(secret) < 24 || len(secret) > 128 || strings.ContainsAny(secret, "\r\n\t ") {
		return nil, errors.New("Mihomo 控制密钥格式无效")
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, errors.New("Mihomo 配置 YAML/JSON 无效")
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("Mihomo 仅允许一个配置文档")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("Mihomo 配置必须是对象")
	}
	root := doc.Content[0]
	count := 0
	if err := checkTree(root, 0, &count); err != nil {
		return nil, err
	}
	providers, err := builtinProviders(field(root, "rule-providers"))
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i].Value, root.Content[i+1]
		if ownedFields[k] {
			continue
		}
		if !nativeFields[k] {
			return nil, fmt.Errorf("Mihomo 配置包含当前不支持的顶层字段 %q", k)
		}
		switch k {
		case "mode":
			if v.Kind != yaml.ScalarNode || v.Tag != "!!str" || !validMode(v.Value) {
				return nil, errors.New("Mihomo 仅支持 rule/global/direct 模式")
			}
		case "dns":
			if v.Kind != yaml.MappingNode {
				return nil, errors.New("Mihomo dns 必须是对象")
			}
			// Internal DNS is supported. Do not bind a second DNS listener.
			removeField(v, "listen")
			removeField(v, "listen-routing-mark")
			if err := checkNested(v); err != nil {
				return nil, err
			}
		case "proxies":
			if err := checkProxies(v); err != nil {
				return nil, err
			}
		case "proxy-groups":
			if err := checkGroups(v); err != nil {
				return nil, err
			}
		case "rules", "sub-rules":
			if err := checkRuleTree(v, providers); err != nil {
				return nil, err
			}
		case "profile", "sniffer":
			if v.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("Mihomo %s 必须是对象", k)
			}
			if err := checkNested(v); err != nil {
				return nil, err
			}
		}
	}
	// Supervisor-owned fields in the input are removed even if malformed;
	// they never control externally accessible listeners, auth or routing.
	for k := range ownedFields {
		removeField(root, k)
	}
	put(root, "port", scalar("!!int", "0"))
	put(root, "socks-port", scalar("!!int", "0"))
	put(root, "redir-port", scalar("!!int", "0"))
	put(root, "tproxy-port", scalar("!!int", "0"))
	put(root, "mixed-port", scalar("!!int", strconv.Itoa(mixedPort)))
	put(root, "allow-lan", scalar("!!bool", "false"))
	put(root, "bind-address", scalar("!!str", "127.0.0.1"))
	put(root, "external-controller", scalar("!!str", net.JoinHostPort("127.0.0.1", strconv.Itoa(controllerPort))))
	put(root, "secret", scalar("!!str", secret))
	put(root, "external-controller-tls", scalar("!!str", ""))
	put(root, "external-controller-unix", scalar("!!str", ""))
	put(root, "external-controller-pipe", scalar("!!str", ""))
	put(root, "external-doh-server", scalar("!!str", ""))
	tun := mapping()
	put(tun, "enable", scalar("!!bool", "false"))
	put(root, "tun", tun)
	cors := mapping()
	put(cors, "allow-origins", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{scalar("!!str", "http://127.0.0.1:"+strconv.Itoa(controllerPort))}})
	put(cors, "allow-private-network", scalar("!!bool", "false"))
	put(root, "external-controller-cors", cors)
	if field(root, "mode") == nil {
		put(root, "mode", scalar("!!str", "rule"))
	}
	if field(root, "find-process-mode") == nil {
		put(root, "find-process-mode", scalar("!!str", "always"))
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, errors.New("Mihomo 配置编码失败")
	}
	return out, nil
}

func validMode(s string) bool { return s == "rule" || s == "global" || s == "direct" }
func scalar(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}
func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }
func field(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
func removeField(n *yaml.Node, key string) {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
	}
}
func put(n *yaml.Node, key string, val *yaml.Node) {
	removeField(n, key)
	n.Content = append(n.Content, scalar("!!str", key), val)
}
func checkTree(n *yaml.Node, depth int, count *int) error {
	*count++
	if depth > 64 || *count > 100000 {
		return errors.New("Mihomo 配置嵌套或元素数量过多")
	}
	if n.Anchor != "" || n.Alias != nil || n.Kind == yaml.AliasNode {
		return errors.New("Mihomo 不支持 YAML 锚点、别名或合并键")
	}
	switch n.Kind {
	case yaml.MappingNode:
		if n.Tag != "!!map" || len(n.Content)%2 != 0 {
			return errors.New("Mihomo 配置映射无效")
		}
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || k.Value == "" || k.Value == "<<" || seen[k.Value] {
				return errors.New("Mihomo 配置包含重复或无效的映射键")
			}
			seen[k.Value] = true
		}
	case yaml.SequenceNode:
		if n.Tag != "!!seq" {
			return errors.New("Mihomo 配置序列类型无效")
		}
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str", "!!int", "!!bool", "!!float", "!!null":
		default:
			return errors.New("Mihomo 配置包含不支持的 YAML 类型")
		}
	default:
		return errors.New("Mihomo 配置元素无效")
	}
	for _, child := range n.Content {
		if err := checkTree(child, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}
func checkNested(n *yaml.Node) error {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			k, v := strings.ToLower(n.Content[i].Value), n.Content[i+1]
			if forbiddenNested[k] {
				return fmt.Errorf("Mihomo 当前不支持代理/高级配置字段 %q", k)
			}
			if k == "skip-cert-verify" && (v.Tag != "!!bool" || v.Value != "false") {
				return errors.New("Mihomo 不允许跳过 TLS 证书验证")
			}
			if err := checkNested(v); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, v := range n.Content {
			if err := checkNested(v); err != nil {
				return err
			}
		}
	}
	return nil
}
func checkProxies(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return errors.New("Mihomo proxies 必须是数组")
	}
	for _, p := range n.Content {
		if p.Kind != yaml.MappingNode {
			return errors.New("Mihomo 节点必须是对象")
		}
		t := field(p, "type")
		if t == nil || t.Tag != "!!str" || !safeProxyTypes[t.Value] {
			return errors.New("Mihomo 节点协议不在当前安全支持范围")
		}
		if err := checkNested(p); err != nil {
			return err
		}
	}
	return nil
}
func checkGroups(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return errors.New("Mihomo proxy-groups 必须是数组")
	}
	for _, g := range n.Content {
		if g.Kind != yaml.MappingNode {
			return errors.New("Mihomo 策略组必须是对象")
		}
		if field(g, "use") != nil || field(g, "include-all-providers") != nil {
			return errors.New("Mihomo 当前不支持外部代理提供器")
		}
		if err := checkNested(g); err != nil {
			return err
		}
	}
	return nil
}
func checkRuleTree(n *yaml.Node, providers map[string]bool) error {
	switch n.Kind {
	case yaml.SequenceNode:
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode || c.Tag != "!!str" {
				return errors.New("Mihomo 规则必须为字符串")
			}
			if err := validateProviderRule(c.Value, providers); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		for i := 1; i < len(n.Content); i += 2 {
			if err := checkRuleTree(n.Content[i], providers); err != nil {
				return err
			}
		}
	default:
		return errors.New("Mihomo 规则必须为数组或子规则映射")
	}
	return nil
}
func RunArgs(configPath, workDir string) []string { return []string{"-d", workDir, "-f", configPath} }
func CheckArgs(configPath, workDir string) []string {
	return append(RunArgs(configPath, workDir), "-t")
}
func VersionArgs() []string { return []string{"-v"} }
