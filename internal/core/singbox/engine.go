package singbox

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"vthrone/internal/core/builder"
)

// TrafficStats represents a point-in-time snapshot of core throughput and totals.
type TrafficStats struct {
	UploadBytes   int64 `json:"upload_bytes"`
	DownloadBytes int64 `json:"download_bytes"`
	ActiveConns   int64 `json:"active_conns"`
}

// LogSink receives structured log lines emitted by the embedded sing-box core.
type LogSink func(level, message string)

// Engine wraps an embedded sing-box instance with atomic start, stop, hot-reload,
// and lock-free connection traffic accounting.
type Engine struct {
	mu       sync.Mutex
	instance *box.Box
	cancel   context.CancelFunc
	running  bool
	started  time.Time
	tracker  *trafficTracker
	logSink  LogSink
}

// NewEngine creates a new embedded sing-box core manager.
func NewEngine(logSink LogSink) *Engine {
	return &Engine{
		tracker: &trafficTracker{},
		logSink: logSink,
	}
}

// Start compiles and launches sing-box from raw JSON config.
// If an instance is already running, it cleanly stops the previous instance first.
func (e *Engine) Start(ctx context.Context, rawJSON []byte) error {
	runCtx, cancel := context.WithCancel(include.Context(ctx))
	opts, err := builder.ParseAndValidate(runCtx, rawJSON)
	if err != nil {
		cancel()
		return err
	}

	inst, err := box.New(box.Options{
		Context: runCtx,
		Options: opts,
	})
	if err != nil {
		cancel()
		return fmt.Errorf("sing-box create: %w", err)
	}

	if router := inst.Router(); router != nil {
		router.AppendTracker(e.tracker)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.instance != nil {
		_ = e.instance.Close()
		if e.cancel != nil {
			e.cancel()
		}
		e.instance = nil
		e.running = false
	}

	if err := inst.Start(); err != nil {
		_ = inst.Close()
		cancel()
		return fmt.Errorf("sing-box start: %w", err)
	}

	e.instance = inst
	e.cancel = cancel
	e.running = true
	e.started = time.Now()
	e.emitLog("info", "sing-box core started")
	return nil
}

func (e *Engine) emitLog(level, message string) {
	if e.logSink != nil {
		e.logSink(level, message)
	}
}

// Reload atomically replaces the running sing-box instance with a new configuration.
func (e *Engine) Reload(ctx context.Context, rawJSON []byte) error {
	e.emitLog("info", "reloading sing-box core configuration")
	return e.Start(ctx, rawJSON)
}

// Stop terminates the running sing-box instance and releases all sockets.
func (e *Engine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.instance == nil {
		e.running = false
		return nil
	}
	err := e.instance.Close()
	if e.cancel != nil {
		e.cancel()
	}
	e.instance = nil
	e.cancel = nil
	e.running = false
	e.emitLog("info", "sing-box core stopped")
	return err
}

// Running reports whether the embedded sing-box core is currently active.
func (e *Engine) Running() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

// StartedAt returns the timestamp when the current core session started.
func (e *Engine) StartedAt() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.started
}

// Stats returns lock-free traffic counters accumulated by the ConnectionTracker.
func (e *Engine) Stats() TrafficStats {
	return TrafficStats{
		UploadBytes:   e.tracker.up.Load(),
		DownloadBytes: e.tracker.down.Load(),
		ActiveConns:   e.tracker.active.Load(),
	}
}

// ResetStats zeroes the traffic counters.
func (e *Engine) ResetStats() {
	e.tracker.up.Store(0)
	e.tracker.down.Store(0)
}

type trafficTracker struct {
	up     atomic.Int64
	down   atomic.Int64
	active atomic.Int64
}

func (t *trafficTracker) RoutedConnection(_ context.Context, conn net.Conn, _ adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) net.Conn {
	t.active.Add(1)
	return &trackedConn{Conn: conn, tracker: t}
}

func (t *trafficTracker) RoutedPacketConnection(_ context.Context, conn N.PacketConn, _ adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) N.PacketConn {
	t.active.Add(1)
	return &trackedPacketConn{PacketConn: conn, tracker: t}
}

type trackedConn struct {
	net.Conn
	tracker *trafficTracker
	closed  atomic.Bool
}

func (c *trackedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.tracker.up.Add(int64(n))
	}
	return n, err
}

func (c *trackedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.tracker.down.Add(int64(n))
	}
	return n, err
}

func (c *trackedConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.tracker.active.Add(-1)
	}
	return c.Conn.Close()
}

type trackedPacketConn struct {
	N.PacketConn
	tracker *trafficTracker
	closed  atomic.Bool
}

func (c *trackedPacketConn) ReadPacket(buffer *buf.Buffer) (M.Socksaddr, error) {
	dest, err := c.PacketConn.ReadPacket(buffer)
	if err == nil && buffer.Len() > 0 {
		c.tracker.up.Add(int64(buffer.Len()))
	}
	return dest, err
}

func (c *trackedPacketConn) WritePacket(buffer *buf.Buffer, destination M.Socksaddr) error {
	n := buffer.Len()
	err := c.PacketConn.WritePacket(buffer, destination)
	if err == nil && n > 0 {
		c.tracker.down.Add(int64(n))
	}
	return err
}

func (c *trackedPacketConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.tracker.active.Add(-1)
	}
	return c.PacketConn.Close()
}

var _ option.Options
