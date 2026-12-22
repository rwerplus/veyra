package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"veyra/internal/core/singbox"
)

type Client struct {
	base, secret string
	http         *http.Client
	valid        bool
}

func NewClient(port int, secret string) *Client {
	return &Client{base: "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), secret: secret, valid: port > 0 && port <= 65535 && secret != "",
		http: &http.Client{
			Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext},
			Timeout:       4 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}
func (c *Client) request(ctx context.Context, method, path string, body, output any) error {
	return c.requestStatus(ctx, method, path, body, output, 0)
}
func (c *Client) requestStatus(ctx context.Context, method, path string, body, output any, expectedStatus int) error {
	if c == nil || !c.valid {
		return errors.New("Mihomo 控制接口参数无效")
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return errors.New("Mihomo 控制请求编码失败")
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return errors.New("Mihomo 控制请求无效")
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("Mihomo 控制接口不可达")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Mihomo 控制接口返回 HTTP %d", resp.StatusCode)
	}
	if expectedStatus != 0 && resp.StatusCode != expectedStatus {
		return fmt.Errorf("Mihomo 控制接口未确认操作（HTTP %d）", resp.StatusCode)
	}
	if output == nil {
		return nil
	}
	const maxResponse = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, output) != nil {
		return errors.New("Mihomo 控制接口返回无效数据")
	}
	return nil
}

func (c *Client) Ready(ctx context.Context) error {
	var version struct {
		Version string `json:"version"`
		Meta    bool   `json:"meta"`
	}
	if err := c.request(ctx, http.MethodGet, "/version", nil, &version); err != nil {
		return err
	}
	if version.Version == "" {
		return errors.New("控制端未返回有效核心版本")
	}
	return nil
}

