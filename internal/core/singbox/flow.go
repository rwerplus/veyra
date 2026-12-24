package singbox

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sagernet/sing-box/adapter"
	tun "github.com/sagernet/sing-tun"
)

// sing-box 1.14 may forward a TUN flow without a net.Conn. Publish it only
// after attachment, when the user can actually close it from Live Connections.
type trackedFlow struct {
	tracker  *trafficTracker
	metadata adapter.InboundContext
	rule     adapter.Rule
	outbound adapter.Outbound
	mu       sync.Mutex
	closed   bool
	rec      atomic.Pointer[connRecord]
}

func (t *trafficTracker) RoutedFlow(_ context.Context, meta adapter.InboundContext, rule adapter.Rule, out adapter.Outbound) tun.FlowTracker {
	return &trackedFlow{tracker: t, metadata: meta, rule: rule, outbound: out}
}

func (f *trackedFlow) AttachFlow(h tun.FlowHandle) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.rec.Load() != nil {
		return
	}
	closeHandle := sync.OnceFunc(h.CloseFlow)
	f.rec.Store(f.tracker.register(strings.ToUpper(f.metadata.Network), f.metadata, f.rule, f.outbound, func() error { closeHandle(); return nil }))
}

func (f *trackedFlow) CountForward(n int) {
	if r := f.rec.Load(); r != nil && n > 0 {
		r.up.Add(int64(n))
		f.tracker.up.Add(int64(n))
	}
}
func (f *trackedFlow) CountReverse(n int) {
	if r := f.rec.Load(); r != nil && n > 0 {
		r.down.Add(int64(n))
		f.tracker.down.Add(int64(n))
	}
}
func (f *trackedFlow) FlowEstablished() {}
func (f *trackedFlow) CloseFlow(_ tun.FlowCloseReason) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if r := f.rec.Swap(nil); r != nil {
		f.tracker.unregister(r.id)
	}
}
