//go:build linux && tun_integration

package tun

import (
	"context"
	"io"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"veyra/internal/core/singbox"
	coretun "veyra/internal/core/tun"
)

// Same closed SOCKS fixture, client namespace, route, MTU, payload and
// warmup. No speed threshold: runner load is not a correctness signal.
func TestIsolatedTUNStackPerformance(t *testing.T) {
	requireIsolatedNamespace(t)
	raw := []byte(`{
        "log":{"level":"warn"},
        "inbounds":[{"type":"mixed","tag":"mixed-in","listen":"127.0.0.1","listen_port":42080}],
        "outbounds":[{"type":"socks","tag":"proxy","server":"192.0.2.10","server_port":41080},{"type":"direct","tag":"direct"}],
        "route":{"rules":[{"action":"sniff"}],"final":"proxy"}
    }`)
	for _, stack := range []string{"system", "mixed", "gvisor"} {
		t.Run(stack, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			opts := coretun.DefaultOptions()
			opts.Stack = stack
			opts.FakeIP = true
			opts.DNS = coretun.Resolver{IP: "192.0.2.11", ServerName: "resolver.test", Path: "/dns-query"}
			opts.Bootstrap = opts.DNS
			baseline, err := Capture(ctx, opts.Spec, netip.MustParseAddr("192.0.2.12"))
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := coretun.Build(ctx, raw, opts)
			if err != nil {
				t.Fatal(err)
			}
			engine := singbox.NewEngine(nil)
			defer func() {
				if err := engine.Stop(); err != nil {
					t.Error(err)
				}
				verify, done := context.WithTimeout(context.Background(), 8*time.Second)
				defer done()
				if err := baseline.WaitRestored(verify); err != nil {
					t.Fatal(err)
				}
			}()
			if err := engine.Start(ctx, prepared); err != nil {
				t.Fatal(err)
			}
			if err := baseline.WaitActive(ctx); err != nil {
				t.Fatal(err)
			}
			verifyDNS(t, opts.DNS.IP)
			var first, transfer []float64
			buf := make([]byte, 1<<20)
			for i := 0; i <= 15; i++ {
				a, b := measureTransfer(t, ctx, buf)
				if i == 0 {
					continue
				}
				first = append(first, a)
				transfer = append(transfer, b)
			}
			slices.Sort(first)
			slices.Sort(transfer)
			t.Logf("TUN_PERF stack=%s mtu=%d n=%d ttfb_p50_ms=%.3f ttfb_p95_ms=%.3f effective_mib_s_median=%.2f", stack, opts.MTU, len(first), first[7], first[14], transfer[7])
		})
	}
}

func measureTransfer(t *testing.T, ctx context.Context, buf []byte) (float64, float64) {
	t.Helper()
	start := time.Now()
	c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp4", "192.0.2.12:41081")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(c, "tun-bench"); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadFull(c, buf[:1]); err != nil {
		t.Fatal(err)
	}
	first := time.Since(start)
	if _, err = io.ReadFull(c, buf[1:]); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	for i := 0; i < len(buf); i += 32768 {
		if buf[i] != 0x56 {
			t.Fatal("wrong benchmark payload")
		}
	}
	return float64(first) / float64(time.Millisecond), 1 / elapsed.Seconds()
}
