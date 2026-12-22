package parser

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"vthrone/internal/storage"
)

// ParseBatch parses a multi-line text block (or base64-encoded subscription payload)
// containing proxy share URIs. It returns all successfully parsed profiles along with
// any per-line parse errors.
func ParseBatch(input string) ([]*storage.Profile, []error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, nil
	}

	// If the whole payload doesn't contain "://", try decoding it as a base64 subscription blob.
	if !strings.Contains(trimmed, "://") {
		if decoded, err := decodeBase64Flexible(trimmed); err == nil && strings.Contains(decoded, "://") {
			trimmed = decoded
		}
	}

	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	var (
		profiles []*storage.Profile
		errs     []error
	)
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p, err := ParseLink(line)
		if err != nil {
			errs = append(errs, fmt.Errorf("line %d: %w", i+1, err))
			continue
		}
		profiles = append(profiles, p)
	}
	return profiles, errs
}

// ParseLink parses a single proxy share URI into a storage.Profile.
// Supported schemes: vless://, vmess://, ss://, trojan://, hy2://, hysteria2://, tuic://, socks://, socks5://, http://, https://
func ParseLink(raw string) (*storage.Profile, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty link")
	}
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return nil, fmt.Errorf("missing scheme in link")
	}
	scheme := strings.ToLower(raw[:idx])
	switch scheme {
	case "vless":
		return parseVLESS(raw)
	case "vmess":
		return parseVMess(raw)
	case "ss":
		return parseShadowsocks(raw)
	case "trojan":
		return parseTrojan(raw)
	case "hy2", "hysteria2":
		return parseHysteria2(raw)
	case "tuic":
		return parseTUIC(raw)
	case "socks", "socks5", "socks4":
		return parseSOCKS(raw)
	case "http", "https":
		return parseHTTP(raw, scheme == "https")
	default:
		return nil, fmt.Errorf("unsupported scheme %q", scheme)
	}
}

func parseVLESS(raw string) (*storage.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("vless url: %w", err)
	}
	host, port, err := extractHostPort(u, 443)
	if err != nil {
		return nil, fmt.Errorf("vless host: %w", err)
	}
	uuid := ""
	if u.User != nil {
		uuid = u.User.Username()
	}
	if uuid == "" {
		return nil, errors.New("vless: missing uuid")
	}
	q := u.Query()
	sec := strings.ToLower(q.Get("security"))
	cfg := NodeConfig{
		UUID:           uuid,
		Flow:           q.Get("flow"),
		Network:        defaultStr(strings.ToLower(q.Get("type")), "tcp"),
		Path:           q.Get("path"),
		Host:           q.Get("host"),
		ServiceName:    q.Get("serviceName"),
		TLS:            sec == "tls" || sec == "reality",
		Reality:        sec == "reality",
		SNI:            firstNonEmpty(q.Get("sni"), q.Get("servername"), host),
		Fingerprint:    q.Get("fp"),
		ALPN:           splitCSV(q.Get("alpn")),
		Insecure:       parseTruthy(q.Get("allowInsecure")) || parseTruthy(q.Get("insecure")),
		RealityPubKey:  q.Get("pbk"),
		RealityShortID: q.Get("sid"),
		RawURI:         raw,
	}
	return buildProfile("vless", decodeFragment(u.Fragment, host, port), host, port, cfg)
}

type vmessJSONPayload struct {
	V    any    `json:"v"`
	PS   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	ALPN string `json:"alpn"`
	FP   string `json:"fp"`
}

func parseVMess(raw string) (*storage.Profile, error) {
	body := strings.TrimPrefix(raw, "vmess://")
	body = strings.TrimPrefix(body, "VMESS://")
	decoded, err := decodeBase64Flexible(strings.TrimSpace(body))
	if err != nil {
		return nil, fmt.Errorf("vmess base64: %w", err)
	}
	var payload vmessJSONPayload
	if err := json.Unmarshal([]byte(decoded), &payload); err != nil {
		return nil, fmt.Errorf("vmess json: %w", err)
	}
	if payload.Add == "" || payload.ID == "" {
		return nil, errors.New("vmess: missing server or uuid")
	}
	port := anyToInt(payload.Port, 443)
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("vmess: invalid port %d", port)
	}
	tlsEnabled := strings.EqualFold(payload.TLS, "tls") || payload.TLS == "1"
	cfg := NodeConfig{
		UUID:        payload.ID,
		AlterID:     anyToInt(payload.Aid, 0),
		Security:    defaultStr(payload.Scy, "auto"),
		Network:     defaultStr(strings.ToLower(payload.Net), "tcp"),
		Host:        payload.Host,
		Path:        payload.Path,
		ServiceName: payload.Path,
		TLS:         tlsEnabled,
		SNI:         firstNonEmpty(payload.SNI, payload.Host, payload.Add),
		ALPN:        splitCSV(payload.ALPN),
		Fingerprint: payload.FP,
		RawURI:      raw,
	}
	name := strings.TrimSpace(payload.PS)
	if name == "" {
		name = fmt.Sprintf("%s:%d", payload.Add, port)
	}
	return buildProfile("vmess", name, payload.Add, port, cfg)
}

