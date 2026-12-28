package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"veyra/internal/api"
	"veyra/internal/platform/sysproxy"

	"veyra/internal/storage"
)

func TestUnauthenticatedIPCRejected(t *testing.T) {
	d := &Daemon{token: "synthetic-ipc-token"}
	called := false
	middleware := d.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(http.StatusNoContent) }))
	for _, auth := range []string{"", "synthetic-ipc-token", "Basic synthetic-ipc-token", "Bearer wrong"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
		req.Header.Set("Authorization", auth)
		middleware.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || called {
			t.Fatal("unauthenticated IPC request reached handler")
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	req.Header.Set("Authorization", "Bearer synthetic-ipc-token")
	middleware.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || !called {
		t.Fatal("valid token rejected")
	}
}
func TestUnsupportedProtectionsAndLANFailClosed(t *testing.T) {
	d := &Daemon{}
	for _, payload := range []string{`{"kill_switch":true}`} {
		rec := httptest.NewRecorder()
		d.handleProxyMode(rec, httptest.NewRequest(http.MethodPost, "/v1/proxy/mode", strings.NewReader(payload)))
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("unsupported protection accepted: %s (%d)", payload, rec.Code)
		}
	}
}
func TestUnconfiguredLANQuickToggleRejected(t *testing.T) {
	d := &Daemon{}
	rec := httptest.NewRecorder()
	d.handleProxyMode(rec, httptest.NewRequest(http.MethodPost, "/v1/proxy/mode", strings.NewReader(`{"allow_lan":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatal("unconfigured LAN quick toggle accepted")
	}
}
func TestSettingsRejectPublicMixedBind(t *testing.T) {
	d := &Daemon{}
	for _, settings := range []storage.GlobalSettings{{MixedListenAddr: "0.0.0.0"}, {MixedListenAddr: "::"}, {AllowLAN: true, MixedListenAddr: "127.0.0.1"}} {
		raw, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		d.handleSettings(rec, httptest.NewRequest(http.MethodPost, "/v1/settings", strings.NewReader(string(raw))))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("public bind accepted: %d", rec.Code)
		}
	}
}

func TestSettingsRejectUnimplementedProtection(t *testing.T) {
	d := &Daemon{}
	for _, settings := range []storage.GlobalSettings{{DNSLeakProtect: true}, {StrictRoute: true}, {TLSFragmentEnabled: true}} {
		raw, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		d.handleSettings(rec, httptest.NewRequest(http.MethodPost, "/v1/settings", strings.NewReader(string(raw))))
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("unsupported protection accepted: %d", rec.Code)
		}
	}
}

// TUN is now supported only by a running embedded core and permission-checked
// route takeover. This negative test uses a real initialized daemon but no
// network core or system route changes.
func TestTUNWithoutRunningCoreRejected(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	d, err := New(ctx, Options{Endpoint: api.DefaultEndpoint(dir), DBPath: filepath.Join(dir, "veyra.db"), SysProxy: sysproxy.NewMemoryManager()})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(ctx)
	rec := httptest.NewRecorder()
	d.handleProxyMode(rec, httptest.NewRequest(http.MethodPost, "/v1/proxy/mode", strings.NewReader(`{"tun_enabled":true}`)))
	if rec.Code != http.StatusConflict || d.tunVerified() {
		t.Fatalf("TUN enabled without running embedded core: %d", rec.Code)
	}
}

func TestTUNFakeIPPreference(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "private")
	d, err := New(ctx, Options{Endpoint: api.DefaultEndpoint(dir), DBPath: filepath.Join(dir, "veyra.db"), SysProxy: sysproxy.NewMemoryManager()})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(ctx)
	s := storage.DefaultSettings()
	if managedTUNOptions(s).FakeIP || s.TUNSplitDNS || s.TUNParallelDNS || s.TUNAutoMTU {
		t.Fatal("must opt in")
	}
	save := func(want int) {
		t.Helper()
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		d.handleSettings(rec, httptest.NewRequest(http.MethodPost, "/v1/settings", strings.NewReader(string(raw))))
		if rec.Code != want {
			t.Fatalf("wanted %d, got %d", want, rec.Code)
		}
	}
	s.TUNFakeIP = true
	s.TUNFakeIPExclude = []string{"*"}
	save(400)
	s.TUNFakeIPExclude = []string{"Lab.example.org.", "lab.example.org"}
	s.TUNParallelDNS, s.TUNSplitDNS, s.TUNAutoMTU = true, true, true
	save(200)
	got, err := d.repo.LoadSettings(ctx)
	if err != nil || !got.TUNFakeIP || !slices.Equal(got.TUNFakeIPExclude, []string{"lab.example.org"}) {
		t.Fatal("preference was not persisted")
	}
	opts := managedTUNOptions(got)
	if !opts.FakeIP || !opts.ParallelDNS || !opts.SplitDNS || !got.TUNAutoMTU || !slices.Contains(opts.LocalDomains, "lab.example.org") {
		t.Fatal("missing runtime settings")
	}
	func() {
		d.tunSession = &managedTUNSession{}
		defer func() { d.tunSession = nil }()
		save(200)
		s.TUNFakeIPExclude = []string{"other.example.org"}
		save(409)
		s.TUNFakeIPExclude = got.TUNFakeIPExclude
		for _, flag := range []*bool{&s.TUNParallelDNS, &s.TUNSplitDNS, &s.TUNAutoMTU} {
			*flag = false
			save(409)
			*flag = true
		}
		s.TUNFakeIP = false
		save(409)
	}()
	save(200)
	got, err = d.repo.LoadSettings(ctx)
	if err != nil || managedTUNOptions(got).FakeIP || len(got.TUNFakeIPExclude) != 1 {
		t.Fatal("real IP toggle lost user settings")
	}
}

func TestTUNNameSettingsAndRuntime(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	d, err := New(ctx, Options{Endpoint: api.DefaultEndpoint(dir), DBPath: filepath.Join(dir, "veyra.db"), SysProxy: sysproxy.NewMemoryManager()})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(ctx)
	s := storage.DefaultSettings()
	if s.TUNInterfaceName != "velora-tun" {
		t.Fatal("unexpected default")
	}
	save := func(name string, want int) {
		t.Helper()
		s.TUNInterfaceName = name
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		d.handleSettings(rec, httptest.NewRequest(http.MethodPost, "/v1/settings", strings.NewReader(string(raw))))
		if rec.Code != want {
			t.Fatalf("name %q: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	for _, name := range []string{"7bad", "tun name", "x\n", "long-12345678901", "bad/adapter", "中文"} {
		save(name, http.StatusBadRequest)
	}
	save("QA_net-001", http.StatusOK)
	d.tunSession = &managedTUNSession{}
	func() {
		defer func() { d.tunSession = nil }()
		save("QA_net-002", http.StatusConflict)
	}()
	got, err := d.repo.LoadSettings(ctx)
	if err != nil || got.TUNInterfaceName != "QA_net-001" {
		t.Fatalf("saved adapter: %q %v", got.TUNInterfaceName, err)
	}
	opts := managedTUNOptions(got)
	if opts.Spec.Platform == "darwin" {
		if opts.Spec.InterfaceName != "" {
			t.Fatal("macOS must choose utun name")
		}
	} else if opts.Spec.InterfaceName != got.TUNInterfaceName {
		t.Fatal("custom name not used by core")
	}
}
