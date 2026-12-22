package singbox

import (
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/process"
	M "github.com/sagernet/sing/common/metadata"
)

func TestTrackerObservedMetadataAndConcurrentCleanup(t *testing.T) {
	tracker := newTrafficTracker()
	path := filepath.Join(os.TempDir(), "fixture-app", "browser")
	meta := adapter.InboundContext{
		Inbound:     "fixture-in",
		Domain:      "example.test",
		Destination: M.Socksaddr{Addr: netip.MustParseAddr("192.0.2.1"), Port: 443},
		ProcessInfo: &process.Info{ProcessPath: path},
	}
	rec := tracker.register("TCP", meta, nil, nil, func() error { return nil })
	rows := tracker.snapshot()
	if len(rows) != 1 || rows[0].ProcessPath != path || rows[0].ProcessName != "browser" || rows[0].Domain != "example.test" || rows[0].DestinationIP != "192.0.2.1" {
		t.Fatalf("metadata lost: %+v", rows)
	}
	if !tracker.closeByID(rec.id) || tracker.closeByID(rec.id) || tracker.active.Load() != 0 {
		t.Fatal("invalid close lifecycle")
	}
	meta.ProcessInfo = nil
	meta.Domain = ""
	meta.Destination = M.Socksaddr{Fqdn: "domain.test", Port: 80}
	rec = tracker.register("TCP", meta, nil, nil, nil)
	rows = tracker.snapshot()
	if len(rows) != 1 || rows[0].ProcessPath != "" || rows[0].ProcessName != "" || rows[0].Domain != "domain.test" || rows[0].DestinationIP != "" {
		t.Fatalf("unknown fields must stay unknown: %+v", rows)
	}
	tracker.unregister(rec.id)

	// Register/unregister and reset concurrently. Closing a stale wrapper
	// after reset must not decrement the new session's active count.
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				rec := tracker.register("TCP", meta, nil, nil, nil)
				tracker.unregister(rec.id)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			tracker.closeAll()
		}
	}()
	wg.Wait()
	if tracker.active.Load() != 0 || len(tracker.snapshot()) != 0 {
		t.Fatalf("tracking count mismatch: active=%d snapshot=%d", tracker.active.Load(), len(tracker.snapshot()))
	}
}