func parseShadowsocks(raw string) (*storage.Profile, error) {
	rest := raw[strings.Index(raw, "://")+3:]
	var name string
	if hash := strings.Index(rest, "#"); hash >= 0 {
		name = decodeFragment(rest[hash+1:], "", 0)
		rest = rest[:hash]
	}
	// Drop query params for MVP (plugin opts optional)
	if qIdx := strings.Index(rest, "?"); qIdx >= 0 {
		rest = rest[:qIdx]
	}

	var method, password, host string
	var port int

	if atIdx := strings.LastIndex(rest, "@"); atIdx >= 0 {
		// SIP002: base64(method:password)@host:port OR method:password@host:port
		userPart := rest[:atIdx]
		addrPart := rest[atIdx+1:]
		if !strings.Contains(userPart, ":") {
			dec, err := decodeBase64Flexible(userPart)
			if err != nil {
				return nil, fmt.Errorf("ss userinfo base64: %w", err)
			}
			userPart = dec
		}
		colon := strings.Index(userPart, ":")
		if colon <= 0 {
			return nil, errors.New("ss: invalid method:password")
		}
		method = userPart[:colon]
		password = userPart[colon+1:]
		var err error
		host, port, err = splitHostPortNum(addrPart)
		if err != nil {
			return nil, fmt.Errorf("ss address: %w", err)
		}
	} else {
		// Legacy: ss://base64(method:password@host:port)
		dec, err := decodeBase64Flexible(rest)
		if err != nil {
			return nil, fmt.Errorf("ss legacy base64: %w", err)
		}
		at := strings.LastIndex(dec, "@")
		if at <= 0 {
			return nil, errors.New("ss legacy: missing @")
		}
		userPart := dec[:at]
		addrPart := dec[at+1:]
		colon := strings.Index(userPart, ":")
		if colon <= 0 {
			return nil, errors.New("ss legacy: invalid method:password")
		}
		method = userPart[:colon]
		password = userPart[colon+1:]
		host, port, err = splitHostPortNum(addrPart)
		if err != nil {
			return nil, fmt.Errorf("ss legacy address: %w", err)
		}
	}

	if name == "" {
		name = fmt.Sprintf("%s:%d", host, port)
	}
	cfg := NodeConfig{
		Method:   method,
		Password: password,
		RawURI:   raw,
	}
	return buildProfile("ss", name, host, port, cfg)
}

func parseTrojan(raw string) (*storage.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("trojan url: %w", err)
	}
	host, port, err := extractHostPort(u, 443)
	if err != nil {
		return nil, fmt.Errorf("trojan host: %w", err)
	}
	password := ""
	if u.User != nil {
		password = u.User.Username()
	}
	if password == "" {
		return nil, errors.New("trojan: missing password")
	}
	q := u.Query()
	cfg := NodeConfig{
		Password:    password,
		Network:     defaultStr(strings.ToLower(q.Get("type")), "tcp"),
		Path:        q.Get("path"),
		Host:        q.Get("host"),
		ServiceName: q.Get("serviceName"),
		TLS:         true,
		SNI:         firstNonEmpty(q.Get("sni"), q.Get("peer"), host),
		ALPN:        splitCSV(q.Get("alpn")),
		Fingerprint: q.Get("fp"),
		Insecure:    parseTruthy(q.Get("allowInsecure")) || parseTruthy(q.Get("insecure")),
		RawURI:      raw,
	}
	return buildProfile("trojan", decodeFragment(u.Fragment, host, port), host, port, cfg)
}

func parseHysteria2(raw string) (*storage.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("hy2 url: %w", err)
	}
	host, port, err := extractHostPort(u, 443)
	if err != nil {
		return nil, fmt.Errorf("hy2 host: %w", err)
	}
	password := ""
	if u.User != nil {
		password = u.User.Username()
		if p, ok := u.User.Password(); ok && p != "" {
			password = password + ":" + p
		}
	}
	if password == "" {
		return nil, errors.New("hy2: missing password")
	}
	q := u.Query()
	upMbps, _ := strconv.Atoi(strings.TrimSuffix(strings.ToLower(q.Get("up")), "mbps"))
	downMbps, _ := strconv.Atoi(strings.TrimSuffix(strings.ToLower(q.Get("down")), "mbps"))
	cfg := NodeConfig{
		Password:     password,
		TLS:          true,
		SNI:          firstNonEmpty(q.Get("sni"), host),
		ALPN:         splitCSV(q.Get("alpn")),
		Insecure:     parseTruthy(q.Get("insecure")) || parseTruthy(q.Get("allowInsecure")),
		Obfs:         q.Get("obfs"),
		ObfsPassword: q.Get("obfs-password"),
		UpMbps:       upMbps,
		DownMbps:     downMbps,
		RawURI:       raw,
	}
	return buildProfile("hy2", decodeFragment(u.Fragment, host, port), host, port, cfg)
}

