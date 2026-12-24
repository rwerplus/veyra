package xray

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"veyra/internal/parser"
	"veyra/internal/storage"
)

// XHTTPProfile identifies the transport in the actual config (not its display name).
func XHTTPProfile(p storage.Profile) bool {
	c, e := parser.DecodeNodeConfig(p.ConfigJSON)
	if e != nil {
		return false
	}
	n := strings.ToLower(strings.TrimSpace(c.Network))
	return n == "xhttp" || n == "splithttp"
}

// BuildXHTTPProfile preserves VLESS XHTTP link parameters in native Xray JSON.
// Unknown or security-sensitive extensions are explicitly rejected; the
// supervisor additionally performs the native version's config check.
func BuildXHTTPProfile(p storage.Profile) ([]byte, error) {
	c, e := parser.DecodeNodeConfig(p.ConfigJSON)
	if e != nil || !XHTTPProfile(p) || !strings.EqualFold(p.Protocol, "vless") {
		return nil, errors.New("Xray 节点连接与测速仅支持 VLESS XHTTP")
	}
	if c.UUID == "" || p.Address == "" || p.Port < 1 || p.Port > 65535 {
		return nil, errors.New("XHTTP 节点认证或服务器参数无效")
	}
	if c.Insecure {
		return nil, errors.New("节点要求跳过 TLS 证书验证；当前安全模式不允许")
	}
	if c.TLSRecordFragment {
		return nil, errors.New("XHTTP 不支持内嵌 TLS 记录分片设置")
	}
	if !c.TLS && !c.Reality {
		return nil, errors.New("当前仅支持经过 TLS 或 REALITY 认证的 XHTTP 节点")
	}
	if c.Flow != "" {
		return nil, errors.New("XHTTP 节点含不兼容的 VLESS flow 参数")
	}
	q := url.Values{}
	if c.RawURI != "" {
		u, err := url.Parse(c.RawURI)
		if err != nil {
			return nil, errors.New("XHTTP 原始链接无效")
		}
		q, err = url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, errors.New("XHTTP 链接参数无效")
		}
	}
	for key, values := range q {
		if len(values) != 1 {
			return nil, errors.New("XHTTP 链接存在重复参数")
		}
		switch strings.ToLower(key) {
		case "type", "security", "sni", "servername", "fp", "pbk", "sid", "spx", "mode", "host", "path", "extra", "encryption", "flow", "alpn", "allowinsecure", "insecure", "pqv", "headertype":
		default:
			return nil, errors.New("XHTTP 链接存在当前未支持的扩展参数")
		}
	}
	if q.Get("headerType") != "" && q.Get("headerType") != "none" {
		return nil, errors.New("XHTTP 不支持额外 RAW 头部")
	}
	if q.Get("pqv") != "" {
		return nil, errors.New("尚未支持 XHTTP REALITY 后量子验证参数")
	}
	if enc := q.Get("encryption"); enc != "" && enc != "none" {
		return nil, errors.New("尚未支持 VLESS 扩展加密")
	}
	transport := map[string]any{"path": c.Path}
	if c.Host != "" {
		transport["host"] = c.Host
	}
	mode := q.Get("mode")
	switch mode {
	case "", "auto", "packet-up", "stream-up", "stream-one":
	default:
		return nil, errors.New("XHTTP mode 参数无效")
	}
	if mode != "" {
		transport["mode"] = mode
	}
	if raw := q.Get("extra"); raw != "" {
		var extra map[string]any
		if json.Unmarshal([]byte(raw), &extra) != nil || extra == nil {
			return nil, errors.New("XHTTP extra 必须为 JSON 对象")
		}
		if err := rejectUnsafe(extra); err != nil {
			return nil, errors.New("XHTTP extra 包含未支持的安全敏感参数")
		}
		// The official core accepts hazardous ranges at config-check time. Do not
		// start arbitrary extra tuning until each parameter has bounded validation.
		for k, v := range extra {
			switch k {
			case "noGRPCHeader", "noSSEHeader":
				if _, ok := v.(bool); !ok {
					return nil, errors.New("XHTTP extra 参数类型错误")
				}
			default:
				return nil, errors.New("XHTTP extra 含尚未验收的高级参数，请使用原生配置管理")
			}
		}
		transport["extra"] = extra
	}
	stream := map[string]any{"network": "xhttp", "xhttpSettings": transport, "security": "none"}
	if c.Reality {
		rs, err := realitySettings(c, q)
		if err != nil {
			return nil, err
		}
		stream["security"] = "reality"
		stream["realitySettings"] = rs
	} else if c.TLS {
		tls := map[string]any{"serverName": c.SNI}
		if c.Fingerprint != "" {
			tls["fingerprint"] = c.Fingerprint
		}
		if len(c.ALPN) > 0 {
			tls["alpn"] = c.ALPN
		}
		stream["security"] = "tls"
		stream["tlsSettings"] = tls
	}
	out := map[string]any{"protocol": "vless", "tag": "proxy",
		"settings":       map[string]any{"address": p.Address, "port": p.Port, "id": c.UUID, "encryption": "none"},
		"streamSettings": stream}
	return json.Marshal(map[string]any{"outbounds": []any{out}})
}

