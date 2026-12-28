package reactshell

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
)

const (
	benchRounds = 5
	benchBytes  = 1 << 20
	benchOrigin = "https://speed.cloudflare.com"
)

type ClientMeasurement struct {
	Name    string  `json:"name"`
	Success int     `json:"success"`
	FirstMS float64 `json:"first_ms"`
	P95MS   float64 `json:"p95_ms"`
	Mbps    float64 `json:"mbps"`
}

type benchPeer struct {
	name           string
	client         *http.Client
	latency, speed []float64
}

// Only the two explicitly entered local HTTP/mixed ports are accepted.
// Never pass URLs, credentials, proxy configs or raw IPs over the UI bridge.
func benchmarkPeers(own connection.Endpoint, throne, verge int, roots *x509.CertPool) ([]benchPeer, error) {
	var peers []benchPeer
	used := map[int]bool{}
	for i, port := range []int{own.Port, throne, verge} {
		if i > 0 && port == 0 {
			continue
		}
		if used[port] || port < 1 || port > 65535 {
			return nil, errors.New("请填写不同的本机 HTTP 或混合代理端口")
		}
		used[port] = true
		ep := connection.Endpoint{Host: "127.0.0.1", Port: port}
		if i == 0 {
			ep = own
		}
		client, err := connection.HTTPClient(ep, 7*time.Second, roots)
		if err != nil {
			return nil, err
		}
		peers = append(peers, benchPeer{name: []string{"Velora", "Throne", "Clash Verge Rev"}[i], client: client})
	}
	if len(peers) < 2 {
		return nil, errors.New("请至少填写一个对比客户端端口")
	}
	return peers, nil
}

func validBenchSession(s *api.RuntimeStatus) bool {
	return s != nil && s.Running && !s.CoreExternal && s.ActiveProfileID > 0 && !s.TUNEnabled && (s.TUNState == "" || s.TUNState == "off")
}

// A benchmark never acquires the proxy mutation lock or alters a listener.
// Cancel and discard the results when the user changes their Velora session.
func (b *Bridge) CompareClients(throne, verge int) ([]ClientMeasurement, error) {
	b.benchMu.Lock()
	if b.benchCancel != nil {
		b.benchMu.Unlock()
		return nil, errors.New("客户端对比正在进行")
	}
	ctx, cancel := context.WithTimeout(b.ctx, 100*time.Second)
	b.benchCancel = cancel
	b.benchMu.Unlock()
	defer func() { cancel(); b.benchMu.Lock(); b.benchCancel = nil; b.benchMu.Unlock() }()
	before, err := b.client.GetStatus(ctx)
	if err != nil || !validBenchSession(before) {
		return nil, errors.New("请先关闭 TUN 并用内置内核连接节点")
	}
	settings, err := b.client.GetSettings(ctx)
	if err != nil {
		return nil, errors.New("无法读取本地代理端口")
	}
	peers, err := benchmarkPeers(connection.Endpoint{Host: settings.MixedListenAddr, Port: before.MixedPort}, throne, verge, nil)
	if err != nil {
		return nil, err
	}
	check := func() error {
		s, err := b.client.GetStatus(ctx)
		if err != nil || !validBenchSession(s) || s.ActiveProfileID != before.ActiveProfileID || s.StartedAt != before.StartedAt || s.ActiveRoutingID != before.ActiveRoutingID || s.MixedPort != before.MixedPort {
			return errors.New("连接或路由已变化，请重新测试")
		}
		return nil
	}
	rows, err := compare(ctx, peers, benchOrigin, check, func(percent int) { b.event("veyra:benchmark", percent) })
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, errors.New("已停止对比")
	}
	if ctx.Err() != nil {
		return nil, errors.New("对比超时，请检查各客户端的线路")
	}
	return rows, err
}

func (b *Bridge) CancelComparison() {
	b.benchMu.Lock()
	defer b.benchMu.Unlock()
	if b.benchCancel != nil {
		b.benchCancel()
	}
}

func benchRequest(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-store")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, errors.New("测试服务响应异常")
	}
	return resp, nil
}

type benchExit struct {
	ip   netip.Addr
	colo string
}

func traceExit(ctx context.Context, peer *benchPeer, origin string) (benchExit, error) {
	var exit benchExit
	resp, err := benchRequest(ctx, peer.client, origin+"/cdn-cgi/trace")
	if err != nil {
		return exit, err
	}
	defer resp.Body.Close()
	trace, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return exit, err
	}
	for _, line := range strings.Split(string(trace), "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "ip":
			exit.ip, _ = netip.ParseAddr(v)
		case "colo":
			exit.colo = v
		}
	}
	if !exit.ip.IsValid() || exit.colo == "" {
		return exit, errors.New("无法确认测试出口")
	}
	return exit, nil
}

func sample(ctx context.Context, peer *benchPeer, origin string, exit benchExit) error {
	start := time.Now()
	resp, err := benchRequest(ctx, peer.client, fmt.Sprintf("%s/__down?bytes=%d", origin, benchBytes))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if ray := resp.Header.Get("CF-Ray"); ray != "" && !strings.HasSuffix(ray, "-"+exit.colo) {
		return errors.New("测试机房已变化")
	}
	var first [1]byte
	if _, err = io.ReadFull(resp.Body, first[:]); err != nil {
		return err
	}
	ttfb := time.Since(start)
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, benchBytes))
	total := time.Since(start)
	if err != nil || n != benchBytes-1 || total <= 0 {
		return errors.New("下载样本不完整")
	}
	peer.latency = append(peer.latency, float64(ttfb)/float64(time.Millisecond))
	peer.speed = append(peer.speed, benchBytes*8/total.Seconds()/1e6)
	return nil
}

func percentile(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	slices.Sort(samples)
	return math.Round(samples[int(math.Ceil(float64(len(samples))*p))-1]*10) / 10
}

func compare(ctx context.Context, peers []benchPeer, origin string, check func() error, progress func(int)) ([]ClientMeasurement, error) {
	for _, peer := range peers {
		defer peer.client.CloseIdleConnections()
	}
	var expected benchExit
	done := 0
	tick := func() { done++; progress(done * 100 / ((benchRounds + 2) * len(peers))) }
	exits := func() error {
		for i := range peers {
			peer := &peers[i]
			exit, err := traceExit(ctx, peer, origin)
			if err != nil {
				return fmt.Errorf("%s 无法通过本机代理核对出口，请检查端口和连接", peer.name)
			}
			if expected.ip.IsValid() && expected != exit {
				return errors.New("出口 IP 或测试机房不同，无法公平对比。请确认各客户端使用同一节点和分流模式")
			}
			expected = exit
			tick()
		}
		return nil
	}
	if err := exits(); err != nil {
		return nil, err
	}
	for round := 0; round < benchRounds; round++ {
		if err := check(); err != nil {
			return nil, err
		}
		for i := range peers {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			// Rotate the first client to reduce time-order bias. A failed
			// request counts against the success ratio, never as zero latency.
			peer := &peers[(round+i)%len(peers)]
			_ = sample(ctx, peer, origin, expected)
			tick()
		}
	}
	if err := exits(); err != nil {
		return nil, err
	}
	if err := check(); err != nil {
		return nil, err
	}
	var rows []ClientMeasurement
	for _, peer := range peers {
		rows = append(rows, ClientMeasurement{Name: peer.name, Success: len(peer.speed), FirstMS: percentile(peer.latency, .5), P95MS: percentile(peer.latency, .95), Mbps: percentile(peer.speed, .5)})
	}
	return rows, nil
}
