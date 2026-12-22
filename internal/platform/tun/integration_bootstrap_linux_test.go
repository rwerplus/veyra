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
	"testing"
	"time"

	"veyra/internal/core/singbox"
	coretun "veyra/internal/core/tun"
)

// This complements the IP-node integration case. A hostname proxy can only
// be reached if its explicit encrypted direct bootstrap is functional. The
// fixture refuses any other direct DNS question. The caller inspects physical
// packets and both fixture counters after this process restores its routes.
func TestIsolatedTUNHostnameBootstrap(t *testing.T) {
	if os.Getenv("RUN_ISOLATED_TUN_TEST") != "1" {
		t.Skip("requires explicitly provisioned isolated network namespace")
	}
	self, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	initNS, err := os.Readlink("/proc/1/ns/net")
	if err != nil || self == initNS {
		t.Fatal("refusing to modify host networking; distinct network namespace required")
	}
	if os.Getenv("TUN_FIXTURE_PROXY_IP") != "192.0.2.10" || os.Getenv("TUN_FIXTURE_DOH_IP") != "192.0.2.11" ||
		os.Getenv("TUN_FIXTURE_DOH_NAME") != "resolver.test" || os.Getenv("TUN_FIXTURE_TARGET_IP") != "192.0.2.12" {
		t.Fatal("hostname TUN test requires closed fixture addresses")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts := coretun.DefaultOptions()
	opts.DNS = coretun.Resolver{IP: "192.0.2.11", ServerName: "resolver.test", Path: "/dns-query"}
	opts.Bootstrap = opts.DNS
	baseline, err := Capture(ctx, opts.Spec, netip.MustParseAddr("192.0.2.11"), netip.MustParseAddr("192.0.2.12"))
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"log":       map[string]any{"level": "warn"},
		"inbounds":  []any{map[string]any{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 42080}},
		"outbounds": []any{map[string]any{"type": "socks", "tag": "proxy", "server": "node.fixture.test", "server_port": 41080}, map[string]any{"type": "direct", "tag": "direct"}},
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
	conn, err := net.DialTimeout("tcp", "192.0.2.12:41081", 3*time.Second)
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
		t.Fatalf("hostname TUN TCP did not traverse bootstrapped proxy: %q %v", reply, err)
	}
	query := []byte{0x54, 0x57, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 5, 'p', 'r', 'o', 'b', 'e', 4, 't', 'e', 's', 't', 0, 0, 1, 0, 1}
	dns, err := net.DialTimeout("udp", "192.0.2.11:53", 3*time.Second)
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
	if err != nil || n < 16 || binary.BigEndian.Uint16(packet[:2]) != 0x5457 || packet[2]&0x80 == 0 || binary.BigEndian.Uint16(packet[6:8]) == 0 {
		t.Fatalf("hostname TUN DNS hijack/DoH returned no verified answer: %v", err)
	}
	if packet[n-4] != 192 || packet[n-3] != 0 || packet[n-2] != 2 || packet[n-1] != 123 {
		t.Fatal("regular DNS did not return encrypted fixture answer")
	}
}