func parseTUIC(raw string) (*storage.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("tuic url: %w", err)
	}
	host, port, err := extractHostPort(u, 443)
	if err != nil {
		return nil, fmt.Errorf("tuic host: %w", err)
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, errors.New("tuic: missing uuid")
	}
	uuid := u.User.Username()
	password, _ := u.User.Password()
	q := u.Query()
	cfg := NodeConfig{
		UUID:              uuid,
		Password:          password,
		TLS:               true,
		SNI:               firstNonEmpty(q.Get("sni"), host),
		ALPN:              splitCSV(q.Get("alpn")),
		Insecure:          parseTruthy(q.Get("allow_insecure")) || parseTruthy(q.Get("insecure")),
		CongestionControl: defaultStr(q.Get("congestion_control"), "bbr"),
		UDPRelayMode:      defaultStr(q.Get("udp_relay_mode"), "native"),
		ZeroRTT:           parseTruthy(q.Get("reduce_rtt")),
		RawURI:            raw,
	}
	return buildProfile("tuic", decodeFragment(u.Fragment, host, port), host, port, cfg)
}

func parseSOCKS(raw string) (*storage.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("socks url: %w", err)
	}
	host, port, err := extractHostPort(u, 1080)
	if err != nil {
		return nil, fmt.Errorf("socks host: %w", err)
	}
	var username, password string
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	cfg := NodeConfig{
		Username: username,
		Password: password,
		RawURI:   raw,
	}
	return buildProfile("socks", decodeFragment(u.Fragment, host, port), host, port, cfg)
}

func parseHTTP(raw string, tlsEnabled bool) (*storage.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("http url: %w", err)
	}
	defaultPort := 80
	if tlsEnabled {
		defaultPort = 443
	}
	host, port, err := extractHostPort(u, defaultPort)
	if err != nil {
		return nil, fmt.Errorf("http host: %w", err)
	}
	var username, password string
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	cfg := NodeConfig{
		Username: username,
		Password: password,
		TLS:      tlsEnabled,
		SNI:      host,
		RawURI:   raw,
	}
	return buildProfile("http", decodeFragment(u.Fragment, host, port), host, port, cfg)
}

func buildProfile(protocol, name, host string, port int, cfg NodeConfig) (*storage.Profile, error) {
	rawJSON, err := cfg.Marshal()
	if err != nil {
		return nil, err
	}
	return &storage.Profile{
		Name:        name,
		Protocol:    protocol,
		CoreType:    "singbox",
		Address:     host,
		Port:        port,
		ConfigJSON:  rawJSON,
		LatencyMs:   -1,
		CountryCode: inferCountryCode(name),
	}, nil
}

func extractHostPort(u *url.URL, defaultPort int) (string, int, error) {
	host := u.Hostname()
	if host == "" {
		return "", 0, errors.New("empty hostname")
	}
	if pStr := u.Port(); pStr != "" {
		p, err := strconv.Atoi(pStr)
		if err != nil || p <= 0 || p > 65535 {
			return "", 0, fmt.Errorf("invalid port %q", pStr)
		}
		return host, p, nil
	}
	return host, defaultPort, nil
}

func splitHostPortNum(addr string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p <= 0 || p > 65535 {
		return "", 0, fmt.Errorf("invalid port %q", portStr)
	}
	return host, p, nil
}

func decodeBase64Flexible(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, " ", "")
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(s); err == nil {
			return string(b), nil
		}
	}
	return "", errors.New("invalid base64 payload")
}

func decodeFragment(frag, host string, port int) string {
	if frag != "" {
		if unescaped, err := url.QueryUnescape(frag); err == nil && strings.TrimSpace(unescaped) != "" {
			return strings.TrimSpace(unescaped)
		}
		if strings.TrimSpace(frag) != "" {
			return strings.TrimSpace(frag)
		}
	}
	if host != "" {
		return fmt.Sprintf("%s:%d", host, port)
	}
	return ""
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	var out []string
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func parseTruthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func anyToInt(v any, fallback int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n
		}
	}
	return fallback
}

func inferCountryCode(name string) string {
	upper := strings.ToUpper(name)
	codes := []struct {
		code string
		keys []string
	}{
		{"HK", []string{"HK", "HONG KONG", "香港"}},
		{"JP", []string{"JP", "JAPAN", "TOKYO", "OSAKA", "日本", "东京"}},
		{"SG", []string{"SG", "SINGAPORE", "新加坡", "狮城"}},
		{"TW", []string{"TW", "TAIWAN", "TAIPEI", "台湾", "台北"}},
		{"US", []string{"US", "USA", "UNITED STATES", "LOS ANGELES", "SAN JOSE", "美国"}},
		{"GB", []string{"GB", "UK", "LONDON", "英国"}},
		{"DE", []string{"DE", "GERMANY", "FRANKFURT", "德国"}},
		{"KR", []string{"KR", "KOREA", "SEOUL", "韩国"}},
		{"NL", []string{"NL", "NETHERLANDS", "AMSTERDAM", "荷兰"}},
	}
	for _, entry := range codes {
		for _, k := range entry.keys {
			if strings.Contains(upper, k) {
				return entry.code
			}
		}
	}
	return ""
}
