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
