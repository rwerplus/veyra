package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
	"veyra/internal/platform/sysproxy"
)

type failingSystemProxy struct {
	*sysproxy.MemoryManager
	failApply   atomic.Bool
	failRestore atomic.Bool
}

type recoveryProxy struct {
	*sysproxy.MemoryManager
	recoveryDir string
}

func (m *recoveryProxy) Recover(dir string) error {
	m.recoveryDir = dir
	return errors.New("simulated recovery conflict")
}

func TestProxyRecoveryRequiresEndpointOwnership(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	ep := api.DefaultEndpoint(dir)
	if runtime.GOOS != "windows" {
		socketDir, err := os.MkdirTemp("/tmp", "veyra-proxy-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
		ep.Address = filepath.Join(socketDir, "test.sock")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	newDaemon := func(m *recoveryProxy) *Daemon {
		t.Helper()
		d, err := New(ctx, Options{Endpoint: ep, DBPath: ":memory:", SysProxy: m})
		if err != nil {
			t.Fatal(err)
		}
		if m.recoveryDir != "" {
			t.Fatal("recovered before claiming the endpoint")
		}
		return d
	}
	owner := &recoveryProxy{MemoryManager: sysproxy.NewMemoryManager()}
	d := newDaemon(owner)
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(ctx)
	if owner.recoveryDir != dir {
		t.Fatal("missing startup recovery")
	}
	other := &recoveryProxy{MemoryManager: sysproxy.NewMemoryManager()}
	if err := newDaemon(other).Start(ctx); err == nil || other.recoveryDir != "" {
		t.Fatal("second daemon attempted to recover a live owner's proxy")
	}
	client := api.NewClient(ep.Address, d.Token())
	defer client.Close()
	if err := client.StopCore(ctx); err != nil {
		t.Fatalf("recovery conflict prevented an IPC retry: %v", err)
	}
}

func (m *failingSystemProxy) Apply(cfg sysproxy.Config) error {
	if m.failApply.Load() {
		return errors.New("test system proxy application failed")
	}
	return m.MemoryManager.Apply(cfg)
}
func (m *failingSystemProxy) Restore() error {
	if m.failRestore.Load() {
		return errors.New("test system proxy restore failed")
	}
	return m.MemoryManager.Restore()
}

func TestSystemProxyFailuresDoNotReportSuccessOrStrandNetwork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "private")
	ep := api.DefaultEndpoint(dir)
	if runtime.GOOS != "windows" {
		socketDir, err := os.MkdirTemp("/tmp", "veyra-proxy-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
		ep.Address = filepath.Join(socketDir, "test.sock")
	}
	manager := &failingSystemProxy{MemoryManager: sysproxy.NewMemoryManager()}
	d, err := New(ctx, Options{Endpoint: ep, DBPath: filepath.Join(dir, "veyra.db"), SysProxy: manager, connectionProbe: func(context.Context, connection.Endpoint, string, time.Duration) (int, error) { return 1, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		manager.failApply.Store(false)
		manager.failRestore.Store(false)
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := d.Shutdown(c); err != nil {
			t.Errorf("daemon cleanup failed: %v", err)
		}
	}()
	client := api.NewClient(d.Address(), d.Token())
	defer client.Close()
	cfg, err := client.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MixedPort = pickFreePort(t)
	cfg.AutoSetSystemProxy = true
	if err = client.UpdateSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err = client.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &on}); err == nil {
		t.Fatal("enabled system proxy without a running core")
	}

	res, err := client.ImportContent(ctx, api.ImportReq{GroupID: 1, Content: "socks5://127.0.0.1:1080#fixture"})
	if err != nil || len(res.Imported) != 1 {
		t.Fatalf("import: %+v %v", res, err)
	}
	manager.failApply.Store(true)
	_, err = client.StartProfile(ctx, api.StartProfileReq{ProfileID: res.Imported[0].ID})
	if err == nil || !strings.Contains(err.Error(), "系统代理设置失败") {
		t.Fatalf("expected proxy failure, got %v", err)
	}
	st, err := client.GetStatus(ctx)
	if err != nil || !st.Running || st.SystemProxy {
		t.Fatalf("core/proxy state invalid: %+v %v", st, err)
	}
	manager.failApply.Store(false)
	st, err = client.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &on})
	if err != nil || !st.SystemProxy {
		t.Fatalf("enable proxy: %+v %v", st, err)
	}
	manager.failRestore.Store(true)
	if err = client.StopCore(ctx); err == nil {
		t.Fatal("false success on restore failure")
	}
	st, err = client.GetStatus(ctx)
	if err != nil || !st.Running || !st.SystemProxy {
		t.Fatalf("core did not remain available: %+v %v", st, err)
	}
	manager.failRestore.Store(false)
	if err = client.StopCore(ctx); err != nil {
		t.Fatal(err)
	}
	st, err = client.GetStatus(ctx)
	if err != nil || st.Running || st.SystemProxy {
		t.Fatalf("stop state invalid: %+v %v", st, err)
	}
}
