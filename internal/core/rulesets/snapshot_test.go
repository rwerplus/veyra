package rulesets

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestOfflineBootstrap(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	c, err := Bootstrap(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Bundled || len(c.lists) != len(Providers()) || !c.Match("direct", "www.taobao.com", netip.Addr{}, "") || !c.Match("cncidr", "", netip.MustParseAddr("223.5.5.5"), "") {
		t.Fatal("incomplete offline rules")
	}
	for _, p := range Providers() {
		if c.Count(p.Tag) <= 0 {
			t.Fatal("empty", p.Tag)
		}
	}
	again, err := Bootstrap(ctx, dir)
	if err != nil || again.Directory != c.Directory {
		t.Fatal("replaced usable snapshot", err)
	}
	if err := os.WriteFile(filepath.Join(c.Directory, "direct.srs"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	repaired, err := Bootstrap(ctx, dir)
	if err != nil || repaired.Directory == c.Directory || !repaired.Bundled {
		t.Fatal("failed to repair", err)
	}
	live, err := update(ctx, dir, func(_ context.Context, tag string) ([]byte, error) {
		return os.ReadFile(filepath.Join(repaired.Directory, tag+".yaml"))
	})
	if err != nil || live.Bundled || live.Directory != repaired.Directory {
		t.Fatal("unchanged online update should reuse cache", err)
	}
	preferred, err := Bootstrap(ctx, dir)
	if err != nil || preferred.Bundled || preferred.Directory != live.Directory {
		t.Fatal("overwrote downloaded generation", err)
	}
}

func TestRuleUpdateRejectsRemoteProxy(t *testing.T) {
	for _, addr := range []string{"192.0.2.1:1080", "127.0.0.1:0", "[::1%eth0]:1080"} {
		if _, err := UpdateVia(t.Context(), t.TempDir(), netip.MustParseAddrPort(addr)); err == nil {
			t.Fatal("invalid proxy", addr)
		}
	}
}
