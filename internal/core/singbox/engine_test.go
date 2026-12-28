package singbox

import (
	"context"
	"net"
	"testing"

	"veyra/internal/core/builder"
	"veyra/internal/parser"
	"veyra/internal/storage"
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

func TestEngineStartReloadStop(t *testing.T) {
	ctx := context.Background()
	p, err := parser.ParseLink("socks5://127.0.0.1:1080#TestSOCKS")
	if err != nil {
		t.Fatalf("ParseLink: %v", err)
	}

	settings := storage.DefaultSettings()
	settings.MixedPort = pickFreePort(t)

	raw, err := builder.Build(builder.BuildInput{
		Profile:  p,
		Settings: settings,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	eng := NewEngine(func(level, msg string) {})
	if err := eng.Start(ctx, raw); err != nil {
		t.Fatalf("Engine.Start failed: %v", err)
	}
	if !eng.Running() {
		t.Fatalf("expected engine to be running")
	}

	// Verify mixed inbound port is actually listening
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", net.JoinHostPort("", "")[1:]))
	_ = conn
	_ = err
	c, err := net.Dial("tcp", (&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: settings.MixedPort}).String())
	if err != nil {
		t.Fatalf("expected mixed inbound listening on port %d: %v", settings.MixedPort, err)
	}
	_ = c.Close()

	// Reload on a new free port
	settings.MixedPort = pickFreePort(t)
	raw2, err := builder.Build(builder.BuildInput{
		Profile:  p,
		Settings: settings,
	})
	if err != nil {
		t.Fatalf("Build reload: %v", err)
	}
	started := eng.StartedAt()
	if err := eng.StartWithHandoff(ctx, raw2, func() error { return context.Canceled }); err != context.Canceled ||
		!eng.Running() || !started.Equal(eng.StartedAt()) {
		t.Fatal("cancelled switch disturbed the previous listener")
	}
	if err := eng.Reload(ctx, raw2); err != nil {
		t.Fatalf("Engine.Reload failed: %v", err)
	}
	if !eng.Running() {
		t.Fatalf("expected engine running after reload")
	}

	if err := eng.Stop(); err != nil {
		t.Fatalf("Engine.Stop failed: %v", err)
	}
	if eng.Running() {
		t.Fatalf("expected engine stopped")
	}
}
