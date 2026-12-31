package daemon

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"veyra/internal/core/connection"
	"veyra/internal/platform/sysproxy"
)

func TestWindowsTUNProxyChoice(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		mode                           activationMode
		owned, automatic, active, want bool
	}{
		{"ordinary", activationMode{}, false, true, false, true},
		{"preselected TUN", activationMode{startTUN: true}, false, true, false, false},
		{"switch node in TUN", activationMode{}, false, true, true, false},
		{"reload", activationMode{preserveProxy: true}, false, true, false, false},
		{"manual dual mode", activationMode{}, true, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.mode.needsSystemProxy(tc.owned, tc.automatic, tc.active); got != tc.want {
				t.Fatalf("need proxy = %v, want %v", got, tc.want)
			}
		})
	}
	s := &managedTUNSession{deferredAutoProxy: true}
	if !s.resumeProxy(true) || s.resumeProxy(false) || (*managedTUNSession)(nil).resumeProxy(true) {
		t.Fatal("deferred automatic proxy must honor changes to the preference")
	}
}

func TestWindowsTUNProxyHandoff(t *testing.T) {
	ctx := t.Context()
	d, p := xhttpFixture(t)
	manager := &failingSystemProxy{MemoryManager: sysproxy.NewMemoryManager()}
	d.sysproxy = manager
	p.Protocol, p.ConfigJSON = "socks", "{}"
	if err := d.repo.UpdateProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	offline := false
	d.opts.connectionProbe = func(context.Context, connection.Endpoint, string, time.Duration) (int, error) {
		if offline {
			return 0, errors.New("offline")
		}
		return 1, nil
	}
	if w := startFixtureProfile(d, p.ID); w.Code != http.StatusOK || !manager.Current().Enabled {
		t.Fatal("initial connection", w.Body)
	}
	// Only simulate the verified route here. The listener is a real local
	// sing-box instance, and the proxy manager never writes to Windows.
	d.tunSession = &managedTUNSession{}
	defer func() { d.tunSession = nil }()
	manager.failRestore.Store(true)
	if d.suspendProxyForTUN() == nil || !manager.Current().Enabled || d.tunSession.suspendedProxy {
		t.Fatal("lost previously owned proxy on failure")
	}
	manager.failRestore.Store(false)
	if err := d.suspendProxyForTUN(); err != nil || manager.Current().Enabled || !d.tunSession.resumeProxy(false) {
		t.Fatal("suspend failed", err)
	}
	offline = true
	if d.resumeSystemProxy(ctx, settings) == nil || manager.Current().Enabled {
		t.Fatal("resumed without HTTPS verification")
	}
	offline = false
	if err := d.resumeSystemProxy(ctx, settings); err != nil || !manager.Current().Enabled {
		t.Fatal("resume failed", err)
	}
	postMode(t, d, `{"system_proxy":false}`, http.StatusOK)
	if d.tunSession.resumeProxy(true) || manager.Current().Enabled {
		t.Fatal("manual off must supersede the earlier proxy state")
	}
}
