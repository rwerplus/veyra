package daemon

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"veyra/internal/core/rulesets"
)

func TestConnectBeforeFirstRuleDownload(t *testing.T) {
	d, p := xhttpFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.opts.RuleDirectory = filepath.Join(t.TempDir(), "rulesets", "loyalsoldier")
	p.Protocol, p.ConfigJSON = "socks", "{}"
	if err := d.repo.UpdateProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.ActiveRoutingID = 1
	s.AutoSetSystemProxy = false
	if err := d.repo.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}

	attempts := make(chan netip.AddrPort, 2)
	finish := make(chan struct{})
	d.runRuleSets(ctx, func(ctx context.Context, dir string, proxy netip.AddrPort) (*rulesets.Collection, error) {
		select {
		case attempts <- proxy:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-finish:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, errors.New("offline")
	})
	next := func() netip.AddrPort {
		t.Helper()
		select {
		case ep := <-attempts:
			return ep
		case <-time.After(5 * time.Second):
			t.Fatal("no update attempt")
		}
		return netip.AddrPort{}
	}
	if next().IsValid() {
		t.Fatal("used a proxy before connecting")
	}
	if status := d.ruleSetStatus(); !status.Bundled || !status.Updating {
		t.Fatal(status)
	}
	got := startFixtureProfile(d, p.ID)
	if got.Code != http.StatusOK {
		t.Fatal(got.Code, got.Body.String())
	}
	before := d.engine.StartedAt()
	if !d.ruleSetStatus().Applied || d.sysproxy.Current().Enabled {
		t.Fatal("offline connection did not apply all lists locally")
	}
	close(finish)
	if ep := next(); !ep.Addr().IsLoopback() || int(ep.Port()) != s.MixedPort {
		t.Fatal("unexpected retry address", ep)
	}
	deadline := time.Now().Add(5 * time.Second)
	for d.lists.updating.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if status := d.ruleSetStatus(); status.Updating || status.Error == "" || !status.Applied || !status.Bundled || d.engine.StartedAt() != before {
		t.Fatal("failed update interrupted the offline session", status)
	}
}

func TestRuleCacheFallback(t *testing.T) {
	d, _ := xhttpFixture(t)
	d.opts.RuleDirectory = filepath.Join(t.TempDir(), "read-only")
	if err := os.WriteFile(d.opts.RuleDirectory, []byte("do not overwrite"), 0600); err != nil {
		t.Fatal(err)
	}
	dir, c, err := d.openRuleSets(t.Context())
	if err != nil || !c.Bundled || dir != filepath.Join(d.opts.Endpoint.DataDir, "rulesets", "loyalsoldier") {
		t.Fatal(dir, err)
	}
	if raw, err := os.ReadFile(d.opts.RuleDirectory); err != nil || string(raw) != "do not overwrite" {
		t.Fatal("application path was changed")
	}
}
