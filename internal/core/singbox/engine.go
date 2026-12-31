package singbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"veyra/internal/api"
	"veyra/internal/core/builder"
)

// TrafficStats represents a point-in-time snapshot of core throughput and totals.
type TrafficStats struct {
	UploadBytes   int64 `json:"upload_bytes"`
	DownloadBytes int64 `json:"download_bytes"`
	ActiveConns   int64 `json:"active_conns"`
}

// ActiveConnection represents a live routed TCP/UDP connection tracked by sing-box.
type ActiveConnection struct {
	ID            string `json:"id"`
	Network       string `json:"network"`
	Host          string `json:"host"`
	Domain        string `json:"domain,omitempty"`
	DestinationIP string `json:"destination_ip,omitempty"`
	ProcessPath   string `json:"process_path,omitempty"`
	ProcessName   string `json:"process_name,omitempty"`
	Inbound       string `json:"inbound"`
	Outbound      string `json:"outbound"`
	Rule          string `json:"rule"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	StartedAt     int64  `json:"started_at"`
}

// LogSink receives structured log lines emitted by the embedded sing-box core.
type LogSink func(level, message string)

// Engine wraps an embedded sing-box instance with atomic start, stop, hot-reload,
// and live connection + traffic accounting.
type Engine struct {
	lifecycle  sync.Mutex
	mu         sync.Mutex
	instance   *box.Box
	cancel     context.CancelFunc
	running    bool
	configJSON []byte // last successfully applied runtime configuration
	started    time.Time
	tracker    *trafficTracker
	logSink    LogSink
	cacheDir   string
	listPaths  map[string]string
	dnsTags    map[string]bool
}

// NewEngine creates a new embedded sing-box core manager.
func NewEngine(logSink LogSink) *Engine {
	return &Engine{
		tracker: newTrafficTracker(),
		logSink: logSink,
	}
}

// Start compiles and launches sing-box from raw JSON config.
// If an instance is already running, it cleanly stops the previous instance first.
func (e *Engine) Start(ctx context.Context, rawJSON []byte) error {
	return e.StartWithHandoff(ctx, rawJSON, nil)
}

// StartWithHandoff constructs the inactive candidate while the old listener
// still handles traffic. The daemon may veto the swap before any old socket
// is closed. It serializes transitions and owns the system proxy.
func (e *Engine) StartWithHandoff(ctx context.Context, rawJSON []byte, beforeSwap func() error) error {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	runCtx, cancel := context.WithCancel(include.Context(ctx))
	opts, err := builder.ParseAndValidate(runCtx, rawJSON)
	if err != nil {
		cancel()
		return err
	}

	// The official log PlatformWriter in sing-box also enables
	// the internal Clash tracker and cache. Keep it strictly listener-free
	// and private, rather than defaulting to cache.db in the launch directory.
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		cancel()
		return err
	}
	// One private cache per connection session. sing-box keeps Fake-IP in
	// shared buckets. Rotate cache IDs so selector choices never carry over.
	generation := hex.EncodeToString(nonce[:])
	cacheDir := e.cacheDir
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "veyra-core-"+generation)
		if err = api.PreparePrivateDir(cacheDir); err != nil {
			cancel()
			return err
		}

		defer func() {
			if e.cacheDir != cacheDir {
				_ = os.RemoveAll(cacheDir)
			}
		}()
		path := filepath.Join(cacheDir, "cache.db")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			cancel()
			return err
		}
		if err = file.Close(); err != nil {
			cancel()
			return err
		}
		if err = api.SecurePrivateFile(path); err != nil {
			cancel()
			return err
		}
	}
	cacheFile := filepath.Join(cacheDir, "cache.db")
	opts.Experimental = &option.ExperimentalOptions{CacheFile: &option.CacheFileOptions{Enabled: true, Path: cacheFile, CacheID: generation, StoreFakeIP: true}, ClashAPI: &option.ClashAPIOptions{}}
	if opts.Log == nil {
		opts.Log = &option.LogOptions{Level: "info"}
	}
	opts.Log.Output = os.DevNull // never retain raw logs; user gets the classified callback
	inst, err := box.New(box.Options{
		Context:           runCtx,
		Options:           opts,
		PlatformLogWriter: platformDiagnostics{sink: e.logSink},
	})
	if err != nil {
		cancel()
		return fmt.Errorf("sing-box create: %w", err)
	}

	if router := inst.Router(); router != nil {
		router.AppendTracker(e.tracker)
	}

	if beforeSwap != nil {
		if err := beforeSwap(); err != nil {
			_ = inst.Close()
			cancel()
			return err
		}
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
		e.configJSON = nil
		// Existing streams belong to the old instance. Clear its tracking records
		// before the new listener starts accepting connections.
		e.tracker.closeAll()
	}

	if err := inst.Start(); err != nil {
		_ = inst.Close()
		cancel()
		return fmt.Errorf("sing-box start: %w", err)
	}

	e.instance = inst
	e.cacheDir = cacheDir
	e.listPaths = make(map[string]string)
	if opts.Route != nil {
		for _, set := range opts.Route.RuleSet {
			for _, tag := range set.Tag {
				e.listPaths[tag] = set.LocalOptions.Path
			}
		}
	}
	e.dnsTags = make(map[string]bool)
	if opts.DNS != nil {
		for _, server := range opts.DNS.Servers {
			e.dnsTags[server.Tag] = true
		}
	}

	e.cancel = cancel
	e.running = true
	e.configJSON = append([]byte(nil), rawJSON...)
	e.started = time.Now()
	e.emitLog("info", "sing-box 核心已启动")
	return nil
}

func (e *Engine) emitLog(level, message string) {
	if e.logSink != nil {
		e.logSink(level, message)
	}
}

// Status polling only needs the approved list paths and active resolver
// tags. Avoid copying and reparsing the entire credential-bearing JSON.
func (e *Engine) RuleSetPaths() map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running {
		return nil
	}
	return maps.Clone(e.listPaths)
}
func (e *Engine) UsesResolver(tag string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running && e.dnsTags[tag]
}

// CurrentConfig copies the last successfully applied configuration; callers
// must not expose it, as it can contain node credentials.
func (e *Engine) CurrentConfig() []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running {
		return nil
	}
	return append([]byte(nil), e.configJSON...)
}

// Reload atomically replaces the running sing-box instance with a new configuration.
func (e *Engine) Reload(ctx context.Context, rawJSON []byte) error {
	e.emitLog("info", "正在热重载 sing-box 核心配置")
	return e.Start(ctx, rawJSON)
}

// Stop terminates the running sing-box instance and releases all sockets.
func (e *Engine) Stop() error {
	e.lifecycle.Lock()
	defer e.lifecycle.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()

	var err error
	if e.instance != nil {
		err = e.instance.Close()
	}
	if e.cacheDir != "" {
		_ = os.RemoveAll(e.cacheDir)
		e.cacheDir = ""
		e.listPaths = nil
		e.dnsTags = nil
	}
	if e.cancel != nil {
		e.cancel()
	}
	e.instance = nil
	e.cancel = nil
	e.running = false
	e.configJSON = nil
	e.tracker.closeAll()
	e.emitLog("info", "sing-box 核心已停止")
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

// Connections returns a snapshot of all currently active routed connections.
func (e *Engine) Connections() []ActiveConnection {
	return e.tracker.snapshot()
}

// CloseConnection forcibly terminates an active connection by ID.
func (e *Engine) CloseConnection(id string) bool {
	return e.tracker.closeByID(id)
}

// ResetStats zeroes the traffic counters.
func (e *Engine) ResetStats() {
	e.tracker.up.Store(0)
	e.tracker.down.Store(0)
}

type connRecord struct {
	id            string
	network       string
	host          string
	domain        string
	destinationIP string
	processPath   string
	processName   string
	inbound       string
	outbound      string
	rule          string
	startedAt     int64
	up            atomic.Int64
	down          atomic.Int64
	closeFn       func() error
}

type trafficTracker struct {
	up     atomic.Int64
	down   atomic.Int64
	active atomic.Int64
	nextID atomic.Uint64

	mu    sync.RWMutex
	conns map[string]*connRecord
}

func newTrafficTracker() *trafficTracker {
	return &trafficTracker{
		conns: make(map[string]*connRecord),
	}
}

func (t *trafficTracker) register(network string, meta adapter.InboundContext, rule adapter.Rule, outbound adapter.Outbound, closeFn func() error) *connRecord {
	id := "c-" + strconv.FormatUint(t.nextID.Add(1), 10)
	host := meta.Destination.String()
	if meta.Domain != "" {
		if meta.Destination.Port > 0 {
			host = fmt.Sprintf("%s:%d", meta.Domain, meta.Destination.Port)
		} else {
			host = meta.Domain
		}
	}
	domain := meta.Domain
	if domain == "" {
		domain = meta.Destination.Fqdn
	}
	destinationIP := ""
	if meta.Destination.Addr.IsValid() {
		destinationIP = meta.Destination.Addr.Unmap().String()
	}
	var processPath, processName string
	if meta.ProcessInfo != nil && meta.ProcessInfo.ProcessPath != "" {
		processPath = meta.ProcessInfo.ProcessPath
		processName = filepath.Base(processPath)
	}
	inTag := meta.Inbound
	if inTag == "" {
		inTag = "mixed-in"
	}
	outTag := "proxy"
	if outbound != nil && outbound.Tag() != "" {
		outTag = outbound.Tag()
	}
	ruleDesc := "final"
	if rule != nil {
		if s := rule.String(); s != "" {
			ruleDesc = s
		}
	}
	rec := &connRecord{
		id:            id,
		network:       network,
		host:          host,
		domain:        domain,
		destinationIP: destinationIP,
		processPath:   processPath,
		processName:   processName,
		inbound:       inTag,
		outbound:      outTag,
		rule:          ruleDesc,
		startedAt:     time.Now().Unix(),
		closeFn:       closeFn,
	}
	t.mu.Lock()
	t.conns[id] = rec
	t.active.Add(1)
	t.mu.Unlock()
	return rec
}

func (t *trafficTracker) unregister(id string) {
	t.mu.Lock()
	_, exists := t.conns[id]
	if exists {
		delete(t.conns, id)
		t.active.Add(-1)
	}
	t.mu.Unlock()
}

func (t *trafficTracker) snapshot() []ActiveConnection {
	t.mu.RLock()
	out := make([]ActiveConnection, 0, len(t.conns))
	for _, rec := range t.conns {
		out = append(out, ActiveConnection{
			ID:            rec.id,
			Network:       rec.network,
			Host:          rec.host,
			Domain:        rec.domain,
			DestinationIP: rec.destinationIP,
			ProcessPath:   rec.processPath,
			ProcessName:   rec.processName,
			Inbound:       rec.inbound,
			Outbound:      rec.outbound,
			Rule:          rec.rule,
			UploadBytes:   rec.up.Load(),
			DownloadBytes: rec.down.Load(),
			StartedAt:     rec.startedAt,
		})
	}
	t.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func (t *trafficTracker) closeByID(id string) bool {
	t.mu.RLock()
	rec := t.conns[id]
	t.mu.RUnlock()
	if rec == nil {
		return false
	}
	if rec.closeFn != nil {
		_ = rec.closeFn()
	}
	t.unregister(id)
	return true
}

func (t *trafficTracker) closeAll() {
	t.mu.Lock()
	recs := make([]*connRecord, 0, len(t.conns))
	for _, rec := range t.conns {
		recs = append(recs, rec)
	}
	t.conns = make(map[string]*connRecord)
	t.active.Store(0)
	t.mu.Unlock()
	for _, rec := range recs {
		if rec.closeFn != nil {
			_ = rec.closeFn()
		}
	}
}

func (t *trafficTracker) RoutedConnection(_ context.Context, conn net.Conn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchedOutbound adapter.Outbound) net.Conn {
	tc := &trackedConn{Conn: conn, tracker: t}
	tc.rec = t.register("TCP", metadata, matchedRule, matchedOutbound, conn.Close)
	return tc
}

func (t *trafficTracker) RoutedPacketConnection(_ context.Context, conn N.PacketConn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchedOutbound adapter.Outbound) N.PacketConn {
	tc := &trackedPacketConn{PacketConn: conn, tracker: t}
	tc.rec = t.register("UDP", metadata, matchedRule, matchedOutbound, conn.Close)
	return tc
}

type trackedConn struct {
	net.Conn
	tracker *trafficTracker
	rec     *connRecord
	closed  atomic.Bool
}

// Preserve the protocol's lazy handshake hooks. Embedding net.Conn alone
// hides these optional interfaces from sing-box's connection manager.
func (c *trackedConn) ConnHandshakeSuccess(outbound net.Conn) error {
	return N.ReportConnHandshakeSuccess(c.Conn, outbound)
}
func (c *trackedConn) HandshakeFailure(err error) error {
	if h, ok := common.Cast[N.HandshakeFailure](c.Conn); ok {
		return h.HandshakeFailure(err)
	}
	return nil
}
func (c *trackedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.tracker.up.Add(int64(n))
		c.rec.up.Add(int64(n))
	}
	return n, err
}

func (c *trackedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.tracker.down.Add(int64(n))
		c.rec.down.Add(int64(n))
	}
	return n, err
}

func (c *trackedConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.tracker.unregister(c.rec.id)
	}
	return c.Conn.Close()
}

type trackedPacketConn struct {
	N.PacketConn
	tracker *trafficTracker
	rec     *connRecord
	closed  atomic.Bool
}

func (c *trackedPacketConn) PacketConnHandshakeSuccess(outbound net.PacketConn) error {
	return N.ReportPacketConnHandshakeSuccess(c.PacketConn, outbound)
}
func (c *trackedPacketConn) HandshakeFailure(err error) error {
	if h, ok := common.Cast[N.HandshakeFailure](c.PacketConn); ok {
		return h.HandshakeFailure(err)
	}
	return nil
}
func (c *trackedPacketConn) ReadPacket(buffer *buf.Buffer) (M.Socksaddr, error) {
	dest, err := c.PacketConn.ReadPacket(buffer)
	if err == nil && buffer.Len() > 0 {
		n := int64(buffer.Len())
		c.tracker.up.Add(n)
		c.rec.up.Add(n)
	}
	return dest, err
}

func (c *trackedPacketConn) WritePacket(buffer *buf.Buffer, destination M.Socksaddr) error {
	n := buffer.Len()
	err := c.PacketConn.WritePacket(buffer, destination)
	if err == nil && n > 0 {
		c.tracker.down.Add(int64(n))
		c.rec.down.Add(int64(n))
	}
	return err
}

func (c *trackedPacketConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.tracker.unregister(c.rec.id)
	}
	return c.PacketConn.Close()
}

// Assert the optional handshake interfaces against the pinned sing API.
// PacketConnHandshakeSuccess takes net.PacketConn, not sing's PacketConn.
var (
	_ N.ConnHandshakeSuccess       = (*trackedConn)(nil)
	_ N.HandshakeFailure           = (*trackedConn)(nil)
	_ N.PacketConnHandshakeSuccess = (*trackedPacketConn)(nil)
	_ N.HandshakeFailure           = (*trackedPacketConn)(nil)
	_ option.Options
)
