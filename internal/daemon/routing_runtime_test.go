package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

// A small loopback-only upstream. It acknowledges SOCKS CONNECT but never
// performs DNS or connects anywhere else. Its distinct reply identifies the
// actual outbound that delivered the payload, not merely the selected config.
type markerListener struct {
	net.Listener
	accepted          atomic.Int64
	greeted           atomic.Int64
	connected         atomic.Int64
	payloadBytes      atomic.Int64
	replies           atomic.Int64
	payloadMismatches atomic.Int64
}

func markerEndpoint(t *testing.T, marker byte, socks bool) *markerListener {
	return markerEndpointWithPayload(t, marker, socks, markerPayload)
}

func markerEndpointWithPayload(t *testing.T, marker byte, socks bool, want string) *markerListener {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fixture := &markerListener{Listener: ln}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			fixture.accepted.Add(1)
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				if socks {
					h := make([]byte, 2)
					if _, err := io.ReadFull(c, h); err != nil || h[0] != 5 {
						return
					}
					if _, err := io.CopyN(io.Discard, c, int64(h[1])); err != nil {
						return
					}
					if _, err := c.Write([]byte{5, 0}); err != nil {
						return
					}
					fixture.greeted.Add(1)
					head := make([]byte, 4)
					if _, err := io.ReadFull(c, head); err != nil || head[0] != 5 || head[1] != 1 {
						return
					}
					n := 0
					switch head[3] {
					case 1:
						n = 4
					case 4:
						n = 16
					case 3:
						b := make([]byte, 1)
						if _, err := io.ReadFull(c, b); err != nil {
							return
						}
						n = int(b[0])
					default:
						return
					}
					if _, err := io.CopyN(io.Discard, c, int64(n+2)); err != nil {
						return
					}
					if _, err := c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
						return
					}
				}
				fixture.connected.Add(1)
				payload := make([]byte, len(want))
				for offset := 0; offset < len(payload); {
					n, err := c.Read(payload[offset:])
					fixture.payloadBytes.Add(int64(n))
					offset += n
					if err != nil && offset < len(payload) {
						return
					}
				}
				if string(payload) != want {
					fixture.payloadMismatches.Add(1)
					return
				}
				if _, err := c.Write([]byte{marker}); err != nil {
					return
				}
				fixture.replies.Add(1)
				// Hold the live stream for IPC listing and forced disconnect.
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	return fixture
}

const markerPayload = "GET /fixture HTTP/1.1\r\nHost: runtime-test.invalid\r\n\r\n"

func routedMarker(t *testing.T, mixedPort int, host string, port int, expected byte) net.Conn {
	t.Helper()
	return routedMarkerWithPayload(t, mixedPort, host, port, expected, markerPayload)
}

func routedMarkerWithPayload(t *testing.T, mixedPort int, host string, port int, expected byte, payload string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", mixedPort), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	method := make([]byte, 2)
	if _, err = io.ReadFull(c, method); err != nil || !bytes.Equal(method, []byte{5, 0}) {
		t.Fatalf("mixed SOCKS handshake: %v %v", method, err)
	}
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host).To4(); ip != nil {
		req = append(req, 1)
		req = append(req, ip...)
	} else {
		req = append(req, 3, byte(len(host)))
		req = append(req, host...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	// Standard SOCKS: send CONNECT alone, wait for its reply, then send data.
	// sing v0.7.13 consumes CONNECT using a buffered reader but passes the
	// raw connection to LazyConn. Premature payload may be read and discarded.
	if _, err = c.Write(req); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 4)
	if _, err = io.ReadFull(c, head); err != nil || head[0] != 5 || head[1] != 0 {
		t.Fatalf("CONNECT %s: %v %v", host, head, err)
	}
	n := 0
	switch head[3] {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		b := make([]byte, 1)
		if _, err = io.ReadFull(c, b); err != nil {
			t.Fatal(err)
		}
		n = int(b[0])
	default:
		t.Fatalf("invalid bound address: %v", head)
	}
	if _, err = io.CopyN(io.Discard, c, int64(n+2)); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 1)
	if _, err = io.ReadFull(c, reply); err != nil {
		t.Fatalf("route %s expected marker %c: %v", host, expected, err)
	}
	if reply[0] != expected {
		t.Fatalf("route %s expected %c, actual %c", host, expected, reply[0])
	}
	return c
}

