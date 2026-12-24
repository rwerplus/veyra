package parser

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"veyra/internal/storage"
)

// ImportIssue contains only fixed, user-facing diagnostic text. Never interpolate
// untrusted URLs, subscription bodies, credentials, or arbitrary field values.
type ImportIssue string

func (e ImportIssue) Error() string { return string(e) }

// SafeImportError is suitable for the local UI and log ring. net/url errors can
// contain the input URI including credentials, so never print them verbatim.
func SafeImportError(err error) string {
	if issue, ok := err.(ImportIssue); ok {
		return issue.Error()
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "missing scheme"):
		return "不是有效的节点分享链接或可识别的订阅内容"
	case strings.Contains(msg, "missing password"), strings.Contains(msg, "missing uuid"):
		return "节点缺少认证信息"
	case strings.Contains(msg, "invalid port"), strings.Contains(msg, "empty hostname"):
		return "服务器地址或端口无效"
	default:
		return "节点分享链接格式或参数无效"
	}
}

// parseHysteria2Ports maps the official multi-port format (443,1000-2000)
// to the pinned sing-box server_ports range syntax. The initial port is also
// kept for the node display; it is not used to replace the full range.
func parseHysteria2Ports(raw string) (int, []string, error) {
	if raw == "" {
		return 443, nil, nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 128 {
		return 0, nil, ImportIssue("HY2 端口列表过长")
	}
	first := 0
	var ranges []string
	for _, part := range parts {
		bounds := strings.Split(part, "-")
		if len(bounds) > 2 {
			return 0, nil, ImportIssue("HY2 端口范围无效")
		}
		lo, e := strconv.Atoi(bounds[0])
		if e != nil || lo < 1 || lo > 65535 {
			return 0, nil, ImportIssue("HY2 端口无效")
		}
		hi := lo
		if len(bounds) == 2 {
			hi, e = strconv.Atoi(bounds[1])
			if e != nil || hi < lo || hi > 65535 {
				return 0, nil, ImportIssue("HY2 端口范围无效")
			}
		}
		if first == 0 {
			first = lo
		}
		ranges = append(ranges, fmt.Sprintf("%d:%d", lo, hi))
	}
	if len(parts) == 1 && !strings.Contains(parts[0], "-") {
		return first, nil, nil
	}
	return first, ranges, nil
}

// url.Parse rejects a multi-port authority. Parse only the authority's
// port suffix, leaving escaped credentials, IPv6 brackets and query untouched.
func parseHysteria2URL(raw string) (*url.URL, []string, error) {
	i := strings.Index(raw, "://")
	if i < 0 {
		return nil, nil, ImportIssue("HY2 分享链接格式无效")
	}
	start := i + 3
	end := len(raw)
	if n := strings.IndexAny(raw[start:], "/?#"); n >= 0 {
		end = start + n
	}
	authority := raw[start:end]
	hostStart := strings.LastIndex(authority, "@") + 1
	hostPart := authority[hostStart:]
	portIndex := -1
	if strings.HasPrefix(hostPart, "[") {
		closeBracket := strings.Index(hostPart, "]")
		if closeBracket < 0 {
			return nil, nil, ImportIssue("HY2 IPv6 地址无效")
		}
		if closeBracket+1 < len(hostPart) {
			if hostPart[closeBracket+1] != ':' {
				return nil, nil, ImportIssue("HY2 地址无效")
			}
			portIndex = hostStart + closeBracket + 1
		}
	} else if n := strings.LastIndex(hostPart, ":"); n >= 0 {
		if strings.Contains(hostPart[:n], ":") {
			return nil, nil, ImportIssue("HY2 IPv6 地址需要方括号")
		}
		portIndex = hostStart + n
	}
	var ranges []string
	if portIndex >= 0 {
		port, r, err := parseHysteria2Ports(authority[portIndex+1:])
		if err != nil {
			return nil, nil, err
		}
		if authority[portIndex+1:] == "" {
			return nil, nil, ImportIssue("HY2 端口为空")
		}
		ranges = r
		raw = raw[:start] + authority[:portIndex+1] + strconv.Itoa(port) + raw[end:]
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil, ImportIssue("HY2 分享链接格式无效")
	}
	return u, ranges, nil
}

func parseHysteria2(raw string) (*storage.Profile, error) {
	u, ranges, err := parseHysteria2URL(raw)
	if err != nil {
		return nil, err
	}
	host, port, err := extractHostPort(u, 443)
	if err != nil {
		return nil, ImportIssue("HY2 服务器地址或端口无效")
	}
	password := ""
	if u.User != nil {
		password = u.User.Username()
		if p, ok := u.User.Password(); ok {
			password += ":" + p
		}
	}
	if password == "" {
		return nil, ImportIssue("HY2 缺少认证密码")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, ImportIssue("HY2 查询参数格式无效")
	}
	for key, values := range q {
		if len(values) != 1 {
			return nil, ImportIssue("HY2 查询参数重复")
		}
		switch key {
		case "obfs", "obfs-password", "sni", "insecure", "allowInsecure", "alpn", "up", "down":
		case "mport":
			// Some exporters keep a single port for display and supply the
			// complete hopping set in the query. Never add an extra port.
			if values[0] == "" {
				return nil, ImportIssue("HY2 跳跃端口 mport 不能为空")
			}
			first, ports, err := parseHysteria2Ports(values[0])
			if err != nil {
				return nil, err
			}
			if len(ports) == 0 {
				ports = []string{fmt.Sprintf("%d:%d", first, first)}
			}
			if len(ranges) > 0 && !slices.Equal(ranges, ports) {
				return nil, ImportIssue("HY2 链接中的端口范围与 mport 不一致，请只保留一种写法")
			}
			ranges = ports
		case "pinSHA256", "pinsha256", "ech":
			if values[0] != "" {
				return nil, ImportIssue("HY2 证书指纹或 ECH 参数尚未接入内嵌核心；不得忽略证书验证要求")
			}
		default:
			return nil, ImportIssue("HY2 包含当前版本未支持的参数")
		}
	}
	if q.Get("obfs") != "" && q.Get("obfs") != "salamander" {
		return nil, ImportIssue("当前内嵌核心仅支持 HY2 salamander 混淆")
	}
	if (q.Get("obfs") == "") != (q.Get("obfs-password") == "") {
		return nil, ImportIssue("HY2 混淆类型与密码必须同时提供")
	}
	parseBandwidth := func(raw string) (int, error) {
		if raw == "" {
			return 0, nil
		}
		n, e := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.ToLower(raw), "mbps")))
		if e != nil || n <= 0 || n > 1000000 {
			return 0, ImportIssue("HY2 带宽参数必须是正整数 Mbps")
		}
		return n, nil
	}
	up, err := parseBandwidth(q.Get("up"))
	if err != nil {
		return nil, err
	}
	down, err := parseBandwidth(q.Get("down"))
	if err != nil {
		return nil, err
	}
	cfg := NodeConfig{Password: password, TLS: true, SNI: firstNonEmpty(q.Get("sni"), host), ALPN: splitCSV(q.Get("alpn")),
		Insecure: parseTruthy(q.Get("insecure")) || parseTruthy(q.Get("allowInsecure")), Obfs: q.Get("obfs"), ObfsPassword: q.Get("obfs-password"),
		UpMbps: up, DownMbps: down, ServerPorts: ranges, RawURI: raw}
	return buildProfile("hy2", decodeFragment(u.Fragment, host, port), host, port, cfg)
}
