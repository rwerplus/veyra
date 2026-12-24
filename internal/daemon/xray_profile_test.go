package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
	"veyra/internal/core/manager"
	"veyra/internal/core/singbox"
	"veyra/internal/parser"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

func xhttpFixture(t *testing.T) (*Daemon, *storage.Profile) {
	t.Helper()
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	d, err := New(ctx, Options{Endpoint: api.DefaultEndpoint(dir), SysProxy: sysproxy.NewMemoryManager()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.MixedPort = pickFreePort(t)
	s.AutoSetSystemProxy = true
	if err = d.repo.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	p, err := parser.ParseLink("vless://11111111-1111-1111-1111-111111111111@127.0.0.1:1?type=xhttp&security=tls&sni=example.com&path=%2Ffixture#fixture")
	if err != nil {
		t.Fatal(err)
	}
	p.GroupID = 1
	p, err = d.repo.CreateProfile(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	return d, p
}

func startFixtureProfile(d *Daemon, id int64) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/core/start", strings.NewReader(fmt.Sprintf(`{"profile_id":%d}`, id)))
	d.handleStartProfile(w, req)
	return w
}

func TestXHTTPStartRequiresInstalledCore(t *testing.T) {
	d, p := xhttpFixture(t)
	w := startFixtureProfile(d, p.ID)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "安装官方 Xray") || strings.Contains(w.Body.String(), "11111111") {
		t.Fatalf("unexpected error: %d %s", w.Code, w.Body)
	}
	if d.engine.Running() || d.profileXray != nil || d.sysproxy.Current().Enabled {
		t.Fatal("missing core changed runtime")
	}
}

func TestVerificationReportsOnlyNewRealityFailures(t *testing.T) {
	d, p := xhttpFixture(t)
	p.Protocol = "socks"
	p.ConfigJSON = "{}"
	if err := d.repo.UpdateProfile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	d.opts.connectionProbe = func(context.Context, connection.Endpoint, string, time.Duration) (int, error) {
		d.realityFailures.Add(1)
		return 0, errors.New("closed")
	}
	w := startFixtureProfile(d, p.ID)
	detail := singbox.DiagnosticReason("reality verification failed: sensitive")
	if w.Code != 409 || !strings.Contains(w.Body.String(), detail) || !strings.Contains(detail, "REALITY") || strings.Contains(detail, "sensitive") {
		t.Fatal(w.Body)
	}
	d.opts.connectionProbe = func(context.Context, connection.Endpoint, string, time.Duration) (int, error) {
		return 0, errors.New("timeout")
	}
	w = startFixtureProfile(d, p.ID)
	if w.Code != 409 || strings.Contains(w.Body.String(), detail) || !strings.Contains(w.Body.String(), "timeout") {
		t.Fatal(w.Body)
	}
	if d.engine.Running() || d.sysproxy.Current().Enabled {
		t.Fatal("failed verification took over network")
	}
}

// Opt in with a manager-format cores directory. The real Xray executable
// validates the profile and starts a loopback listener. Only the HTTPS result
// and OS proxy are simulated here, so this test needs no remote service.
func TestXHTTPTransportLifecycle(t *testing.T) {
	root := os.Getenv("VEYRA_TEST_XRAY_CORES")
	if root == "" {
		t.Skip("requires locally installed Xray")
	}
	d, p := xhttpFixture(t)
	d.cores = manager.New(root)
	probes := 0
	d.opts.connectionProbe = func(context.Context, connection.Endpoint, string, time.Duration) (int, error) {
		probes++
		if probes == 2 {
			return 0, errors.New("test failure")
		}
		return 1, nil
	}
	if w := startFixtureProfile(d, p.ID); w.Code != 200 {
		t.Fatal(w.Body)
	}
	original := d.profileXray
	if original == nil || !original.State().Running {
		t.Fatal("no active Xray transport")
	}
	if w := startFixtureProfile(d, p.ID); w.Code != 409 {
		t.Fatal(w.Body)
	}
	ctx := context.Background()
	st := d.currentStatus(ctx)
	if st.CoreType != "sing-box" || st.TransportCore != "xray" {
		t.Fatal("status must identify both the routing and transport cores")
	}
	if probes != 3 || d.profileXray != original || !original.State().Running || !st.SystemProxy || st.CoreExternal || st.ActiveProfileID != p.ID || st.ActiveProtocol != "vless" || st.ConnectivityState != "verified" {
		t.Fatal("failed replacement did not restore the verified XHTTP profile")
	}
	stored, err := d.repo.GetProfile(ctx, p.ID)
	if err != nil || stored.ConfigJSON != p.ConfigJSON || stored.Address != p.Address || stored.Port != p.Port {
		t.Fatal("ephemeral transport persisted")
	}
	d.policyMu.Lock()
	d.reloadRunningRoutingRules(ctx, st.ActiveRoutingID)
	d.policyMu.Unlock()
	if probes != 4 || d.profileXray != original || !original.State().Running || !d.sysproxy.Current().Enabled {
		t.Fatal("routing reload did not reuse and verify the active transport")
	}
	w := httptest.NewRecorder()
	d.handleStopCore(w, httptest.NewRequest(http.MethodPost, "/v1/core/stop", nil))
	if w.Code != 200 || d.profileXray != nil || d.currentStatus(ctx).TransportCore != "" || original.State().Running || d.sysproxy.Current().Enabled {
		t.Fatal("stop left a transport or proxy running")
	}
}

func TestGroupRelaysAreStagedReusedAndRetired(t *testing.T) {
	root := os.Getenv("VEYRA_TEST_XRAY_CORES")
	if root == "" {
		t.Skip("requires locally installed Xray")
	}
	d, p := xhttpFixture(t)
	d.cores = manager.New(root)
	ctx := context.Background()
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	policy := storage.PolicyDocument{Groups: []storage.PolicyGroup{{ID: "fixture", Name: "Fixture", Type: "selector", Outbounds: []string{fmt.Sprintf("profile:%d", p.ID)}}}}
	members, finish, err := d.stageMembers(ctx, s, policy, []storage.Profile{*p}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer finish(false)
	if members[0].Protocol != "socks" || members[0].Port == 1 || p.Protocol != "vless" {
		t.Fatal("bad relay substitution")
	}
	finish(true)
	old := d.policyXrays[p.ID].supervisor
	if old == nil || !old.State().Running {
		t.Fatal("missing group relay")
	}
	_, discard, err := d.stageMembers(ctx, s, policy, []storage.Profile{*p}, true)
	if err != nil {
		t.Fatal(err)
	}
	discard(false)
	if old != d.policyXrays[p.ID].supervisor || !old.State().Running {
		t.Fatal("rollback tore down old relay")
	}
	_, remove, err := d.stageMembers(ctx, s, storage.PolicyDocument{}, []storage.Profile{*p}, true)
	if err != nil {
		t.Fatal(err)
	}
	remove(true)
	if old.State().Running || len(d.policyXrays) != 0 {
		t.Fatal("retired relay still running")
	}
}

func TestXHTTPPolicySharesPrimaryAndRollsBack(t *testing.T) {
	root := os.Getenv("VEYRA_TEST_XRAY_CORES")
	if root == "" {
		t.Skip("requires locally installed Xray")
	}
	ctx := context.Background()
	d, first := xhttpFixture(t)
	d.cores = manager.New(root)
	profile := *first
	profile.ID, profile.Name, profile.Port = 0, "second", 2
	second, err := d.repo.CreateProfile(ctx, &profile)
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{fmt.Sprintf("profile:%d", first.ID), fmt.Sprintf("profile:%d", second.ID)}
	policy := storage.PolicyDocument{Groups: []storage.PolicyGroup{{ID: "fixture", Name: "Fixture", Type: "selector", Outbounds: refs, DefaultOutbound: refs[0]}}}
	if err = d.repo.SavePolicy(ctx, policy); err != nil {
		t.Fatal(err)
	}
	failNext := false
	d.opts.connectionProbe = func(context.Context, connection.Endpoint, string, time.Duration) (int, error) {
		if failNext {
			failNext = false
			return 0, errors.New("fixture failed")
		}
		return 1, nil
	}
	start := func(id int64, want int) {
		t.Helper()
		if w := startFixtureProfile(d, id); w.Code != want {
			t.Fatalf("start %d: got %d, want %d: %s", id, w.Code, want, w.Body)
		}
	}
	start(first.ID, 200)
	primary, member := d.profileXray, d.policyXrays[second.ID].supervisor
	if len(d.policyXrays) != 1 || primary == nil || member == nil || primary == member {
		t.Fatal("expected exactly one relay per profile")
	}
	failNext = true
	start(second.ID, 409)
	if d.profileXray != primary || d.policyXrays[second.ID].supervisor != member || !primary.State().Running || !member.State().Running || !d.sysproxy.Current().Enabled {
		t.Fatal("failed switch did not preserve the original relays and proxy")
	}
	start(second.ID, 200)
	if d.profileXray != member || len(d.policyXrays) != 1 || d.policyXrays[first.ID].supervisor != primary || !primary.State().Running || !member.State().Running {
		t.Fatal("switch did not exchange relay ownership")
	}
	if err = d.repo.SavePolicy(ctx, storage.PolicyDocument{}); err != nil {
		t.Fatal(err)
	}
	start(second.ID, 200)
	if len(d.policyXrays) != 0 || primary.State().Running || d.profileXray != member || !member.State().Running {
		t.Fatal("policy removal retired the wrong relay")
	}
	w := httptest.NewRecorder()
	d.handleStopCore(w, httptest.NewRequest(http.MethodPost, "/v1/core/stop", nil))
	if w.Code != 200 || member.State().Running {
		t.Fatal("primary did not stop")
	}
}