// A sniffing inbound can acknowledge SOCKS CONNECT before it evaluates routing.
// Verify that the complete protocol exchange ends without a single application
// byte, and that the request did not reach any local outbound fixture.
func expectSocksRejected(t *testing.T, mixedPort int, host string, outbounds ...*markerListener) {
	t.Helper()
	before := make([]int64, len(outbounds))
	for i, listener := range outbounds {
		before[i] = listener.accepted.Load()
	}
	defer func() {
		for i, listener := range outbounds {
			if got := listener.accepted.Load(); got != before[i] {
				t.Errorf("blocked request %s reached outbound %d: accepts %d -> %d", host, i, before[i], got)
			}
		}
	}()
	c, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", mixedPort), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	response := make([]byte, 2)
	if _, err = io.ReadFull(c, response); err != nil || !bytes.Equal(response, []byte{5, 0}) {
		t.Fatalf("greeting: %v %v", response, err)
	}
	req := append([]byte{5, 1, 0, 3, byte(len(host))}, host...)
	req = binary.BigEndian.AppendUint16(req, 443)
	if _, err = c.Write(req); err != nil {
		t.Fatal(err)
	}
	closed := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("blocked stream was not closed")
		}
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("reject timed out: %s", host)
		}
	}
	// Sniff may cause an early success reply; a normal CONNECT failure reply or
	// immediate EOF/reset is also valid. In every case require actual closure.
	head := make([]byte, 4)
	n, err := io.ReadFull(c, head)
	if err != nil {
		if n != 0 && head[0] != 5 {
			t.Fatalf("unexpected non-SOCKS bytes: %v", head[:n])
		}
		closed(err)
		return
	}
	if head[0] != 5 || head[2] != 0 {
		t.Fatalf("invalid SOCKS reply: %v", head)
	}
	var addressLen int
	switch head[3] {
	case 1:
		addressLen = 4
	case 4:
		addressLen = 16
	case 3:
		b := make([]byte, 1)
		if _, err = io.ReadFull(c, b); err != nil {
			t.Fatal(err)
		}
		addressLen = int(b[0])
	default:
		t.Fatalf("invalid bound address: %v", head)
	}
	if _, err = io.CopyN(io.Discard, c, int64(addressLen+2)); err != nil {
		t.Fatal(err)
	}
	if head[1] == 0 {
		// Actual request after standard CONNECT success, with the SAME Host.
		// An already closed connection may reject this write immediately.
		_, err = c.Write([]byte(fmt.Sprintf("GET /blocked-fixture HTTP/1.1\r\nHost: %s\r\n\r\n", host)))
		if err != nil {
			closed(err)
			return
		}
	}
	// Whether the SOCKS response indicated success or failure, application data
	// is forbidden. A response byte proves forwarding; a timeout proves neither.
	data := make([]byte, 1)
	n, err = c.Read(data)
	if n != 0 {
		t.Fatalf("blocked domain %s delivered application data: %x", host, data[:n])
	}
	closed(err)
}

