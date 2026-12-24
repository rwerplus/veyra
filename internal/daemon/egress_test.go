package daemon

import (
	"context"
	"net"
	"runtime"
	"strings"
	"testing"

	"veyra/internal/platform/egress"
	"veyra/internal/storage"
)

func TestRelayTUNGuard(t *testing.T) {
	p := &storage.Profile{Address: "192.0.2.1"}
	if xrayTUNBlock(p, "") == "" {
		t.Fatal("unbound relay must not enable TUN")
	}
	if (xrayTUNBlock(p, "Ethernet") == "") != (runtime.GOOS == "windows") {
		t.Fatal("wrong platform")
	}
	for _, a := range []string{"", "example.com", "::1", "127.0.0.1", "::ffff:127.0.0.1", "0.0.0.0", "fe80::123%3"} {
		p.Address = a
		if xrayTUNBlock(p, "Ethernet") == "" {
			t.Fatal("unsafe target", a)
		}
	}
	if egress.Check("velora-nonexistent-adapter-0a24") == nil {
		t.Fatal("missing adapter is usable")
	}
}

func TestPortConflictBeforeXrayOrProxy(t *testing.T) {
	ctx := context.Background()
	d, p := xhttpFixture(t)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.MixedPort = ln.Addr().(*net.TCPAddr).Port
	if err = d.repo.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	w := startFixtureProfile(d, p.ID)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "本地端口") || d.profileXray != nil || d.sysproxy.Current().Enabled || d.engine.Running() {
		t.Fatal("conflict must not start any core or proxy", w.Body)
	}
}
