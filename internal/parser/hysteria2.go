package parser

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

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

// parseHysteria2QueryPorts accepts query/finalmask port-hopping lists using
// comma or semicolon separators and '-' or ':' range separators.
func parseHysteria2QueryPorts(raw string) (int, []string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil, ImportIssue("HY2 跳跃端口 mport 不能为空")
	}
	normalized := strings.ReplaceAll(trimmed, ";", ",")
	rawParts := strings.Split(normalized, ",")
	if len(rawParts) > 128 {
		return 0, nil, ImportIssue("HY2 端口列表过长")
	}
	parts := make([]string, len(rawParts))
	for i, part := range rawParts {
		part = strings.TrimSpace(part)
		part = strings.ReplaceAll(part, ":", "-")
		parts[i] = part
	}
	return parseHysteria2Ports(strings.Join(parts, ","))
}

// url.Parse rejects a multi-port authority and unescaped '%' in fragments.
// Split the fragment first and rewrite only the authority's port suffix,
// leaving escaped credentials, IPv6 brackets, query, and RawURI untouched.
func parseHysteria2URL(raw string) (*url.URL, []string, string, error) {
	rawNoFrag, rawFrag, _ := strings.Cut(raw, "#")
	i := strings.Index(rawNoFrag, "://")
	if i < 0 {
		return nil, nil, "", ImportIssue("HY2 分享链接格式无效")
	}
	start := i + 3
	end := len(rawNoFrag)
	if n := strings.IndexAny(rawNoFrag[start:], "/?"); n >= 0 {
		end = start + n
	}
	authority := rawNoFrag[start:end]
	hostStart := strings.LastIndex(authority, "@") + 1
	hostPart := authority[hostStart:]
	portIndex := -1
	if strings.HasPrefix(hostPart, "[") {
		closeBracket := strings.Index(hostPart, "]")
		if closeBracket < 0 {
			return nil, nil, "", ImportIssue("HY2 IPv6 地址无效")
		}
		if closeBracket+1 < len(hostPart) {
			if hostPart[closeBracket+1] != ':' {
				return nil, nil, "", ImportIssue("HY2 地址无效")
			}
			portIndex = hostStart + closeBracket + 1
		}
	} else if n := strings.LastIndex(hostPart, ":"); n >= 0 {
		if strings.Contains(hostPart[:n], ":") {
			return nil, nil, "", ImportIssue("HY2 IPv6 地址需要方括号")
		}
		portIndex = hostStart + n
	}
	var ranges []string
	if portIndex >= 0 {
		port, r, err := parseHysteria2Ports(authority[portIndex+1:])
		if err != nil {
			return nil, nil, "", err
		}
		if authority[portIndex+1:] == "" {
			return nil, nil, "", ImportIssue("HY2 端口为空")
		}
		ranges = r
		rawNoFrag = rawNoFrag[:start] + authority[:portIndex+1] + strconv.Itoa(port) + rawNoFrag[end:]
	}
	u, err := url.Parse(rawNoFrag)
	if err != nil {
		return nil, nil, "", ImportIssue("HY2 分享链接格式无效")
	}
	return u, ranges, rawFrag, nil
}

func parseHY2Bool(raw string) (bool, bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return false, false, nil
	case "1", "true", "yes":
		return true, true, nil
	case "0", "false", "no":
		return false, true, nil
	default:
		return false, false, ImportIssue("HY2 布尔参数格式无效")
	}
}

func parseHY2Bandwidth(raw string) (int, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, nil
	}
	scale := "mbps"
	switch {
	case strings.HasSuffix(s, "gbps"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "gbps"))
		scale = "gbps"
	case strings.HasSuffix(s, "mbps"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "mbps"))
		scale = "mbps"
	case strings.HasSuffix(s, "kbps"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "kbps"))
		scale = "kbps"
	case strings.HasSuffix(s, "g"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "g"))
		scale = "gbps"
	case strings.HasSuffix(s, "m"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "m"))
		scale = "mbps"
	case strings.HasSuffix(s, "k"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "k"))
		scale = "kbps"
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, ImportIssue("HY2 带宽参数必须是有效的 Mbps 数值")
	}
	if n == 0 {
		return 0, nil
	}
	switch scale {
	case "gbps":
		if n > 1000 {
			return 0, ImportIssue("HY2 带宽参数必须是有效的 Mbps 数值")
		}
		return n * 1000, nil
	case "kbps":
		if n > 1000000000 {
			return 0, ImportIssue("HY2 带宽参数必须是有效的 Mbps 数值")
		}
		return (n + 999) / 1000, nil
	default:
		if n > 1000000 {
			return 0, ImportIssue("HY2 带宽参数必须是有效的 Mbps 数值")
		}
		return n, nil
	}
}

