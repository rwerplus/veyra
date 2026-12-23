package singbox

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	M "github.com/sagernet/sing/common/metadata"

	"veyra/internal/core/builder"
	"veyra/internal/storage"
)

const QUICProbeURL = "https://www.gstatic.com/generate_204"

// ProbeQUIC checks a specific profile through its actual protocol and a fixed
// HTTPS 204 endpoint, rather than TCP-dialing the server's UDP port. No local
// listener, OS proxy, or active core state is changed. Runs only on explicit
// user latency test. TLS verification remains enabled on both hops.
func ProbeQUIC(ctx context.Context, profile *storage.Profile) (int, error) {
	settings := storage.DefaultSettings()
	raw, err := builder.Build(builder.BuildInput{Profile: profile, Settings: settings})
	if err != nil {
		return 0, err
	}
	return probeConfig(ctx, raw, QUICProbeURL)
}

func ProbeProfile(ctx context.Context, profile *storage.Profile, endpoint string, timeout time.Duration) (int, error) {
	if !storage.ValidTestURL(endpoint) {
		return 0, errors.New("测试目标必须是有效 HTTPS URL")
	}
	settings := storage.DefaultSettings()
	raw, err := builder.Build(builder.BuildInput{Profile: profile, Settings: settings})
	if err != nil {
		return 0, err
	}
	return probeConfigTimeout(ctx, raw, endpoint, timeout)
}
func probeConfig(ctx context.Context, raw []byte, endpoint string) (int, error) {
	return probeConfigTimeout(ctx, raw, endpoint, 7*time.Second)
}
func probeConfigTimeout(ctx context.Context, raw []byte, endpoint string, timeout time.Duration) (int, error) {
	// The configured transfer deadline begins after initialization; allow
	// bounded setup time rather than consuming all of the network budget
	// while creating many temporary core instances.
	ctx, cancel := context.WithTimeout(include.Context(ctx), timeout+5*time.Second)
	defer cancel()
	opts, err := builder.ParseAndValidate(ctx, raw)
	if err != nil {
		return 0, err
	}
	opts.Inbounds = nil
	instance, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		return 0, err
	}
	defer instance.Close()
	if err = instance.Start(); err != nil {
		return 0, err
	}
	outbound, ok := instance.Outbound().Outbound("proxy")
	if !ok {
		return 0, errors.New("missing proxy outbound")
	}
	tr := &http.Transport{DisableKeepAlives: true, TLSHandshakeTimeout: 5 * time.Second, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return outbound.DialContext(ctx, network, M.ParseSocksaddr(addr))
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return 0, errors.New("proxy probe unexpected HTTP status")
	}
	elapsed := int(time.Since(start).Milliseconds())
	if elapsed < 1 {
		elapsed = 1
	}
	return elapsed, nil
}
