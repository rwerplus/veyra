package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
