package sysproxy

import "testing"

func TestFormatWindowsBypassAndMemoryManager(t *testing.T) {
	got := FormatWindowsBypass([]string{"localhost", " 127.* ", ""})
	if got != "localhost;127.*" {
		t.Fatalf("unexpected bypass format: %q", got)
	}
	if def := FormatWindowsBypass(nil); def == "" {
		t.Fatalf("expected non-empty default bypass")
	}

	mgr := NewMemoryManager()
	cfg := Config{Enabled: true, Host: "127.0.0.1", Port: 2080, Bypass: []string{"localhost"}}
	if err := mgr.Apply(cfg); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if !mgr.Current().Enabled || mgr.Current().Endpoint() != "127.0.0.1:2080" {
		t.Fatalf("unexpected current config: %+v", mgr.Current())
	}
	if err := mgr.Restore(); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if mgr.Current().Enabled {
		t.Fatalf("expected disabled after Restore")
	}
}

func TestIPv6LoopbackProxyEndpoint(t *testing.T) {
	if got := (Config{Host: "::1", Port: 2080}).Endpoint(); got != "[::1]:2080" {
		t.Fatalf("unexpected IPv6 endpoint: %q", got)
	}
}