func findLiveConnection(t *testing.T, ctx context.Context, client *api.Client, match func(api.ActiveConnection) bool) api.ActiveConnection {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rows, err := client.ListConnections(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if match(row) {
				return row
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("expected live routed connection not observed")
	return api.ActiveConnection{}
}

func TestRuntimeRoutingApplyModesAndRollback(t *testing.T) {
	direct := markerEndpoint(t, 'D', false)
	a := markerEndpoint(t, 'A', true)
	b := markerEndpoint(t, 'B', true)
	directPort := direct.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	tmp := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	ep := api.DefaultEndpoint(tmp)
	// Keep IPC paths short on all Unix variants, including Darwin.
	if runtime.GOOS == "windows" {
		ep.Address = fmt.Sprintf(`\\.\pipe\veyra-route-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	} else {
		dir, err := os.MkdirTemp("/tmp", "veyra-route-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		ep.Address = filepath.Join(dir, "route.sock")
	}
	dbPath := filepath.Join(tmp, "veyra.db")
	d, err := New(ctx, Options{Endpoint: ep, DBPath: dbPath, SysProxy: sysproxy.NewMemoryManager()})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := d.Shutdown(shutdown); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	client := api.NewClient(d.Address(), d.Token())
	defer client.Close()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		for i, fixture := range []*markerListener{direct, a, b} {
			t.Logf("fixture %c: accepted=%d greeted=%d connected=%d payloadBytes=%d replies=%d payloadMismatches=%d", []byte{'D', 'A', 'B'}[i], fixture.accepted.Load(), fixture.greeted.Load(), fixture.connected.Load(), fixture.payloadBytes.Load(), fixture.replies.Load(), fixture.payloadMismatches.Load())
		}
		// The isolated daemon contains only generated loopback fixture profiles.
		logCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if logs, err := client.GetRecentLogs(logCtx); err == nil {
			for _, entry := range logs {
				t.Logf("fixture daemon [%s/%s] %s", entry.Level, entry.Source, entry.Message)
			}
		} else {
			t.Logf("fixture daemon logs unavailable: %v", err)
		}
	})
	settings, err := client.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.MixedPort = pickFreePort(t)
	// Legacy setting must not make rule tester disagree with actual explicit reject rules.
	settings.AdBlockEnabled = false
	if err = client.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	imp, err := client.ImportContent(ctx, api.ImportReq{GroupID: 1, Content: fmt.Sprintf("socks5://%s#route-A\nsocks5://%s#route-B", a.Addr(), b.Addr())})
	if err != nil || len(imp.Imported) != 2 {
		t.Fatalf("import: %+v %v", imp, err)
	}
	ids := map[string]int64{}
	for _, p := range imp.Imported {
		ids[p.Name] = p.ID
	}
	if ids["route-A"] == 0 || ids["route-B"] == 0 {
		t.Fatalf("profiles: %+v", ids)
	}
	modes, err := client.ListRoutingProfiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	modeIDs := map[string]int64{}
	for _, mode := range modes {
		modeIDs[mode.Name] = mode.ID
	}
	start := func(mode string) {
		t.Helper()
		id := modeIDs[mode]
		if id == 0 {
			t.Fatalf("missing preset %s", mode)
		}
		st, err := client.StartProfile(ctx, api.StartProfileReq{ProfileID: ids["route-A"], RoutingProfileID: id})
		if err != nil || !st.Running {
			t.Fatalf("start %s: %+v %v", mode, st, err)
		}
	}
	policy, err := client.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	save := func(p storage.PolicyDocument) storage.PolicyDocument {
		t.Helper()
		next, err := client.SavePolicy(ctx, p)
		if err != nil || next.Revision != p.Revision+1 {
			t.Fatalf("save: %+v %v", next, err)
		}
		return next
	}
	nextID := fmt.Sprintf("profile:%d", ids["route-B"])
	policy.Groups = []storage.PolicyGroup{{ID: "test", Name: "Runtime Group", Type: "selector", Outbounds: []string{nextID, "proxy"}, DefaultOutbound: nextID}}
	policy.Rules = []storage.PolicyRule{
		{Kind: "domain", Value: "runtime-test.invalid", Target: "group:test"},
		{Kind: "ip_cidr", Value: "127.0.0.1/32", Target: nextID},
		{Kind: "domain", Value: "explicit-block.invalid", Target: "block"},
	}
	// Domain routing only sees the real target for a domain-addressed request.
	// The HTTP Host is also sniffed on IP-addressed requests; IP match comes
	// first so the second scenario independently exercises the address rule.
	policy.Rules[0], policy.Rules[1] = policy.Rules[1], policy.Rules[0]
	policy = save(policy)
	start("绕过中国大陆")
	for _, domain := range []string{"ads.doubleclick.net", "explicit-block.invalid"} {
		r, err := client.TestRule(ctx, api.TestRuleReq{Target: domain})
		if err != nil || r.Action != "block" {
			t.Fatalf("rule tester must predict reject for %s: %+v %v", domain, r, err)
		}
		expectSocksRejected(t, settings.MixedPort, domain, direct, a, b)
	}

	// Real payload via named node, recorded in live IPC metadata.
	c := routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'B')
	row := findLiveConnection(t, ctx, client, func(c api.ActiveConnection) bool {
		return c.Outbound == fmt.Sprintf("node-%d", ids["route-B"]) && c.DestinationIP == "127.0.0.1" && c.DownloadBytes >= 1
	})
	if row.Domain != "runtime-test.invalid" || row.Network != "TCP" || row.DownloadBytes < 1 {
		t.Fatalf("unexpected tracked metadata: %+v", row)
	}
	if err = client.CloseConnection(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = c.Read(make([]byte, 1))
	if err == nil {
		t.Fatal("connection remained open after explicit disconnect")
	}
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("disconnect timed out instead of closing connection")
	}
	_ = c.Close()
	for _, active := range mustConnections(t, ctx, client) {
		if active.ID == row.ID {
			t.Fatal("closed connection still listed")
		}
	}

	// Domain-based route through real user-defined selector (different tag).
	c = routedMarker(t, settings.MixedPort, "runtime-test.invalid", directPort, 'B')
	domainRow := findLiveConnection(t, ctx, client, func(c api.ActiveConnection) bool { return c.Domain == "runtime-test.invalid" && c.DestinationIP == "" })
	if domainRow.Outbound != "policy-test" {
		t.Fatalf("domain did not route through selector: %+v", domainRow)
	}
	_ = c.Close()

	// Use a real live connection as the only source of match data, then
	// prove the next request changed upstream using the marker, not UI state.
	assign := func(row api.ActiveConnection, target string, rev int64) (storage.PolicyDocument, error) {
		return client.AssignConnectionRule(ctx, api.NativeRuleRequest{
			ConnectionID: row.ID, Kind: "domain", Target: target, Revision: fmt.Sprint(rev),
		})
	}
	if _, err = assign(row, "proxy", policy.Revision); err == nil {
		t.Fatal("accepted closed connection")
	}
	c = routedMarker(t, settings.MixedPort, "runtime-test.invalid", directPort, 'B')
	domainRow = findLiveConnection(t, ctx, client, func(r api.ActiveConnection) bool { return r.ID != domainRow.ID && r.Domain == "runtime-test.invalid" })
	if _, err = assign(domainRow, "proxy", policy.Revision-1); err == nil {
		t.Fatal("accepted stale revision")
	}
	policy, err = assign(domainRow, "proxy", policy.Revision)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	c = routedMarker(t, settings.MixedPort, "runtime-test.invalid", directPort, 'A')
	liveA := findLiveConnection(t, ctx, client, func(r api.ActiveConnection) bool { return r.Domain == "runtime-test.invalid" })
	policy, err = assign(liveA, "group:test", policy.Revision)
	if err != nil || len(policy.Rules) != 3 || policy.Rules[0].Target != "group:test" {
		t.Fatalf("group reassignment: %+v %v", policy.Rules, err)
	}
	_ = c.Close()
	c = routedMarker(t, settings.MixedPort, "runtime-test.invalid", directPort, 'B')
	_ = c.Close()
	// Restore the IP-first fixture ordering before the process and mode checks.
	policy.Rules[0], policy.Rules[1] = policy.Rules[1], policy.Rules[0]
	policy = save(policy)

	// Test the observed executable on platforms where the OS returns the
	// owning process. An unknown app must instead have no invented name.
	if row.ProcessPath != "" {
		if row.ProcessName != filepath.Base(row.ProcessPath) {
			t.Fatalf("bad process name: %+v", row)
		}
		p := policy.Clone()
		p.Rules = append([]storage.PolicyRule{{Kind: "process_path", Value: row.ProcessPath, Target: "proxy"}}, p.Rules...)
		p = save(p)
		c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'A')
		_ = c.Close()
		p.Rules = p.Rules[1:]
		policy = save(p)
	} else if row.ProcessName != "" {
		t.Fatalf("unverified app name invented: %+v", row)
	} else {
		t.Log("OS did not supply a process path; exact process-rule matching covered by separate builder and metadata tests")
	}

	// Switching modes must change the actual transport, not just button state.
	start("全局代理")
	// Typical SOCKS clients wait for CONNECT success before sending payload.
	c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'A')
	globalRow := findLiveConnection(t, ctx, client, func(r api.ActiveConnection) bool { return r.Domain == "runtime-test.invalid" })
	if _, err = assign(globalRow, "group:test", policy.Revision); err == nil {
		t.Fatal("global mode acknowledged ineffective rule")
	}
	_ = c.Close()
	start("直连模式")
	c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'D')
	_ = c.Close()
	start("绕过中国大陆")
	c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'B')
	_ = c.Close()

	// A successful edit while running reconfigures the current route.
	edit := policy.Clone()
	edit.Rules[0].Target = "direct"
	policy = save(edit)
	c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'D')
	_ = c.Close()

	// SQLite trigger forces a real post-reload persistence error without
	// corrupting the fixture DB or injecting a fake engine. The old revision
	// and actual transport must both survive rollback.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, `CREATE TRIGGER deny_runtime_policy_update BEFORE UPDATE ON settings WHEN OLD.key='proxy_policy_v1' BEGIN SELECT RAISE(ABORT, 'forced runtime policy save failure'); END`); err != nil {
		t.Fatal(err)
	}
	edit = policy.Clone()
	edit.Rules[0].Target = nextID
	_, err = client.SavePolicy(ctx, edit)
	if err == nil || !strings.Contains(err.Error(), "forced runtime policy save failure") {
		t.Fatalf("expected actual database failure, got %v", err)
	}
	current, err := client.GetPolicy(ctx)
	if err != nil || current.Revision != policy.Revision || current.Rules[0].Target != "direct" {
		t.Fatalf("failed save mutated policy: %+v %v", current, err)
	}
	c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'D')
	_ = c.Close()
	if _, err = db.ExecContext(ctx, "DROP TRIGGER deny_runtime_policy_update"); err != nil {
		t.Fatal(err)
	}

	// Stale revisions and deleted targets are rejected without disturbing runtime.
	edit.Revision--
	if _, err = client.SavePolicy(ctx, edit); err == nil || !strings.Contains(err.Error(), "(409)") {
		t.Fatalf("stale policy not rejected: %v", err)
	}
	if err = client.DeleteProfile(ctx, ids["route-B"]); err == nil {
		t.Fatal("referenced node deleted")
	}
	c = routedMarker(t, settings.MixedPort, "127.0.0.1", directPort, 'D')
	_ = c.Close()
	if err = client.StopCore(ctx); err != nil {
		t.Fatal(err)
	}
	if rows := mustConnections(t, ctx, client); len(rows) != 0 {
		t.Fatalf("connections leaked after stop: %+v", rows)
	}
}

func mustConnections(t *testing.T, ctx context.Context, c *api.Client) []api.ActiveConnection {
	t.Helper()
	rows, err := c.ListConnections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