func parseHY2Duration(raw string, maxSec int) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n == 0 {
			return 0, nil
		}
		if n < 1 || n > maxSec {
			return 0, ImportIssue("HY2 时间参数超出有效范围")
		}
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, ImportIssue("HY2 时间参数格式无效")
	}
	if d == 0 {
		return 0, nil
	}
	if d < time.Second || d > time.Duration(maxSec)*time.Second {
		return 0, ImportIssue("HY2 时间参数超出有效范围")
	}
	return d, nil
}

func parseHY2HopInterval(raw string) (string, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", nil
	}
	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return "", "", ImportIssue("HY2 跳跃间隔范围无效")
		}
		lo, err := parseHY2Duration(parts[0], 86400)
		if err != nil || lo < time.Second {
			return "", "", ImportIssue("HY2 跳跃间隔范围无效")
		}
		hi, err := parseHY2Duration(parts[1], 86400)
		if err != nil || hi < lo {
			return "", "", ImportIssue("HY2 跳跃间隔范围无效")
		}
		return lo.String(), hi.String(), nil
	}
	d, err := parseHY2Duration(s, 86400)
	if err != nil {
		return "", "", ImportIssue("HY2 跳跃间隔范围无效")
	}
	if d == 0 {
		return "", "", nil
	}
	return d.String(), "", nil
}

func parseHY2Bytes(raw string, maxBytes uint64) (uint64, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, nil
	}
	var mult uint64 = 1
	suffixes := []struct {
		suffix string
		mult   uint64
	}{
		{"gib", 1 << 30}, {"gi", 1 << 30}, {"gb", 1 << 30}, {"g", 1 << 30},
		{"mib", 1 << 20}, {"mi", 1 << 20}, {"mb", 1 << 20}, {"m", 1 << 20},
		{"kib", 1 << 10}, {"ki", 1 << 10}, {"kb", 1 << 10}, {"k", 1 << 10},
		{"b", 1},
	}
	for _, entry := range suffixes {
		if strings.HasSuffix(s, entry.suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, entry.suffix))
			mult = entry.mult
			break
		}
	}
	if s == "" || strings.HasPrefix(s, "-") {
		return 0, ImportIssue("HY2 窗口大小参数无效")
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, ImportIssue("HY2 窗口大小参数无效")
	}
	if n == 0 {
		return 0, nil
	}
	if n > maxBytes/mult {
		return 0, ImportIssue("HY2 窗口大小参数超出范围")
	}
	return n * mult, nil
}

func isKnownUTLSBrowserFP(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "none", "chrome", "firefox", "safari", "ios", "android", "edge", "360", "qq", "random", "randomized", "chrome_auto", "firefox_auto":
		return true
	default:
		return false
	}
}

type hy2FinalMaskResult struct {
	salamanderPassword string
	hasSalamander      bool
	ports              []string
	hopMin             string
	hopMax             string
}

func jsonScalarToString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x || x < 0 || x > 86400 {
			return "", false
		}
		return strconv.FormatInt(int64(x), 10), true
	default:
		return "", false
	}
}