func realitySettings(c parser.NodeConfig, q url.Values) (map[string]any, error) {
	if c.RealityPubKey == "" || c.SNI == "" {
		return nil, errors.New("REALITY 的公钥或 SNI 缺失")
	}
	fingerprint := c.Fingerprint
	if fingerprint == "" {
		fingerprint = "chrome"
	}
	rs := map[string]any{"serverName": c.SNI, "fingerprint": fingerprint, "publicKey": c.RealityPubKey, "shortId": c.RealityShortID}
	if q.Get("spx") != "" {
		rs["spiderX"] = q.Get("spx")
	}
	return rs, nil
}

// UsesRelay preserves the original embedded TCP path unless the user explicitly
// selects a physical adapter. XHTTP always requires Xray.
func UsesRelay(p storage.Profile, iface string) bool {
	return XHTTPProfile(p) || (iface != "" && tcpReality(p))
}

func tcpReality(p storage.Profile) bool {
	if !strings.EqualFold(p.Protocol, "vless") {
		return false
	}
	c, err := parser.DecodeNodeConfig(p.ConfigJSON)
	if err != nil || !c.Reality {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(c.Network)) {
	case "", "tcp", "raw":
		return true
	}
	return false
}

func BuildProfile(p storage.Profile) ([]byte, error) {
	if XHTTPProfile(p) {
		return BuildXHTTPProfile(p)
	}
	if !tcpReality(p) {
		return nil, errors.New("指定出口仅支持 VLESS XHTTP 或 TCP REALITY 节点")
	}
	c, _ := parser.DecodeNodeConfig(p.ConfigJSON)
	if c.UUID == "" || p.Address == "" || p.Port < 1 || p.Port > 65535 {
		return nil, errors.New("VLESS 节点认证或服务器参数无效")
	}
	if c.Insecure || c.TLSRecordFragment || len(c.ALPN) > 0 || len(c.Headers) > 0 || c.Host != "" || c.Path != "" || c.ServiceName != "" {
		return nil, errors.New("TCP REALITY 节点含不兼容的传输或 TLS 设置")
	}
	if c.Flow != "" && c.Flow != "xtls-rprx-vision" {
		return nil, errors.New("不支持此 VLESS flow 参数")
	}
	q := url.Values{}
	if c.RawURI != "" {
		u, err := url.Parse(c.RawURI)
		if err != nil || !strings.EqualFold(u.Scheme, "vless") {
			return nil, errors.New("VLESS 原始链接无效")
		}
		q, err = url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, errors.New("VLESS 链接参数无效")
		}
	}
	for k, v := range q {
		if len(v) != 1 {
			return nil, errors.New("VLESS 链接存在重复参数")
		}
		switch k {
		case "type", "security", "sni", "serverName", "fp", "pbk", "sid", "spx", "flow":
		case "encryption", "headerType":
			if v[0] != "" && v[0] != "none" {
				return nil, errors.New("尚未支持该 VLESS 加密或头部设置")
			}
		case "allowInsecure", "insecure":
			if v[0] != "0" && v[0] != "false" {
				return nil, errors.New("不允许跳过证书验证")
			}
		default:
			return nil, errors.New("TCP REALITY 链接存在未支持的扩展参数")
		}
	}
	rs, err := realitySettings(c, q)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"protocol": "vless", "tag": "proxy",
		"settings":       map[string]any{"address": p.Address, "port": p.Port, "id": c.UUID, "encryption": "none", "flow": c.Flow},
		"streamSettings": map[string]any{"network": "raw", "security": "reality", "realitySettings": rs},
	}
	return json.Marshal(map[string]any{"outbounds": []any{out}})
}
