package singbox

import (
	"context"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	tun "github.com/sagernet/sing-tun"
)

type testFlowHandle struct{ closed int }

func (h *testFlowHandle) CloseFlow() { h.closed++ }

func TestTrackedFlowLifecycle(t *testing.T) {
	tracker := newTrafficTracker()
	f := tracker.RoutedFlow(context.Background(), adapter.InboundContext{Network: "udp", Domain: "example.invalid"}, nil, nil)
	if len(tracker.snapshot()) != 0 {
		t.Fatal("unattached flow visible")
	}
	h := &testFlowHandle{}
	f.AttachFlow(h)
	f.FlowEstablished()
	f.CountForward(7)
	f.CountReverse(9)
	rows := tracker.snapshot()
	if len(rows) != 1 || rows[0].Network != "UDP" || rows[0].UploadBytes != 7 || rows[0].DownloadBytes != 9 {
		t.Fatalf("flow missing or wrong counters: %+v", rows)
	}
	if !tracker.closeByID(rows[0].ID) || tracker.closeByID(rows[0].ID) || h.closed != 1 {
		t.Fatal("flow handle closed incorrectly")
	}
	f.CloseFlow(tun.FlowCloseFinished)
	f.CountForward(50)
	f.AttachFlow(h)
	if tracker.up.Load() != 7 || tracker.down.Load() != 9 || tracker.active.Load() != 0 || len(tracker.snapshot()) != 0 {
		t.Fatal("a closed flow was counted again")
	}
}
