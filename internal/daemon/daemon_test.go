package daemon

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"vthrone/internal/api"
	"vthrone/internal/platform/sysproxy"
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
	tmpDir := t.TempDir()
	ep := api.DefaultEndpoint(tmpDir)
	ep.Address = filepath.Join(tmpDir, "test.sock")

	memProxy := sysproxy.NewMemoryManager()
	d, err := New(ctx, Options{
		Endpoint:  ep,
		DBPath:    filepath.Join(tmpDir, "vthrone.db"),
		SysProxy:  memProxy,
		StatsTick: 40 * time.Millisecond,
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
}
