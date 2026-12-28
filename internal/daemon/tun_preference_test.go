package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
	"veyra/internal/platform/sysproxy"
)

func postMode(t *testing.T, d *Daemon, body string, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	d.handleProxyMode(w, httptest.NewRequest(http.MethodPost, "/v1/proxy/mode", strings.NewReader(body)))
	if w.Code != want {
		t.Fatalf("mode %s: got %d, want %d: %s", body, w.Code, want, w.Body)
	}
}

func TestTUNPreselectionSurvivesRestartWithoutTakeover(t *testing.T) {
	ctx := t.Context()
	ep := api.DefaultEndpoint(filepath.Join(t.TempDir(), "private"))
	manager := sysproxy.NewMemoryManager()
	open := func() *Daemon {
		d, err := New(ctx, Options{Endpoint: ep, SysProxy: manager})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := open()
	defer func() { _ = d.Shutdown(ctx) }()
	old, err := d.repo.LoadSettings(ctx)
	if err != nil || old.TUNOnConnect {
		t.Fatalf("TUN must be opt-in: %v", err)
	}
	postMode(t, d, `{"tun_on_connect":true,"system_proxy":true}`, 400)
	postMode(t, d, `{"tun_on_connect":true,"tun_enabled":true}`, 400)
	postMode(t, d, `{"tun_on_connect":true}`, 200)
	checkIdle := func(want bool) {
		t.Helper()
		st := d.currentStatus(ctx)
		checked, preselect := st.TUNSelection()
		if !preselect || checked != want || st.TUNOnConnect != want || st.Running || st.TUNEnabled ||
			st.TUNState != "off" || st.SystemProxy || d.tunSession != nil {
			t.Fatalf("unexpected idle state: %+v", st)
		}
	}
	checkIdle(true)
	// Saving a settings draft from before preselection must not lose it.
	old.AutoSetSystemProxy = true
	body, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	d.handleSettings(w, httptest.NewRequest(http.MethodPost, "/v1/settings", strings.NewReader(string(body))))
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	if err := d.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	d = open()
	checkIdle(true)
	postMode(t, d, `{"tun_enabled":true}`, 409)
	checkIdle(true)
	postMode(t, d, `{"tun_on_connect":false}`, 200)
	checkIdle(false)
	s, err := d.repo.LoadSettings(ctx)
	if err != nil || !s.AutoSetSystemProxy || s.TUNOnConnect {
		t.Fatalf("clearing TUN must preserve the independent proxy setting: %v", err)
	}
}

func TestTUNStartFailureAndLiveProxyIsolation(t *testing.T) {
	ctx := t.Context()
	d, p := xhttpFixture(t)
	p.Protocol, p.ConfigJSON = "socks", "{}"
	if err := d.repo.UpdateProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	// Always fail before route capture, including on privileged test hosts.
	d.opts.connectionProbe = func(context.Context, connection.Endpoint, string, time.Duration) (int, error) {
		return 0, errors.New("offline fixture")
	}
	start := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body := fmt.Sprintf(`{"profile_id":%d,"use_tun_preference":true}`, p.ID)
		d.handleStartProfile(w, httptest.NewRequest(http.MethodPost, "/v1/core/start", strings.NewReader(body)))
		return w
	}
	postMode(t, d, `{"tun_on_connect":true}`, 200)
	w := start()
	if w.Code != 409 || !strings.Contains(w.Body.String(), "TUN") && !strings.Contains(w.Body.String(), "管理员") {
		t.Fatalf("expected TUN preflight failure: %d %s", w.Code, w.Body)
	}
	st := d.currentStatus(ctx)
	if st.Running || st.TUNEnabled || st.SystemProxy || !st.TUNOnConnect || st.TUNState != "off" {
		t.Fatalf("failed TUN start changed network or lost the choice: %+v", st)
	}
	// Start a local-only session via a client that did not request the desktop
	// preference. Neither a node re-selection nor a stale dialog may activate TUN.
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.ActiveProfileID == p.ID || !settings.AutoSetSystemProxy {
		t.Fatal("failed TUN start replaced the saved node or proxy setting")
	}
	settings.AutoSetSystemProxy = false
	if err := d.repo.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if w := startFixtureProfile(d, p.ID); w.Code != 200 {
		t.Fatal(w.Body)
	}
	started := d.engine.StartedAt()
	postMode(t, d, `{"tun_on_connect":false}`, 409)
	if w := start(); w.Code != 200 {
		t.Fatal(w.Body)
	}
	postMode(t, d, `{"tun_enabled":true}`, 409)
	st = d.currentStatus(ctx)
	if !st.Running || !started.Equal(d.engine.StartedAt()) || st.TUNEnabled || st.SystemProxy || !st.TUNOnConnect {
		t.Fatalf("live proxy was disturbed: %+v", st)
	}
	if checked, preselect := st.TUNSelection(); checked || preselect {
		t.Fatal("saved TUN choice must not mask actual state while connected")
	}
}
