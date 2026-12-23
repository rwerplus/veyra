// Package connection handles the evidence for a running proxy connection.
// A local handshake, HTTPS through the configured mixed inbound, and operating
// system proxy/route ownership are intentionally different assertions.
package connection

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type Endpoint struct {
	Host string
	Port int
}

func (e Endpoint) Address() (string, error) {
	ip, err := netip.ParseAddr(e.Host)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" || e.Port < 1 || e.Port > 65535 {
		return "", errors.New("本地代理端点无效")
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(e.Port)), nil
}

// VerifyListener checks the protocol, not just an open TCP port. It sends no
// CONNECT request and never touches a remote destination or OS network settings.
func VerifyListener(ctx context.Context, ep Endpoint) error {
	addr, err := ep.Address()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return errors.New("本地代理监听不可达")
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		return errors.New("本地代理握手失败")
	}
	var reply [2]byte
	if _, err = io.ReadFull(c, reply[:]); err != nil || reply != [2]byte{5, 0} {
		return errors.New("本地端口未提供预期的 SOCKS5 协议")
	}
	return nil
}

// HTTPClient deliberately ignores HTTP_PROXY/HTTPS_PROXY/NO_PROXY (including a
// competing desktop proxy). HTTP CONNECT is what Windows system proxy uses.
// The fixed local endpoint cannot be bypassed on redirect or error.
func HTTPClient(ep Endpoint, timeout time.Duration, roots *x509.CertPool) (*http.Client, error) {
	address, err := ep.Address()
	if err != nil {
		return nil, err
	}
	proxy := &url.URL{Scheme: "http", Host: address}
	tr := &http.Transport{
		Proxy: http.ProxyURL(proxy),
		DialContext: (&net.Dialer{Timeout: timeout}).DialContext,
		DisableKeepAlives: true,
		TLSHandshakeTimeout: timeout,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
	}
	return &http.Client{
		Transport: tr,
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// ProbePath measures the effective running route, including its rules and DNS,
// by requesting a configured HTTPS 204 endpoint through the mixed listener.
// Do not report "selected outbound verified": rule-based routing may choose direct.
func ProbePath(ctx context.Context, ep Endpoint, target string, timeout time.Duration, roots *x509.CertPool) (int, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return 0, errors.New("检测地址必须是有效 HTTPS URL")
	}
	client, err := HTTPClient(ep, timeout, roots)
	if err != nil {
		return 0, err
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, errors.New("检测地址无效")
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		// Errors from TLS, URL, proxies may contain addresses or secrets.
		return 0, errors.New("经过本地代理的 HTTPS 请求失败，请检查节点、DNS 和路由")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return 0, errors.New("代理检测目标未返回预期 HTTP 204")
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

// Evidence belongs to a concrete runtime generation, not merely a profile ID.
// Replacing a core (including TUN and routing reloads) invalidates old evidence.
type Evidence struct {
	State string `json:"state"`
	CheckedAt int64 `json:"checked_at"`
	LatencyMS int `json:"latency_ms"`
	Detail string `json:"detail"`
}

type Manager struct {
	mu sync.RWMutex
	generation string
	result Evidence
}

func (m *Manager) Record(generation string, result Evidence) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generation, m.result = generation, result
}
func (m *Manager) Status(generation string) Evidence {
	if generation == "" {
		return Evidence{State: "stopped"}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.generation != generation || m.result.State == "" {
		return Evidence{State: "untested"}
	}
	return m.result
}