type nativeConnection struct {
	ID       string `json:"id"`
	Metadata *struct {
		Network         string `json:"network"`
		Type            string `json:"type"`
		Inbound         string `json:"inboundName"`
		Host            string `json:"host"`
		SniffHost       string `json:"sniffHost"`
		DestinationIP   string `json:"destinationIP"`
		DestinationPort string `json:"destinationPort"`
		ProcessName     string `json:"process"`
		ProcessPath     string `json:"processPath"`
	} `json:"metadata"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	Start       time.Time `json:"start"`
	Chains      []string  `json:"chains"`
	Rule        string    `json:"rule"`
	RulePayload string    `json:"rulePayload"`
}
type nativeSnapshot struct {
	Upload         *int64             `json:"uploadTotal"`
	Download       *int64             `json:"downloadTotal"`
	ConnectionsRaw json.RawMessage    `json:"connections"`
	Connections    []nativeConnection `json:"-"`
}

func (c *Client) snapshot(ctx context.Context) (nativeSnapshot, error) {
	var v nativeSnapshot
	err := c.request(ctx, http.MethodGet, "/connections", nil, &v)
	if err == nil && (v.Upload == nil || v.Download == nil || *v.Upload < 0 || *v.Download < 0) {
		err = errors.New("Mihomo 流量统计字段缺失或无效")
	}
	if err == nil && (len(v.ConnectionsRaw) == 0 || json.Unmarshal(v.ConnectionsRaw, &v.Connections) != nil) {
		err = errors.New("Mihomo 连接统计字段缺失或无效")
	}
	return v, err
}
func (c *Client) Stats(ctx context.Context) (up, down, active int64, err error) {
	s, err := c.snapshot(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	return *s.Upload, *s.Download, int64(len(s.Connections)), nil
}
func (c *Client) Connections(ctx context.Context) ([]singbox.ActiveConnection, error) {
	s, err := c.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]singbox.ActiveConnection, 0, len(s.Connections))
	for _, r := range s.Connections {
		if r.ID == "" || r.Metadata == nil || r.Upload < 0 || r.Download < 0 || r.Start.IsZero() {
			return nil, errors.New("Mihomo 连接元数据不完整")
		}
		m := r.Metadata
		domain := m.Host
		if m.SniffHost != "" {
			domain = m.SniffHost
		}
		if ip, err := netip.ParseAddr(domain); err == nil && ip.IsValid() {
			domain = ""
		}
		destinationIP := ""
		if ip, err := netip.ParseAddr(m.DestinationIP); err == nil && ip.IsValid() {
			destinationIP = ip.Unmap().String()
		}
		host := domain
		if host == "" {
			host = destinationIP
		}
		if host != "" && m.DestinationPort != "" {
			host = net.JoinHostPort(host, m.DestinationPort)
		}
		inbound := m.Inbound
		if inbound == "" {
			inbound = m.Type
		}
		chain := make([]string, 0, len(r.Chains))
		for i := len(r.Chains) - 1; i >= 0; i-- {
			chain = append(chain, r.Chains[i])
		}
		rule := strings.TrimSpace(r.Rule + " " + r.RulePayload)
		out = append(out, singbox.ActiveConnection{ID: r.ID, Network: strings.ToUpper(m.Network), Host: host, Domain: domain, DestinationIP: destinationIP, ProcessName: m.ProcessName, ProcessPath: m.ProcessPath, Inbound: inbound, Outbound: strings.Join(chain, " → "), Rule: rule, UploadBytes: r.Upload, DownloadBytes: r.Download, StartedAt: r.Start.Unix()})
	}
	return out, nil
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (c *Client) CloseConnection(ctx context.Context, id string) error {
	if !uuid.MatchString(id) {
		return errors.New("Mihomo 连接 ID 无效")
	}
	// Native DELETE is idempotent: even a stale ID yields 204. Check readback.
	if err := c.request(ctx, http.MethodDelete, "/connections/"+id, nil, nil); err != nil {
		return err
	}
	s, err := c.snapshot(ctx)
	if err != nil {
		return err
	}
	for _, r := range s.Connections {
		if r.ID == id {
			return errors.New("Mihomo 连接尚未关闭")
		}
	}
	return nil
}
func (c *Client) CurrentMode(ctx context.Context) (string, error) {
	var cfg struct {
		Mode string `json:"mode"`
	}
	if err := c.request(ctx, http.MethodGet, "/configs", nil, &cfg); err != nil {
		return "", err
	}
	mode := strings.ToLower(cfg.Mode)
	if !validMode(mode) {
		return "", errors.New("Mihomo 当前模式无法识别")
	}
	return mode, nil
}
func (c *Client) Mode(ctx context.Context, mode string) error {
	if !validMode(mode) {
		return errors.New("Mihomo 仅支持 rule/global/direct 模式")
	}
	if err := c.request(ctx, http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil); err != nil {
		return err
	}
	actual, err := c.CurrentMode(ctx)
	if err != nil {
		return err
	}
	if actual != mode {
		return errors.New("Mihomo 模式切换未生效")
	}
	return nil
}

// NativeRule is read-only metadata returned by Mihomo's authenticated /rules
// endpoint. This API is NOT the external sing-box compatibility API.
type NativeRule struct {
	Index   *int   `json:"index"`
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Proxy   string `json:"proxy"`
	Extra   *struct {
		Disabled *bool  `json:"disabled"`
		HitCount uint64 `json:"hitCount"`
	} `json:"extra"`
}

func (c *Client) NativeRules(ctx context.Context) ([]NativeRule, error) {
	var result struct {
		Rules *[]NativeRule `json:"rules"`
	}
	if err := c.request(ctx, http.MethodGet, "/rules", nil, &result); err != nil {
		return nil, err
	}
	if result.Rules == nil {
		return nil, errors.New("Mihomo 未返回实际路由规则")
	}
	for i, r := range *result.Rules {
		if r.Index == nil || *r.Index != i || r.Type == "" || r.Proxy == "" || r.Extra == nil || r.Extra.Disabled == nil {
			return nil, errors.New("Mihomo 路由规则读回不完整")
		}
	}
	return *result.Rules, nil
}

type nativeListenerReadback struct {
	MixedPort   *int   `json:"mixed-port"`
	Port        *int   `json:"port"`
	SocksPort   *int   `json:"socks-port"`
	RedirPort   *int   `json:"redir-port"`
	TProxyPort  *int   `json:"tproxy-port"`
	Mode        string `json:"mode"`
	AllowLAN    *bool  `json:"allow-lan"`
	BindAddress string `json:"bind-address"`
	Tun         *struct {
		Enable *bool `json:"enable"`
	} `json:"tun"`
}

func normalizeRuleType(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(s, "-", ""), "_", ""))
	if s == "IPCIDR6" {
		return "IPCIDR"
	}
	return s
}
func equalRulePayload(typ, a, b string) bool {
	if normalizeRuleType(typ) == "IPCIDR" || normalizeRuleType(typ) == "SRCIPCIDR" {
		ap, ae := netip.ParsePrefix(a)
		bp, be := netip.ParsePrefix(b)
		return ae == nil && be == nil && ap.Masked() == bp.Masked()
	}
	if normalizeRuleType(typ) == "DOMAIN" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// CheckMihomoReadback requires the actual managed listeners, mode, rule count
// and active state. Exact connection-assignment rules and MATCH are compared
// in order against native type/payload/target (including reassignments). Other
// native rule grammars are left to the pinned native parser; we never
// reinterpret or rewrite them. Call only for the trusted staged Mihomo
// session, not for another core's Clash-compatibility endpoint.
func (c *Client) CheckMihomoReadback(ctx context.Context, raw []byte, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("Mihomo 本地监听端口无效")
	}
	_, root, err := ruleDocument(raw)
	if err != nil {
		return err
	}
	expectedMode := "rule"
	if mode := field(root, "mode"); mode != nil {
		expectedMode = mode.Value
	}
	var actual nativeListenerReadback
	if err = c.request(ctx, http.MethodGet, "/configs", nil, &actual); err != nil {
		return err
	}
	if actual.MixedPort == nil || *actual.MixedPort != port || actual.Port == nil || *actual.Port != 0 ||
		actual.SocksPort == nil || *actual.SocksPort != 0 || actual.RedirPort == nil || *actual.RedirPort != 0 ||
		actual.TProxyPort == nil || *actual.TProxyPort != 0 || actual.AllowLAN == nil || *actual.AllowLAN ||
		actual.BindAddress != "127.0.0.1" || actual.Tun == nil || actual.Tun.Enable == nil || *actual.Tun.Enable ||
		strings.ToLower(actual.Mode) != expectedMode {
		return errors.New("Mihomo 尚未确认预期本地监听和模式")
	}
	rules, err := c.NativeRules(ctx)
	if err != nil {
		return err
	}
	expected := []string{}
	if seq := field(root, "rules"); seq != nil {
		for _, r := range seq.Content {
			expected = append(expected, r.Value)
		}
	}
	if len(rules) != len(expected) {
		return errors.New("Mihomo 尚未确认预期规则数量")
	}
	for i, r := range rules {
		if *r.Extra.Disabled {
			return errors.New("Mihomo 存在未启用的当前配置规则")
		}
		parts := strings.Split(expected[i], ",")
		for j := range parts {
			parts[j] = strings.TrimSpace(parts[j])
		}
		kind := normalizeRuleType(parts[0])
		if kind == "MATCH" && len(parts) == 2 {
			if normalizeRuleType(r.Type) != kind || r.Payload != "" || r.Proxy != parts[1] {
				return errors.New("Mihomo 尚未确认预期兜底规则")
			}
			continue
		}
		if (kind == "IPCIDR" || kind == "DOMAIN" || kind == "PROCESSPATH" || kind == "PROCESSNAME") && len(parts) >= 3 {
			expectedType := kind
			if kind == "IPCIDR" {
				for _, parameter := range parts[3:] {
					if strings.EqualFold(parameter, "src") {
						expectedType = "SRCIPCIDR"
						break
					}
				}
			}
			if normalizeRuleType(r.Type) != expectedType || !equalRulePayload(expectedType, r.Payload, parts[1]) || r.Proxy != parts[2] {
				return errors.New("Mihomo 尚未确认预期精确分流规则")
			}
		}
	}
	return nil
}

// MihomoStartupBarrier serializes a single same-config reload through the
// native executor. Call ONLY after CheckMihomoReadback has verified the
// supervisor's private staged listener is bound, guaranteeing initial
// ApplyConfig has entered the executor mutex. The native synchronous PUT
// with force=false and an empty object reads only its own -f config file,
// waits for initial ApplyConfig and completes OnRunning before returning 204.
// It does not accept a path or payload from the caller, rebuild controllers,
// rebind the managed listener, or send proxy traffic. Never retry this call
// blindly after a response failure; the supervisor should stop/rollback.
func (c *Client) MihomoStartupBarrier(ctx context.Context) error {
	if c == nil || !c.valid {
		return errors.New("Mihomo 控制接口参数无效")
	}
	bounded, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// Ordinary statistical requests have a 4s timeout. Initial native GC and
	// provider initialization can take longer; the supervisor deadline still
	// bounds this single synchronization request.
	h := *c.http
	h.Timeout = 0
	barrier := *c
	barrier.http = &h
	return barrier.requestStatus(bounded, http.MethodPut, "/configs?force=false", struct{}{}, nil, http.StatusNoContent)
}
