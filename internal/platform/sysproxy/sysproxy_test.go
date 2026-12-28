package sysproxy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func recoveryDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "private")
}

func assertRecovered(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(newJournal(dir).path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal still present after restore: %v", err)
	}
}

// Stop immediately after a simulated OS write, bypassing normal rollback.
func interruptProxyWrite(t *testing.T, run func() error) {
	t.Helper()
	defer func() {
		if r := recover(); r != "simulated crash" {
			t.Fatalf("expected an interrupted proxy write, got %v", r)
		}
	}()
	t.Fatalf("did not reach crash point: %v", run())
}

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
