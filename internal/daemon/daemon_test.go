package daemon

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pickFreePort: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestDaemonIPCLifecycleAuthAndVisibilityEvents(t *testing.T) {
	ctx := context.Background()
	tmpDir := filepath.Join(t.TempDir(), "private")
	ep := api.DefaultEndpoint(tmpDir)
	ep.Address = filepath.Join(tmpDir, "test.sock")
	if runtime.GOOS == "windows" {
		ep.Address = fmt.Sprintf(`\\.\pipe\veyra-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	} else if runtime.GOOS == "darwin" {
		// Darwin's Unix socket address limit is shorter than the default
		// per-test temporary path on GitHub runners. Keep the socket in a
		// private short directory; the database still uses t.TempDir().
		socketDir, err := os.MkdirTemp("/tmp", "veyra-ipc-")
		if err != nil {
			t.Fatalf("create short IPC directory: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
		ep.Address = filepath.Join(socketDir, "test.sock")
	}

	memProxy := sysproxy.NewMemoryManager()
	d, err := New(ctx, Options{
		Endpoint:  ep,
		DBPath:    filepath.Join(tmpDir, "veyra.db"),
		SysProxy:  memProxy,
		StatsTick: 40 * time.Millisecond,
        connectionProbe: func(context.Context, connection.Endpoint, string, time.Duration) (int, error) { return 1, nil },
	})
	if err != nil {
		t.Fatalf("daemon.New failed: %v", err)
	}
	if err := d.Start(ctx); err != nil {
		t.Fatalf("daemon.Start failed: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = d.Shutdown(shutCtx)
	}()

	badClient := api.NewClient(d.Address(), "wrong-token")
	defer badClient.Close()
	if _, err := badClient.GetStatus(ctx); err == nil {
		t.Fatalf("expected unauthorized error for bad IPC token")
	}

	client := api.NewClient(d.Address(), d.Token())
	defer client.Close()

	settings, err := client.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	settings.MixedPort = pickFreePort(t)
	settings.TestMode = "tcp"
	settings.AutoSetSystemProxy = true // opt in explicitly for this isolated fake-manager test
	if err := client.UpdateSettings(ctx, settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	imp, err := client.ImportContent(ctx, api.ImportReq{
		GroupID: 1,
		Content: "socks5://127.0.0.1:1080#HK-Test-Node\ntrojan://pw@us.example.com:443#US-Trojan",
	})
	if err != nil || len(imp.Imported) != 2 {
		t.Fatalf("ImportContent failed: res=%+v err=%v", imp, err)
	}

	profiles, err := client.ListProfiles(ctx, 1)
	if err != nil || len(profiles) != 2 {
		t.Fatalf("ListProfiles mismatch: %d, err=%v", len(profiles), err)
	}

	policy, err := client.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	policy.Groups = []storage.PolicyGroup{{ID: "test", Name: "Test policy", Type: "selector", Members: []int64{profiles[0].ID, profiles[1].ID}, Selected: profiles[0].ID}}
	policy.Rules = []storage.PolicyRule{{Kind: "domain", Value: "local.example.test", Target: "group:test"}}
	saved, err := client.SavePolicy(ctx, policy)
	if err != nil || saved.Revision != policy.Revision+1 {
		t.Fatalf("SavePolicy %+v %v", saved, err)
	}
	if _, err = client.SavePolicy(ctx, policy); err == nil {
		t.Fatal("stale policy revision accepted")
	}
	raw, err := client.PreviewRoutingJSON(ctx, api.PreviewRoutingReq{ProfileID: profiles[0].ID})
	if err != nil || !strings.Contains(raw, "policy-test") {
		t.Fatalf("policy absent from preview: %v", err)
	}

	st, err := client.StartProfile(ctx, api.StartProfileReq{ProfileID: profiles[0].ID})
	if err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	if !st.Running || st.ActiveName != "HK-Test-Node" || !memProxy.Current().Enabled {
		t.Fatalf("unexpected runtime status after start: %+v, proxy=%+v", st, memProxy.Current())
	}

	fgCtx, fgCancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer fgCancel()
	fgEvents, err := client.SubscribeEvents(fgCtx, api.EventSubReq{IncludeTrafficStats: true, StatsIntervalMs: 40})
	if err != nil {
		t.Fatalf("SubscribeEvents(fg): %v", err)
	}
	gotTraffic := false
	for ev := range fgEvents {
		if ev.Type == "traffic" && ev.Traffic != nil {
			gotTraffic = true
			fgCancel()
			break
		}
	}
	if !gotTraffic {
		t.Fatalf("expected traffic event when IncludeTrafficStats=true")
	}

	bgCtx, bgCancel := context.WithTimeout(ctx, 160*time.Millisecond)
	defer bgCancel()
	bgEvents, err := client.SubscribeEvents(bgCtx, api.EventSubReq{IncludeTrafficStats: false})
	if err != nil {
		t.Fatalf("SubscribeEvents(bg): %v", err)
	}
	for ev := range bgEvents {
		if ev.Type == "traffic" {
			t.Fatalf("received unexpected traffic event while window hidden (IncludeTrafficStats=false)")
		}
	}

	off := false
	st2, err := client.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &off})
	if err != nil || st2.SystemProxy {
		t.Fatalf("SetProxyMode(false) failed: st=%+v err=%v", st2, err)
	}

	if err := client.StopCore(ctx); err != nil {
		t.Fatalf("StopCore failed: %v", err)
	}
	st3, err := client.GetStatus(ctx)
	if err != nil || st3.Running {
		t.Fatalf("expected stopped status, got %+v err=%v", st3, err)
	}

	// Verify real concurrent TCP Ping against a local ephemeral TCP listener
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ping target: %v", err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	pingPort := echoLn.Addr().(*net.TCPAddr).Port
	pTarget := profiles[0]
	pTarget.Address = "127.0.0.1"
	pTarget.Port = pingPort
	if _, err := client.SaveProfile(ctx, pTarget); err != nil {
		t.Fatalf("SaveProfile(ping target): %v", err)
	}
	pingRes, err := client.PingProfiles(ctx, api.PingReq{ProfileIDs: []int64{pTarget.ID}})
	if err != nil || len(pingRes) != 1 || pingRes[0].LatencyMs <= 0 {
		t.Fatalf("PingProfiles expected positive latency, got res=%+v err=%v", pingRes, err)
	}

	// Verify real Routing Rule Tester & CRUD
	testLAN, err := client.TestRule(ctx, api.TestRuleReq{Target: "192.168.1.10"})
	if err != nil || testLAN.Action != "direct" {
		t.Fatalf("expected LAN IP to match direct rule, got %+v err=%v", testLAN, err)
	}
	testAI, err := client.TestRule(ctx, api.TestRuleReq{Target: "chatgpt.com"})
	if err != nil || testAI.Action != "proxy" {
		t.Fatalf("expected chatgpt.com to match proxy rule, got %+v err=%v", testAI, err)
	}
	testAd, err := client.TestRule(ctx, api.TestRuleReq{Target: "ads.doubleclick.net"})
	if err != nil || testAd.Action != "block" {
		t.Fatalf("expected doubleclick.net to match block rule, got %+v err=%v", testAd, err)
	}

	// Verify active connections listing works cleanly
	conns, err := client.ListConnections(ctx)
	if err != nil {
		t.Fatalf("ListConnections: %v", err)
	}
	if len(conns) != 0 {
		t.Fatalf("expected 0 active connections when core is stopped, got %d", len(conns))
	}
}