func parseHY2FinalMask(raw string) (hy2FinalMaskResult, error) {
	var out hy2FinalMaskResult
	s := strings.TrimSpace(raw)
	if s == "" {
		return out, nil
	}
	if len(s) > 16384 {
		return out, ImportIssue("HY2 finalmask 参数过长")
	}
	var doc struct {
		TCP []json.RawMessage `json:"tcp"`
		UDP []struct {
			Type     string         `json:"type"`
			Settings map[string]any `json:"settings"`
		} `json:"udp"`
	}
	if err := json.Unmarshal([]byte(s), &doc); err != nil {
		return out, ImportIssue("HY2 finalmask 参数格式无效")
	}
	if len(doc.TCP) > 0 {
		return out, ImportIssue("HY2 finalmask 包含当前内嵌核心不支持的伪装类型")
	}
	for _, entry := range doc.UDP {
		switch strings.ToLower(strings.TrimSpace(entry.Type)) {
		case "salamander":
			if out.hasSalamander {
				return out, ImportIssue("HY2 finalmask 包含重复的 salamander 配置")
			}
			pw, ok := entry.Settings["password"].(string)
			if !ok || pw == "" {
				return out, ImportIssue("HY2 finalmask 混淆密码缺失")
			}
			out.hasSalamander = true
			out.salamanderPassword = pw
		case "udphop":
			if len(out.ports) > 0 {
				return out, ImportIssue("HY2 finalmask 包含重复的 udphop 配置")
			}
			rawPorts, hasRemote := entry.Settings["remotePorts"]
			if !hasRemote {
				rawPorts = entry.Settings["ports"]
			}
			portStr, ok := rawPorts.(string)
			if !ok || strings.TrimSpace(portStr) == "" {
				return out, ImportIssue("HY2 跳跃端口 mport 不能为空")
			}
			first, ports, err := parseHysteria2QueryPorts(portStr)
			if err != nil {
				return out, err
			}
			if len(ports) == 0 {
				ports = []string{fmt.Sprintf("%d:%d", first, first)}
			}
			out.ports = ports
			if rawInterval, ok := entry.Settings["interval"]; ok && rawInterval != nil {
				is, ok := jsonScalarToString(rawInterval)
				if !ok {
					return out, ImportIssue("HY2 跳跃间隔范围无效")
				}
				lo, hi, err := parseHY2HopInterval(is)
				if err != nil {
					return out, err
				}
				out.hopMin, out.hopMax = lo, hi
			}
			if rawMin, ok := entry.Settings["intervalMin"]; ok && rawMin != nil {
				ms, ok := jsonScalarToString(rawMin)
				if !ok {
					return out, ImportIssue("HY2 跳跃间隔范围无效")
				}
				d, err := parseHY2Duration(ms, 86400)
				if err != nil {
					return out, ImportIssue("HY2 跳跃间隔范围无效")
				}
				if d > 0 {
					if out.hopMin != "" && out.hopMin != d.String() {
						return out, ImportIssue("HY2 跳跃间隔范围无效")
					}
					out.hopMin = d.String()
				}
			}
			if rawMax, ok := entry.Settings["intervalMax"]; ok && rawMax != nil {
				ms, ok := jsonScalarToString(rawMax)
				if !ok {
					return out, ImportIssue("HY2 跳跃间隔范围无效")
				}
				d, err := parseHY2Duration(ms, 86400)
				if err != nil {
					return out, ImportIssue("HY2 跳跃间隔范围无效")
				}
				if d > 0 {
					if out.hopMax != "" && out.hopMax != d.String() {
						return out, ImportIssue("HY2 跳跃间隔范围无效")
					}
					out.hopMax = d.String()
				}
			}
		default:
			return out, ImportIssue("HY2 finalmask 包含当前内嵌核心不支持的伪装类型")
		}
	}
	return out, nil
}

