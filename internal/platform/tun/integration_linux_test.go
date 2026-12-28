//go:build linux && tun_integration

package tun

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/miekg/dns"

	"veyra/internal/core/singbox"
	coretun "veyra/internal/core/tun"
)

// Run ONLY in a disposable network namespace provisioned with a local,
// controlled SOCKS5 marker/DoH fixture (see QA.md). This test is excluded from
// ordinary CI and cannot run against a host namespace by accident.
func requireIsolatedNamespace(t *testing.T) {
	t.Helper()
	if os.Getenv("RUN_ISOLATED_TUN_TEST") != "1" {
		t.Skip("requires explicitly provisioned isolated network namespace")
	}
	self, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	init, err := os.Readlink("/proc/1/ns/net")
	if err != nil || self == init {
		t.Fatal("refusing to modify host networking; distinct network namespace required")
	}
}

func TestIsolatedTUNRealRouteAndDNS(t *testing.T) {
	requireIsolatedNamespace(t)
	proxy := os.Getenv("TUN_FIXTURE_PROXY_IP")
	resolver := os.Getenv("TUN_FIXTURE_DOH_IP")
	target := os.Getenv("TUN_FIXTURE_TARGET_IP")
	name := os.Getenv("TUN_FIXTURE_DOH_NAME")
	for _, v := range []string{proxy, resolver, target} {
		ip, err := netip.ParseAddr(v)
		if err != nil || !netip.MustParsePrefix("192.0.2.0/24").Contains(ip) {
			t.Fatal("fixture endpoints must be controlled RFC 5737 test addresses")
		}
	}
	if !regexp.MustCompile(`^[a-z0-9.-]+\.test$`).MatchString(name) {
		t.Fatal("fixture DoH name must be under .test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts := coretun.DefaultOptions()
	opts.DNS = coretun.Resolver{IP: resolver, ServerName: name, Path: "/dns-query"}
	opts.Bootstrap = opts.DNS
	baseline, err := Capture(ctx, opts.Spec, netip.MustParseAddr(resolver), netip.MustParseAddr(target))
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"log":       map[string]any{"level": "warn"},
		"inbounds":  []any{map[string]any{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 42080}},
		"outbounds": []any{map[string]any{"type": "socks", "tag": "proxy", "server": proxy, "server_port": 41080}, map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"rules": []any{map[string]any{"action": "sniff"}}, "final": "proxy"},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := coretun.Build(ctx, raw, opts)
	if err != nil {
		t.Fatal(err)
	}
	engine := singbox.NewEngine(func(_, message string) { t.Log(message) })
	defer func() {
		if err := engine.Stop(); err != nil {
			t.Errorf("close isolated runtime: %v", err)
		}
		rctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := baseline.WaitRestored(rctx); err != nil {
			t.Errorf("isolated route restoration: %v", err)
		}
	}()
	if err := engine.Start(context.Background(), prepared); err != nil {
		t.Fatal(err)
	}
	if err := baseline.WaitActive(ctx); err != nil {
		t.Fatal(err)
	}
	// A normal TCP socket, not a SOCKS client: only the TUN can reach the
	// proxy fixture's synthetic target and return this exact marker.
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(target, "41081"), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = conn.Write([]byte("tun-probe")); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	reply := make([]byte, len("tun-marker"))
	_, err = io.ReadFull(conn, reply)
	_ = conn.Close()
	if err != nil || string(reply) != "tun-marker" {
		t.Fatalf("TUN TCP did not traverse synthetic SOCKS outlet: %q %v", reply, err)
	}
	// Send real UDP DNS to a synthetic IP. The fixture exposes only DoH and
	// the SOCKS endpoint; a plaintext fallback must be impossible.
	query := []byte{0x54, 0x56, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 4, 'p', 'r', 'o', 'b', 'e', 4, 't', 'e', 's', 't', 0, 0, 1, 0, 1}
	// DNS label "probe" has five octets.
	query[12] = 5
	dns, err := net.DialTimeout("udp", net.JoinHostPort(resolver, "53"), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = dns.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = dns.Write(query); err != nil {
		_ = dns.Close()
		t.Fatal(err)
	}
	packet := make([]byte, 4096)
	n, err := dns.Read(packet)
	_ = dns.Close()
	if err != nil || n < 16 || binary.BigEndian.Uint16(packet[:2]) != 0x5456 || packet[2]&0x80 == 0 || binary.BigEndian.Uint16(packet[6:8]) == 0 {
		t.Fatalf("TUN DNS hijack/DoH returned no verified answer: %v", err)
	}
	// Fixture returns exactly 192.0.2.123 as its synthetic A record.
	if packet[n-4] != 192 || packet[n-3] != 0 || packet[n-2] != 2 || packet[n-1] != 123 {
		t.Fatal("DNS did not return controlled encrypted fixture marker")
	}
	// Exercise the actual TUN hijack path after the real-IP control, in
	// the same disposable namespace and under the same packet capture.
	t.Run("FakeIP", func(t *testing.T) {
		if err := engine.Stop(); err != nil {
			t.Fatal(err)
		}
		if err := baseline.WaitRestored(ctx); err != nil {
			t.Fatal(err)
		}
		opts.FakeIP = true
		fake, err := coretun.Build(ctx, raw, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Start(context.Background(), fake); err != nil {
			t.Fatal(err)
		}
		if err := baseline.WaitActive(ctx); err != nil {
			t.Fatal(err)
		}
		verifyDNS(t, resolver)
	})
}

func verifyDNS(t *testing.T, resolver string) {
	t.Helper()
	client := &dns.Client{Net: "udp", Timeout: 3 * time.Second}
	for _, tc := range []struct{ name, prefix string }{
		{"probe.test.", "198.18.0.0/16"},
		{"localhost.", "127.0.0.1/32"},
	} {
		msg := new(dns.Msg).SetQuestion(tc.name, dns.TypeA)
		response, _, err := client.Exchange(msg, net.JoinHostPort(resolver, "53"))
		if err != nil || response == nil || response.Rcode != dns.RcodeSuccess || len(response.Answer) != 1 {
			t.Fatalf("Fake-IP TUN query for %s failed: %v", tc.name, err)
		}
		a, ok := response.Answer[0].(*dns.A)
		if !ok || !netip.MustParsePrefix(tc.prefix).Contains(netip.MustParseAddr(a.A.String())) {
			t.Fatalf("unexpected Fake-IP TUN answer for %s", tc.name)
		}
	}
}