func parseHysteria2(raw string) (*storage.Profile, error) {
	u, ranges, rawFrag, err := parseHysteria2URL(raw)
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
	q, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, ";", "%3B"))
	if err != nil {
		return nil, ImportIssue("HY2 查询参数格式无效")
	}
	norm := make(map[string]string, len(q))
	for key, values := range q {
		if len(values) != 1 {
			return nil, ImportIssue("HY2 查询参数重复")
		}
		lk := strings.ToLower(strings.TrimSpace(key))
		if lk == "" {
			if values[0] != "" {
				return nil, ImportIssue("HY2 查询参数格式无效")
			}
			continue
		}
		if _, exists := norm[lk]; exists {
			return nil, ImportIssue("HY2 查询参数重复")
		}
		norm[lk] = values[0]
	}

	var (
		sni                     string
		alpn                    []string
		insecure                bool
		obfs                    string
		obfsPassword            string
		upMbps                  int
		downMbps                int
		hopInterval             string
		hopIntervalMax          string
		network                 string
		bbrProfile              string
		idleTimeout             string
		keepAlivePeriod         string
		streamReceiveWindow     uint64
		connectionReceiveWindow uint64
		maxConcurrentStreams    int
		initialPacketSize       int
		disablePathMTUDiscovery bool
		remark                  string
		fmResult                hy2FinalMaskResult
		hasFM                   bool
	)

	setAlias := func(dst *string, val string) error {
		if val == "" {
			return nil
		}
		if *dst != "" && *dst != val {
			return ImportIssue("HY2 查询参数重复")
		}
		*dst = val
		return nil
	}

	for lk, val := range norm {
		switch lk {
		case "sni", "peer", "servername", "server_name", "server-name":
			trimmed := strings.TrimSpace(val)
			if strings.ContainsAny(trimmed, "; \t\r\n") {
				return nil, ImportIssue("HY2 查询参数格式无效")
			}
			if err := setAlias(&sni, trimmed); err != nil {
				return nil, err
			}
		case "alpn":
			alpn = splitCSV(val)
		case "insecure", "allowinsecure", "allow_insecure", "skip-cert-verify", "skip_cert_verify":
			b, _, err := parseHY2Bool(val)
			if err != nil {
				return nil, err
			}
			if b {
				insecure = true
			}
		case "obfs":
			lower := strings.ToLower(strings.TrimSpace(val))
			switch lower {
			case "", "none":
			case "salamander":
				obfs = "salamander"
			default:
				return nil, ImportIssue("当前内嵌核心仅支持 HY2 salamander 混淆")
			}
		case "obfs-password", "obfs_password", "obfspassword", "obfsparam", "obfs-param", "obfs_param":
			if err := setAlias(&obfsPassword, val); err != nil {
				return nil, err
			}
		case "up", "upmbps", "up_mbps", "up-mbps":
			n, err := parseHY2Bandwidth(val)
			if err != nil {
				return nil, err
			}
			if upMbps != 0 && n != 0 && upMbps != n {
				return nil, ImportIssue("HY2 查询参数重复")
			}
			if n != 0 {
				upMbps = n
			}
		case "down", "downmbps", "down_mbps", "down-mbps":
			n, err := parseHY2Bandwidth(val)
			if err != nil {
				return nil, err
			}
			if downMbps != 0 && n != 0 && downMbps != n {
				return nil, ImportIssue("HY2 查询参数重复")
			}
			if n != 0 {
				downMbps = n
			}
		case "mport", "ports", "port-hopping":
			if strings.TrimSpace(val) == "" {
				return nil, ImportIssue("HY2 跳跃端口 mport 不能为空")
			}
			first, ports, err := parseHysteria2QueryPorts(val)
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
		case "hop-interval", "hop_interval", "hopinterval", "hop", "port-hopping-interval":
			lo, hi, err := parseHY2HopInterval(val)
			if err != nil {
				return nil, err
			}
			if err := setAlias(&hopInterval, lo); err != nil {
				return nil, ImportIssue("HY2 跳跃间隔范围无效")
			}
			if err := setAlias(&hopIntervalMax, hi); err != nil {
				return nil, ImportIssue("HY2 跳跃间隔范围无效")
			}
		case "hop-interval-max", "hop_interval_max", "hopintervalmax":
			d, err := parseHY2Duration(val, 86400)
			if err != nil {
				return nil, ImportIssue("HY2 跳跃间隔范围无效")
			}
			if d > 0 {
				if err := setAlias(&hopIntervalMax, d.String()); err != nil {
					return nil, ImportIssue("HY2 跳跃间隔范围无效")
				}
			}
		case "fm", "finalmask":
			if hasFM {
				return nil, ImportIssue("HY2 查询参数重复")
			}
			res, err := parseHY2FinalMask(val)
			if err != nil {
				return nil, err
			}
			fmResult = res
			hasFM = true
		case "disable_mtu_discovery", "disable-mtu-discovery", "disable_path_mtu_discovery", "disable-path-mtu-discovery":
			b, _, err := parseHY2Bool(val)
			if err != nil {
				return nil, err
			}
			if b {
				disablePathMTUDiscovery = true
			}
		case "idle_timeout", "idle-timeout", "max_idle_time", "max-idle-time":
			d, err := parseHY2Duration(val, 3600)
			if err != nil {
				return nil, err
			}
			if d > 0 {
				idleTimeout = d.String()
			}
		case "keep_alive_period", "keep-alive-period", "heartbeat":
			d, err := parseHY2Duration(val, 3600)
			if err != nil {
				return nil, err
			}
			if d > 0 {
				keepAlivePeriod = d.String()
			}
		case "recv_window", "recv-window", "stream_receive_window", "stream-receive-window",
			"init_stream_receive_window", "init-stream-receive-window", "max_stream_receive_window", "max-stream-receive-window":
			n, err := parseHY2Bytes(val, 512<<20)
			if err != nil {
				return nil, err
			}
			if n > streamReceiveWindow {
				streamReceiveWindow = n
			}
		case "recv_window_conn", "recv-window-conn", "connection_receive_window", "connection-receive-window",
			"init_conn_receive_window", "init-conn-receive-window", "max_conn_receive_window", "max-conn-receive-window":
			n, err := parseHY2Bytes(val, 1<<30)
			if err != nil {
				return nil, err
			}
			if n > connectionReceiveWindow {
				connectionReceiveWindow = n
			}
		case "bbr_profile", "bbr-profile", "bbrprofile":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "":
			case "standard", "conservative", "aggressive":
				bbrProfile = strings.ToLower(strings.TrimSpace(val))
			default:
				return nil, ImportIssue("HY2 包含当前版本未支持的参数")
			}
		case "initial_packet_size", "initial-packet-size":
			if strings.TrimSpace(val) != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil || (n != 0 && (n < 1200 || n > 1500)) {
					return nil, ImportIssue("HY2 初始包大小参数无效")
				}
				initialPacketSize = n
			}
		case "max_concurrent_streams", "max-concurrent-streams":
			if strings.TrimSpace(val) != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil || n < 0 || n > 65535 {
					return nil, ImportIssue("HY2 并发流参数无效")
				}
				maxConcurrentStreams = n
			}
		case "fastopen", "fast-open", "fast_open", "tfo", "lazy", "brutal", "brutal_debug", "brutal-debug":
			if _, _, err := parseHY2Bool(val); err != nil {
				return nil, err
			}
		case "udp", "udprelay", "udp-relay", "udp_relay":
			b, set, err := parseHY2Bool(val)
			if err != nil {
				return nil, err
			}
			if set && !b {
				network = "tcp"
			}
		case "security":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "", "tls":
			default:
				return nil, ImportIssue("HY2 包含当前版本未支持的参数")
			}
		case "type":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "", "udp", "quic", "hysteria2", "hy2":
			default:
				return nil, ImportIssue("HY2 包含当前版本未支持的参数")
			}
		case "network":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "", "udp", "tcp,udp", "udp,tcp", "quic":
			case "tcp":
				network = "tcp"
			default:
				return nil, ImportIssue("HY2 包含当前版本未支持的参数")
			}
		case "protocol":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "", "hysteria2", "hy2":
			default:
				return nil, ImportIssue("HY2 包含当前版本未支持的参数")
			}
		case "cwnd":
			if strings.TrimSpace(val) != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil || n < 0 || n > 65535 {
					return nil, ImportIssue("HY2 包含当前版本未支持的参数")
				}
			}
		case "fp", "client-fingerprint", "client_fingerprint":
			if !isKnownUTLSBrowserFP(val) {
				return nil, ImportIssue("HY2 证书指纹、自定义 CA 或 ECH 参数尚未接入内嵌核心；不得忽略证书验证要求")
			}
		case "disable_sni", "disable-sni", "sni_disabled", "sni-disabled":
			b, _, err := parseHY2Bool(val)
			if err != nil {
				return nil, err
			}
			if b {
				return nil, ImportIssue("HY2 禁用 SNI 参数暂未接入内嵌核心")
			}
		case "remarks", "remark":
			if remark == "" && strings.TrimSpace(val) != "" {
				remark = strings.TrimSpace(val)
			}
		case "flag":
		case "pinsha256", "pin_sha256", "pin-sha256", "pcs", "vcn", "fingerprint", "cert-fingerprint", "cert_fingerprint",
			"ech", "ech-opts", "ech_config", "ca", "ca-str", "ca_str", "cacert", "certificate":
			if val != "" {
				return nil, ImportIssue("HY2 证书指纹、自定义 CA 或 ECH 参数尚未接入内嵌核心；不得忽略证书验证要求")
			}
		case "realm", "realm-id", "realm_id", "stun", "lport", "auth":
			if val != "" {
				return nil, ImportIssue("暂不支持 HY2 Realm 参数")
			}
		default:
			return nil, ImportIssue("HY2 包含当前版本未支持的参数")
		}
	}

	if hasFM {
		if fmResult.hasSalamander {
			if _, hasObfs := norm["obfs"]; hasObfs && obfs == "" {
				return nil, ImportIssue("HY2 finalmask 与 obfs 参数不一致")
			}
			if obfsPassword != "" && obfsPassword != fmResult.salamanderPassword {
				return nil, ImportIssue("HY2 finalmask 与 obfs-password 参数不一致")
			}
			obfs = "salamander"
			obfsPassword = fmResult.salamanderPassword
		}
		if len(fmResult.ports) > 0 {
			if len(ranges) > 0 && !slices.Equal(ranges, fmResult.ports) {
				return nil, ImportIssue("HY2 链接中的端口范围与 mport 不一致，请只保留一种写法")
			}
			ranges = fmResult.ports
		}
		if fmResult.hopMin != "" {
			if hopInterval != "" && hopInterval != fmResult.hopMin {
				return nil, ImportIssue("HY2 跳跃间隔范围无效")
			}
			hopInterval = fmResult.hopMin
		}
		if fmResult.hopMax != "" {
			if hopIntervalMax != "" && hopIntervalMax != fmResult.hopMax {
				return nil, ImportIssue("HY2 跳跃间隔范围无效")
			}
			hopIntervalMax = fmResult.hopMax
		}
	}

	if (obfs == "") != (obfsPassword == "") {
		return nil, ImportIssue("HY2 混淆类型与密码必须同时提供")
	}
	if hopInterval != "" && hopIntervalMax != "" {
		lo, err1 := time.ParseDuration(hopInterval)
		hi, err2 := time.ParseDuration(hopIntervalMax)
		if err1 != nil || err2 != nil || lo < time.Second || hi < lo {
			return nil, ImportIssue("HY2 跳跃间隔范围无效")
		}
	}

	name := decodeFragment(rawFrag, "", 0)
	if name == "" && remark != "" {
		name = remark
	}
	if name == "" {
		name = fmt.Sprintf("%s:%d", host, port)
	}

	cfg := NodeConfig{
		Password:                password,
		Network:                 network,
		TLS:                     true,
		SNI:                     firstNonEmpty(sni, host),
		ALPN:                    alpn,
		Insecure:                insecure,
		Obfs:                    obfs,
		ObfsPassword:            obfsPassword,
		UpMbps:                  upMbps,
		DownMbps:                downMbps,
		ServerPorts:             ranges,
		HopInterval:             hopInterval,
		HopIntervalMax:          hopIntervalMax,
		BBRProfile:              bbrProfile,
		IdleTimeout:             idleTimeout,
		KeepAlivePeriod:         keepAlivePeriod,
		StreamReceiveWindow:     streamReceiveWindow,
		ConnectionReceiveWindow: connectionReceiveWindow,
		MaxConcurrentStreams:    maxConcurrentStreams,
		InitialPacketSize:       initialPacketSize,
		DisablePathMTUDiscovery: disablePathMTUDiscovery,
		RawURI:                  raw,
	}
	return buildProfile("hy2", name, host, port, cfg)
}
