package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/core/connection"
	"veyra/internal/core/drivers/xray"
	"veyra/internal/core/external"
	"veyra/internal/core/manager"
	"veyra/internal/core/rulesets"
	"veyra/internal/core/singbox"
	"veyra/internal/localdns"
	"veyra/internal/parser"
	"veyra/internal/platform/egress"
	"veyra/internal/platform/sysproxy"
	platformtun "veyra/internal/platform/tun"
	"veyra/internal/storage"
	"veyra/internal/tunname"
)

const maxLogRingSize = 5000

type Options struct {
	RuleDirectory string
	Endpoint  api.Endpoint
	DBPath    string
	SysProxy  sysproxy.Manager
	StatsTick time.Duration
	// Test-only injection of trusted local HTTPS fixtures. Production always uses system roots.
	connectionProbe func(context.Context, connection.Endpoint, string, time.Duration) (int, error)
}

type subscriber struct {
	req api.EventSubReq
	ch  chan api.DaemonEvent
}

type Daemon struct {
	lists listCache
	opts     Options
	repo     *storage.Repository
	engine   *singbox.Engine
	external *external.Supervisor
	cores    *manager.Manager
	sysproxy sysproxy.Manager
	token    string
	connection connection.Manager
	xrayProbeSlots chan struct{}
	policyXrays policyRelays
	profileXray *external.Supervisor // writes hold policyMu and mu, status reads hold mu
	realityFailures atomic.Uint64

	policyMu      sync.Mutex // serializes start/stop and policy application
	mu            sync.RWMutex
	activeProfile *storage.Profile
	activeRouting *storage.RoutingProfile
	tunEnabled    bool
	lanVerified   bool
	tunState      string
	tunSession    *managedTUNSession // policyMu owned
	killSwitch    bool
	lastUpBytes   int64
	lastDownBytes int64
	upRateBps     int64
	downRateBps   int64

	logMu        sync.RWMutex
	logRing      []api.LogEntry
	subRefreshMu sync.Mutex
	subInFlight  map[int64]bool
	subAttempt   map[int64]time.Time

	subMu       sync.RWMutex
	subscribers map[*subscriber]struct{}

	srv      *http.Server
	listener net.Listener
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func New(ctx context.Context, opts Options) (*Daemon, error) {
	if opts.Endpoint.Address == "" {
		opts.Endpoint = api.DefaultEndpoint(opts.Endpoint.DataDir)
	}
	if opts.DBPath == "" {
		opts.DBPath = filepath.Join(opts.Endpoint.DataDir, "veyra.db")
	}
	if opts.SysProxy == nil {
		opts.SysProxy = sysproxy.NewSystemManager()
	}
	if opts.StatsTick <= 0 {
		opts.StatsTick = time.Second
	}

	if opts.DBPath != ":memory:" {
		if err := api.PreparePrivateDir(filepath.Dir(opts.DBPath)); err != nil {
			return nil, fmt.Errorf("daemon prepare private storage: %w", err)
		}
		// Establish private file permissions before SQLite creates any credential records.
		f, err := os.OpenFile(opts.DBPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			if err := f.Close(); err != nil {
				return nil, err
			}
		} else if !os.IsExist(err) {
			return nil, err
		}
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if err := api.SecurePrivateFile(opts.DBPath + suffix); err != nil {
				return nil, fmt.Errorf("daemon secure storage: %w", err)
			}
		}
	}
	repo, err := storage.Open(ctx, opts.DBPath)
	if err != nil {
		return nil, fmt.Errorf("daemon open storage: %w", err)
	}

	d := &Daemon{
		opts:        opts,
		repo:        repo,
		sysproxy:    opts.SysProxy,
		logRing:     make([]api.LogEntry, 0, 256),
		tunState:    "off",
		subscribers: make(map[*subscriber]struct{}),
	}
	d.xrayProbeSlots = make(chan struct{}, 2)
	d.engine = singbox.NewEngine(func(level, msg string) {
		if msg == singbox.RealityVerificationFailed {
			d.realityFailures.Add(1)
		}
		d.appendLog(level, "sing-box", msg)
	})
	d.cores = manager.New(filepath.Join(opts.Endpoint.DataDir, "cores"))
	d.external = external.New(filepath.Join(opts.Endpoint.DataDir, "core-sessions"), d.externalExited)
	d.appendLog("info", "daemon", "Velora 核心守护进程已初始化")
	return d, nil
}

func (d *Daemon) Token() string   { return d.token }
func (d *Daemon) Address() string { return d.opts.Endpoint.Address }

func (d *Daemon) Start(ctx context.Context) error {
	ln, err := api.Listen(d.opts.Endpoint.Address)
	if err != nil {
		_ = d.repo.Close()
		return err
	}
	// Claim the endpoint before rotating the token so a second daemon cannot
	// invalidate an existing owner's credentials.
	token, err := api.GenerateAndWriteToken(d.opts.Endpoint.TokenPath)
	if err != nil {
		_ = ln.Close()
		_ = d.repo.Close()
		return fmt.Errorf("daemon generate token: %w", err)
	}
	d.token = token
	d.listener = ln
	// Only the endpoint owner may recover a previous daemon's OS changes.
	// Leave IPC available on failure so Stop can retry a transient error.
	if proxy, ok := d.sysproxy.(sysproxy.Recoverable); ok {
		if err := proxy.Recover(d.opts.Endpoint.DataDir); err != nil {
			d.appendLog("error", "sysproxy", "启动时未能确认系统代理恢复，请检查系统设置并重试停止内核："+err.Error())
		}
	}
	// Recover interrupted local encrypted backup restoration before accepting any IPC.
	if err := d.recoverBackupRestore(ctx); err != nil {
		_ = ln.Close()
		_ = d.repo.Close()
		return fmt.Errorf("recover backup restore: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	d.cancel = cancel
	d.startRuleSets(runCtx)

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", d.handleStatus)
	mux.HandleFunc("/v1/backup/list", d.handleBackupList)
	mux.HandleFunc("/v1/backup/create", d.handleBackupCreate)
	mux.HandleFunc("/v1/backup/preview", d.handleBackupPreview)
	mux.HandleFunc("/v1/backup/restore", d.handleBackupRestore)
	mux.HandleFunc("/v1/cores", d.handleManagedCatalog)
	mux.HandleFunc("/v1/cores/check", d.handleManagedCheck)
	mux.HandleFunc("/v1/cores/install", d.handleManagedInstall)
	mux.HandleFunc("/v1/cores/config", d.handleManagedConfig)
	mux.HandleFunc("/v1/cores/start", d.handleManagedStart)
	mux.HandleFunc("/v1/cores/mode", d.handleManagedMode)
	mux.HandleFunc("/v1/cores/rules", d.handleManagedRules)
	mux.HandleFunc("/v1/core/start", d.handleStartProfile)
	mux.HandleFunc("/v1/core/stop", d.handleStopCore)
	mux.HandleFunc("/v1/core/check", d.handleCheckConnection)
	mux.HandleFunc("/v1/proxy/mode", d.handleProxyMode)
	mux.HandleFunc("/v1/groups", d.handleGroups)
	mux.HandleFunc("/v1/groups/update", d.handleUpdateSubscription)
	mux.HandleFunc("/v1/profiles", d.handleProfiles)
	mux.HandleFunc("/v1/profiles/save", d.handleSaveProfile)
	mux.HandleFunc("POST /v1/profiles/favorite", d.handleFavorite)
	mux.HandleFunc("/v1/profiles/import", d.handleImport)
	mux.HandleFunc("/v1/profiles/ping", d.handlePingProfiles)
	mux.HandleFunc("/v1/routing", d.handleRouting)
	mux.HandleFunc("/v1/policy", d.handlePolicy)
	mux.HandleFunc("POST /v1/policy/connection", d.handlePolicy)
	mux.HandleFunc("/v1/routing/rules", d.handleRoutingRules)
	mux.HandleFunc("/v1/routing/test", d.handleTestRule)
	mux.HandleFunc("/v1/routing/sets", d.handleRuleSets)
	mux.HandleFunc("/v1/routing/preview", d.handlePreviewRouting)
	mux.HandleFunc("/v1/connections", d.handleConnections)
	mux.HandleFunc("/v1/tools/warp", d.handleScanWARP)
	mux.HandleFunc("/v1/tools/check", d.handleCheckServices)
	mux.HandleFunc("/v1/settings", d.handleSettings)
	mux.HandleFunc("/v1/logs", d.handleLogs)
	mux.HandleFunc("/v1/events", d.handleEvents)

	d.srv = &http.Server{
		Handler:           d.authMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	d.wg.Add(4)
	go func() {
		defer d.wg.Done()
		_ = d.srv.Serve(ln)
	}()
	go func() {
		defer d.wg.Done()
		d.trafficLoop(runCtx)
	}()
	go func() { defer d.wg.Done(); d.watchTUN(runCtx) }()
	go func() { defer d.wg.Done(); d.subscriptionLoop(runCtx) }()
	return nil
}

func (d *Daemon) Shutdown(ctx context.Context) error {
	if d.cancel != nil {
		d.cancel()
	}
	d.policyMu.Lock()
	proxyErr := d.sysproxy.Restore()
	engineErr := errors.Join(d.stopEmbeddedAndRestoreTUN(), d.external.Stop())
	d.policyMu.Unlock()
	var serverErr error
	if d.srv != nil {
		serverErr = d.srv.Shutdown(ctx)
	}
	d.wg.Wait()
	return errors.Join(proxyErr, engineErr, serverErr, d.repo.Close())
}

func (d *Daemon) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		got := strings.TrimPrefix(auth, "Bearer ")
		if auth == "" || got == auth || !api.ConstantTimeTokenMatch(got, d.token) {
			writeError(w, http.StatusUnauthorized, "unauthorized IPC request")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		next.ServeHTTP(w, r)
	})
}

func (d *Daemon) appendLog(level, source, msg string) {
	entry := api.LogEntry{
		Timestamp: time.Now().Unix(),
		Level:     strings.ToLower(level),
		Source:    source,
		Message:   msg,
	}
	d.logMu.Lock()
	if len(d.logRing) >= maxLogRingSize {
		copy(d.logRing, d.logRing[1:])
		d.logRing[len(d.logRing)-1] = entry
	} else {
		d.logRing = append(d.logRing, entry)
	}
	d.logMu.Unlock()

	d.broadcast(api.DaemonEvent{
		Type: "log",
		Log:  &entry,
	}, func(sub *subscriber) bool {
		return sub.req.IncludeLogs
	})
}

func (d *Daemon) broadcast(ev api.DaemonEvent, filter func(*subscriber) bool) {
	d.subMu.RLock()
	defer d.subMu.RUnlock()
	for sub := range d.subscribers {
		if filter != nil && !filter(sub) {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

func (d *Daemon) trafficLoop(ctx context.Context) {
	ticker := time.NewTicker(d.opts.StatsTick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !d.hasTrafficSubscriber() {
				continue
			}
			stats := d.engine.Stats()
			if native := d.external.State(); native.Kind != "" {
				if !native.Running || !native.StatsAvailable {
					continue
				}
				readCtx, cancel := context.WithTimeout(ctx, time.Second)
				var err error
				stats, err = d.external.Stats(readCtx)
				cancel()
				if err != nil {
					continue
				}
			}
			d.mu.Lock()
			upDelta := stats.UploadBytes - d.lastUpBytes
			downDelta := stats.DownloadBytes - d.lastDownBytes
			if upDelta < 0 {
				upDelta = 0
			}
			if downDelta < 0 {
				downDelta = 0
			}
			d.lastUpBytes = stats.UploadBytes
			d.lastDownBytes = stats.DownloadBytes
			d.upRateBps = upDelta
			d.downRateBps = downDelta
			d.mu.Unlock()

			tick := api.TrafficTick{
				Timestamp:       time.Now().Unix(),
				UploadRateBps:   upDelta,
				DownloadRateBps: downDelta,
				UploadBytes:     stats.UploadBytes,
				DownloadBytes:   stats.DownloadBytes,
				ActiveConns:     stats.ActiveConns,
			}
			d.broadcast(api.DaemonEvent{
				Type:    "traffic",
				Traffic: &tick,
			}, func(sub *subscriber) bool {
				return sub.req.IncludeTrafficStats
			})
		}
	}
}

func (d *Daemon) hasTrafficSubscriber() bool {
	d.subMu.RLock()
	defer d.subMu.RUnlock()
	for sub := range d.subscribers {
		if sub.req.IncludeTrafficStats {
			return true
		}
	}
	return false
}

func (d *Daemon) currentStatus(ctx context.Context) api.RuntimeStatus {
	settings, _ := d.repo.LoadSettings(ctx)
	stats := d.engine.Stats()
	native := d.external.State()
	statsOK := true
	if native.Kind != "" {
		stats = singbox.TrafficStats{}
		statsOK = false
		if native.Running && native.StatsAvailable {
			readCtx, cancel := context.WithTimeout(ctx, time.Second)
			var err error
			stats, err = d.external.Stats(readCtx)
			cancel()
			statsOK = err == nil
		}
	}
	proxyCfg := d.sysproxy.Current()
	_, generation, _ := d.connectionEndpoint(settings)
	evidence := d.connection.Status(generation)

	d.mu.RLock()
	defer d.mu.RUnlock()

	st := api.RuntimeStatus{
		RuleSets: d.ruleSetStatus(),
		Running:     d.engine.Running(),
		ConnectivityState: evidence.State, ConnectivityCheckedAt: evidence.CheckedAt, ConnectivityLatencyMs: evidence.LatencyMS, ConnectivityDetail: evidence.Detail,
		SystemProxy: proxyCfg.Enabled,
		TUNEnabled:  d.tunEnabled && d.engine.Running(),
		TUNOnConnect: settings.TUNOnConnect,
		TUNState:    d.tunState,
		WindowsTUNAccess: platformtun.WindowsAccess(),
		KillSwitch:  d.killSwitch,
		AllowLAN:    d.lanVerified && settings.AllowLAN && d.engine.Running(),
		MixedPort:   settings.MixedPort,
		CoreType:    "sing-box", CoreVersion: EmbeddedVersion(), CoreStatsAvailable: true, CoreConnectionAvailable: true, CoreModesAvailable: true,
		UploadBytes:     stats.UploadBytes,
		DownloadBytes:   stats.DownloadBytes,
		UploadRateBps:   d.upRateBps,
		DownloadRateBps: d.downRateBps,
		ActiveConns:     stats.ActiveConns,
	}
	if st.Running {
		st.StartedAt = d.engine.StartedAt().Unix()
		if len(d.policyXrays) > 0 {
			st.TransportCore = "xray"
			st.XrayTUNBlock = d.policyXrays.tunBlock()
		}
		if d.profileXray != nil {
			if transport := d.profileXray.State(); transport.Running {
				st.TransportCore = transport.Kind
				if st.XrayTUNBlock == "" {
					st.XrayTUNBlock = xrayTUNBlock(d.activeProfile, d.profileXray.ProfileInterface())
				}
			}
		}
	}
	if st.Running && d.activeProfile != nil {
		st.ActiveProfileID = d.activeProfile.ID
		st.ActiveName = d.activeProfile.Name
		st.ActiveProtocol = d.activeProfile.Protocol
		st.ActiveAddress = fmt.Sprintf("%s:%d", d.activeProfile.Address, d.activeProfile.Port)
		st.ActiveLatencyMs = d.activeProfile.LatencyMs
	}
	if st.Running && d.activeRouting != nil {
		st.ActiveRoutingID = d.activeRouting.ID
		st.RoutingName = d.activeRouting.Name
	} else {
		st.ActiveRoutingID = settings.ActiveRoutingID
		if rp, err := d.repo.GetRoutingProfile(ctx, settings.ActiveRoutingID); err == nil {
			st.RoutingName = rp.Name
		}
	}
	if native.Kind != "" {
		st.CoreType = native.Kind
		st.CoreExternal = true
		st.CoreVersion = native.Version
		st.Running = native.Running
		st.MixedPort = native.Port
		st.CoreMode = native.Mode
		st.CoreModesAvailable = native.ModesAvailable
		st.CoreStatsAvailable = statsOK
		st.CoreConnectionAvailable = native.StatsAvailable && native.Running
		st.ActiveProfileID = 0
		st.ActiveName = native.Kind + " " + native.Version
		st.ActiveProtocol = ""
		st.ActiveAddress = ""
		st.ActiveLatencyMs = 0
		st.ActiveRoutingID = 0
		st.RoutingName = native.Mode
		st.StartedAt = 0
		if native.Running {
			st.StartedAt = native.StartedAt.Unix()
		}
		if !statsOK {
			st.UploadRateBps = 0
			st.DownloadRateBps = 0
		}
	}
	return st
}

func (d *Daemon) emitStatus(ctx context.Context) {
	st := d.currentStatus(ctx)
	d.broadcast(api.DaemonEvent{
		Type:   "status",
		Status: &st,
	}, nil)
}

func (d *Daemon) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, d.currentStatus(r.Context()))
}

func (d *Daemon) handleStartProfile(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if err := d.ensureBackupRecovered(r.Context()); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if d.external.State().Kind != "" {
		d.appendLog("warn", "core", "请先停止独立内核再使用内嵌节点")
		writeError(w, http.StatusConflict, "请先停止独立内核再使用内嵌节点")
		return
	}
	var req api.StartProfileReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ctx := r.Context()
	profile, err := d.repo.GetProfile(ctx, req.ProfileID)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("profile %d not found", req.ProfileID))
		return
	}
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	routingID := req.RoutingProfileID
	if routingID <= 0 {
		routingID = settings.ActiveRoutingID
	}
	var (
		rp    *storage.RoutingProfile
		rules []storage.RoutingRule
	)
	if routingID > 0 {
		if foundRP, err := d.repo.GetRoutingProfile(ctx, routingID); err == nil {
			rp = foundRP
			rules, _ = d.repo.ListRoutingRules(ctx, rp.ID)
		}
	}

	policy, allProfiles, err := d.readPolicyInput(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if d.opts.RuleDirectory != "" && builder.PresetLists(rp) && d.lists.active.Load() == nil {
		writeError(w, 409, "本地规则集尚未就绪，请在路由规则页查看下载进度或重试。")
		return
	}
	mode := activationMode{preserveProxy: req.PreserveProxyMode}
	if !d.engine.Running() {
		// A saved preference applies only to an explicit desktop connection.
		// Node changes and routing reloads keep the live session's actual mode.
		mode.startTUN = req.UseTUNPreference && settings.TUNOnConnect && !mode.preserveProxy
		if mode.startTUN {
			if d.tunSession != nil || d.sysproxy.Current().Enabled {
				writeError(w, 409, "请先恢复上次连接的系统代理和 TUN 路由")
				return
			}
			if err := tunAccess(settings); err != nil {
				writeError(w, 409, err.Error())
				return
			}
		}
		if err := checkMixedPort(settings); err != nil {
			d.appendLog("warn", "connection", err.Error())
			writeError(w, 409, err.Error())
			return
		}
	}
	var relay *external.Supervisor
	if xray.UsesRelay(*profile, settings.XrayInterface) {
		if d.tunSession != nil || mode.startTUN {
			if reason := xrayTUNBlock(profile, settings.XrayInterface); reason != "" {
				writeError(w, 409, reason)
				return
			}
		}
		relay = d.primaryRelay().reusable(*profile, settings.XrayInterface)
		if relay == nil {
			relay = d.policyXrays[profile.ID].reusable(*profile, settings.XrayInterface)
		}
		if relay == nil {
			relay, err = d.startXrayRelay(ctx, *profile, settings, d.profileXrayExited)
			if err != nil {
				writeError(w, 400, err.Error())
				return
			}
			// Reused sessions already belong to the previous state on rollback.
			defer func() {
				if d.profileXray != relay {
					_ = relay.Stop()
				}
			}()
		}
	}
	allProfiles, finishMembers, err := d.stageWithPrimary(ctx, settings, policy, allProfiles, !directRouting(rp), policyRelay{*profile, relay})
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	defer finishMembers(false)
	rawJSON, err := buildWithTransport(builder.BuildInput{
		Profile:        profile,
		RoutingProfile: rp,
		RoutingRules:   rules,
		RuleSets:       d.lists.active.Load(),
		Settings:       settings,
		Policy:         policy,
		PolicyProfiles: allProfiles,
	}, relay)
	if err != nil {
		reason := singbox.DiagnosticReason(err.Error())
		d.appendLog("error", "core", "节点配置校验失败："+reason)
		writeError(w, http.StatusBadRequest, reason)
		return
	}

	if code, err := d.activateEmbedded(ctx, profile, rp, settings, mode, rawJSON, relay, finishMembers); err != nil {
		d.appendLog("error", "connection", err.Error())
		d.emitStatus(ctx)
		writeError(w, code, err.Error())
		return
	}
	d.emitStatus(ctx)
	writeJSON(w, http.StatusOK, d.currentStatus(ctx))
}

func (d *Daemon) handleStopCore(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := d.sysproxy.Restore(); err != nil {
		// Stopping a still-configured proxy may leave the machine offline.
		// Keep the core available and let the caller retry restoration.
		d.appendLog("error", "sysproxy", "恢复系统代理失败，核心未停止")
		d.emitStatus(r.Context())
		writeError(w, http.StatusInternalServerError, "恢复系统代理失败，核心未停止: "+err.Error())
		return
	}
	if err := errors.Join(d.stopEmbeddedAndRestoreTUN(), d.external.Stop()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	d.appendLog("info", "daemon", "已断开核心连接并恢复系统代理")
	d.emitStatus(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *Daemon) handleProxyMode(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.ProxyModeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// TUN needs its own recoverable transition, not a partially applied
	// multi-feature request.
	if (req.TUNEnabled != nil || req.TUNOnConnect != nil) &&
		(req.SystemProxy != nil || req.KillSwitch != nil || req.AllowLAN != nil || (req.TUNEnabled != nil && req.TUNOnConnect != nil)) {
		writeError(w, http.StatusBadRequest, "请独立切换 TUN 模式")
		return
	}
	if req.AllowLAN != nil {
		writeError(w, http.StatusBadRequest, "请停止核心，在连接设置配置并确认带认证的局域网共享")
		return
	}
	if req.KillSwitch != nil && *req.KillSwitch {
		writeError(w, http.StatusNotImplemented, "当前核心尚未实现系统级断网保护")
		return
	}
	ctx := r.Context()
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.TUNOnConnect != nil || req.TUNEnabled != nil {
		choice := req.TUNOnConnect
		if choice != nil {
			if d.engine.Running() || d.external.State().Kind != "" || d.tunSession != nil {
				writeError(w, 409, "当前连接状态已变化，请刷新后重试")
				return
			}
			if *choice && settings.AllowLAN {
				writeError(w, 409, "请先关闭局域网共享，再预选 TUN")
				return
			}
		} else {
			// Retrying route recovery is not a new user preference.
			if *req.TUNEnabled || d.tunVerified() {
				choice = req.TUNEnabled
			}
			if code, err := d.switchTUN(ctx, *req.TUNEnabled, settings); err != nil {
				d.appendLog("error", "tun", err.Error())
				d.emitStatus(ctx)
				writeError(w, code, err.Error())
				return
			}
		}
		if choice != nil && settings.TUNOnConnect != *choice {
			settings.TUNOnConnect = *choice
			if err := d.repo.SaveSettings(ctx, settings); err != nil {
				d.emitStatus(ctx)
				writeError(w, 500, "未能保存下次连接的 TUN 偏好，请核对当前状态")
				return
			}
		}
		d.emitStatus(ctx)
		writeJSON(w, http.StatusOK, d.currentStatus(ctx))
		return
	}
	if req.SystemProxy != nil {
		if *req.SystemProxy {
			if !d.engine.Running() && !d.external.State().Running {
				writeError(w, http.StatusConflict, "请先启动代理核心")
				return
			}
			if _, err := builder.SafeListenAddr(settings); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		var proxyErr error
		if *req.SystemProxy {
			host, port := settings.MixedListenAddr, settings.MixedPort
			if native := d.external.State(); native.Running {
				host = "127.0.0.1"
				port = native.Port
			}
			proxyErr = d.applyVerifiedSystemProxy(ctx, settings, sysproxy.Config{
				Enabled: true, Host: host, Port: port,
				Bypass: settings.SystemProxyBypass,
			})
		} else {
			// Restore only the manager's owned state, never blindly
			// disable a proxy set by another application.
			proxyErr = d.sysproxy.Restore()
		}
		if proxyErr != nil {
			d.emitStatus(ctx)
			writeError(w, http.StatusInternalServerError, proxyErr.Error())
			return
		}
		d.appendLog("info", "sysproxy", fmt.Sprintf("系统代理已切换为 %v (%s:%d)", *req.SystemProxy, settings.MixedListenAddr, settings.MixedPort))
	}

	d.mu.Lock()
	if req.KillSwitch != nil {
		d.killSwitch = *req.KillSwitch
		d.appendLog("info", "guard", fmt.Sprintf("断网保护状态变更为 %v", *req.KillSwitch))
	}
	d.mu.Unlock()

	d.emitStatus(ctx)
	writeJSON(w, http.StatusOK, d.currentStatus(ctx))
}

func (d *Daemon) handleGroups(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		d.policyMu.Lock()
		defer d.policyMu.Unlock()
	}
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		groups, err := d.repo.ListGroups(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, groups)
	case http.MethodPost:
		var g storage.Group
		if err := json.NewDecoder(r.Body).Decode(&g); err != nil {
			writeError(w, http.StatusBadRequest, "invalid group payload")
			return
		}
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" {
			writeError(w, http.StatusBadRequest, "分组名称不能为空")
			return
		}
		if g.SubURL != "" {
			u, e := url.Parse(strings.TrimSpace(g.SubURL))
			if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
				writeError(w, 400, "订阅地址必须是 HTTPS，且不能包含 URL 用户名密码")
				return
			}
			if g.SubAutoUpdateMin < 0 || g.SubAutoUpdateMin > 10080 {
				writeError(w, 400, "订阅间隔为 0 或 1–10080 分钟")
				return
			}
		} else {
			g.SubAutoUpdateMin = 0
			g.SubUseProxy = false
		}
		if g.SubURL != "" && g.Type == "" {
			g.Type = "subscription"
		}
		if g.ID > 0 {
			if err := d.repo.UpdateGroup(ctx, &g); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			d.appendLog("info", "groups", fmt.Sprintf("已更新分组 %q", g.Name))
			writeJSON(w, http.StatusOK, g)
			return
		}
		created, err := d.repo.CreateGroup(ctx, &g)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "groups", fmt.Sprintf("已创建分组 %q", created.Name))
		writeJSON(w, http.StatusOK, created)
	case http.MethodDelete:
		id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if id <= 0 {
			writeError(w, http.StatusBadRequest, "missing group id")
			return
		}
		groups, _ := d.repo.ListGroups(ctx)
		if len(groups) <= 1 {
			writeError(w, http.StatusBadRequest, "至少保留一个节点分组")
			return
		}
		protected, err := d.protectedProfileIDs(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		nodes, err := d.repo.ListProfiles(ctx, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, n := range nodes {
			if protected[n.ID] {
				writeError(w, http.StatusConflict, "分组含正在使用或被代理组引用的节点，请先解除引用")
				return
			}
		}
		if err := d.repo.DeleteGroup(ctx, id); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "group not found")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.reconcileActiveProfileSetting(ctx)
		d.appendLog("info", "groups", fmt.Sprintf("已删除分组 #%d", id))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *Daemon) handleProfiles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		var groupID int64
		if raw := r.URL.Query().Get("group_id"); raw != "" {
			groupID, _ = strconv.ParseInt(raw, 10, 64)
		}
		list, err := d.repo.ListProfiles(ctx, groupID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, list)
	case http.MethodDelete:
		id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if id <= 0 {
			writeError(w, http.StatusBadRequest, "missing profile id")
			return
		}
		d.policyMu.Lock()
		defer d.policyMu.Unlock()
		protected, err := d.protectedProfileIDs(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if protected[id] {
			writeError(w, http.StatusConflict, "节点正在使用或被代理组引用，请先解除引用")
			return
		}
		if err := d.repo.DeleteProfile(ctx, id); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "profile not found")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.reconcileActiveProfileSetting(ctx)
		d.appendLog("info", "profiles", fmt.Sprintf("已删除节点 #%d", id))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *Daemon) handleSaveProfile(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var p storage.Profile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid profile payload")
		return
	}
	ctx := r.Context()
	if p.GroupID <= 0 {
		groups, _ := d.repo.ListGroups(ctx)
		if len(groups) > 0 {
			p.GroupID = groups[0].ID
		}
	}
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Address) == "" || p.Port < 1 || p.Port > 65535 {
		writeError(w, 400, "节点名称、服务器地址或端口无效")
		return
	}
	if p.ID > 0 {
		previous, e := d.repo.GetProfile(ctx, p.ID)
		if e != nil {
			writeError(w, 404, "节点不存在")
			return
		}
		changed := p.Protocol != previous.Protocol || p.Address != previous.Address || p.Port != previous.Port || p.ConfigJSON != previous.ConfigJSON
		d.mu.RLock()
		active := d.activeProfile
		d.mu.RUnlock()
		if d.engine.Running() && active != nil && active.ID == p.ID && changed {
			writeError(w, 409, "请先停止当前节点再修改连接参数，避免实际运行配置不一致")
			return
		}
		if changed {
			var raw map[string]json.RawMessage
			if e = json.Unmarshal([]byte(p.ConfigJSON), &raw); e != nil || raw == nil {
				writeError(w, 400, "节点参数 JSON 必须为对象")
				return
			}
			delete(raw, "raw_uri")
			updated, e := json.Marshal(raw)
			if e != nil {
				writeError(w, 400, "节点参数无效")
				return
			}
			p.ConfigJSON = string(updated)
		}
	}
	settings, e := d.repo.LoadSettings(ctx)
	if e != nil {
		writeError(w, 500, "无法读取节点校验设置")
		return
	}
	raw, e := builder.Build(builder.BuildInput{Profile: &p, Settings: settings})
	if e == nil {
		_, e = builder.ParseAndValidate(ctx, raw)
	}
	if e != nil {
		msg := singbox.DiagnosticReason(e.Error())
		d.appendLog("error", "profiles", "节点参数校验失败："+msg)
		writeError(w, 400, msg)
		return
	}
	if p.ID > 0 {
		if err := d.repo.UpdateProfile(ctx, &p); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, p)
		return
	}
	created, err := d.repo.CreateProfile(ctx, &p)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, created)
}

// Validation matches the runtime certificate policy, so import cannot silently
// add a node that the current execution path will categorically reject.
func validateImportedProfiles(profiles []*storage.Profile, errs []error) ([]*storage.Profile, []error) {
	valid := make([]*storage.Profile, 0, len(profiles))
	for _, p := range profiles {
		cfg, err := parser.DecodeNodeConfig(p.ConfigJSON)
		if err != nil {
			errs = append(errs, errors.New("节点格式无效"))
			continue
		}
		if cfg.Insecure {
			errs = append(errs, errors.New("节点要求跳过 TLS 证书验证；当前安全模式不允许，请使用有效服务器证书"))
			continue
		}
		valid = append(valid, p)
	}
	return valid, errs
}

func (d *Daemon) handleImport(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.ImportReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid import body")
		return
	}
	ctx := r.Context()
	groupID := req.GroupID
	if groupID <= 0 {
		groups, _ := d.repo.ListGroups(ctx)
		if len(groups) > 0 {
			groupID = groups[0].ID
		}
	}

	parsed, errs := parser.ParseBatch(req.Content)
	parsed, errs = validateImportedProfiles(parsed, errs)
	res := api.ImportResult{}
	for _, e := range errs {
		res.Errors = append(res.Errors, e.Error())
	}
	for _, p := range parsed {
		p.GroupID = groupID
		created, err := d.repo.CreateProfile(ctx, p)
		if err != nil {
			res.Errors = append(res.Errors, "保存节点失败（请检查目标分组与本地存储）")
			continue
		}
		res.Imported = append(res.Imported, *created)
	}
	if len(res.Imported) == 0 {
		msg := "导入失败：没有可用节点"
		if len(res.Errors) > 0 {
			msg += "；" + res.Errors[0]
		}
		d.appendLog("error", "import", msg)
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	if len(res.Errors) > 0 {
		d.appendLog("warn", "import", fmt.Sprintf("导入 %d 个节点，%d 条失败：%s", len(res.Imported), len(res.Errors), res.Errors[0]))
	} else {
		d.appendLog("info", "import", fmt.Sprintf("已导入 %d 个节点", len(res.Imported)))
	}
	writeJSON(w, http.StatusOK, res)
}

func (d *Daemon) handlePingProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.PingReq
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	ctx := r.Context()

	var targets []storage.Profile
	if len(req.ProfileIDs) > 0 {
		for _, id := range req.ProfileIDs {
			if p, err := d.repo.GetProfile(ctx, id); err == nil {
				targets = append(targets, *p)
			}
		}
	} else {
		list, err := d.repo.ListProfiles(ctx, 0)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		targets = list
	}

	settings, e := d.repo.LoadSettings(ctx)
	if e != nil {
		writeError(w, 500, "无法读取测速设置")
		return
	}
	if len(targets) > 1000 {
		writeError(w, 400, "单次最多测试 1000 个节点，请分组测试")
		return
	}
	results := make([]api.PingResult, len(targets))
	sem := make(chan struct{}, settings.TestConcurrency)
	var wg sync.WaitGroup
	dialer := &net.Dialer{Timeout: time.Duration(settings.TestTimeoutSec) * time.Second}

	for i, p := range targets {
		wg.Add(1)
		go func(idx int, prof storage.Profile) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[idx] = api.PingResult{ProfileID: prof.ID, LatencyMs: -1, Error: "测试已取消"}
				return
			}
			defer func() { <-sem }()
			if e := ctx.Err(); e != nil {
				results[idx] = api.PingResult{ProfileID: prof.ID, LatencyMs: -1, Error: "测试已取消"}
				return
			}
			if xray.UsesRelay(prof, settings.XrayInterface) && settings.TestMode == "url" {
				ms, e := d.probeXrayRelay(ctx, prof, settings)
				results[idx] = api.PingResult{ProfileID: prof.ID, LatencyMs: ms}
				if e != nil { results[idx].Error = e.Error() }
				return
			}
			if e := builder.ValidateTransport(&prof); e != nil {
				results[idx] = api.PingResult{ProfileID: prof.ID, Error: singbox.DiagnosticReason(e.Error())}
				return
			}

			if settings.TestMode == "url" {
				ms, e := singbox.ProbeProfile(ctx, &prof, settings.TestURL, time.Duration(settings.TestTimeoutSec)*time.Second)
				results[idx] = api.PingResult{ProfileID: prof.ID, LatencyMs: ms}
				if e != nil {
					results[idx].Error = singbox.DiagnosticReason(e.Error())
				}
				return
			}
			switch strings.ToLower(prof.Protocol) {
			case "hy2", "hysteria2", "tuic":
				results[idx] = api.PingResult{ProfileID: prof.ID, LatencyMs: 0, Error: "QUIC 节点不适用 TCP 握手，请选择 URL 测试"}
				return
			}

			addr := net.JoinHostPort(prof.Address, strconv.Itoa(prof.Port))
			start := time.Now()
			conn, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				results[idx] = api.PingResult{
					ProfileID: prof.ID,
					LatencyMs: 0,
					Error:     singbox.DiagnosticReason(err.Error()),
				}
				return
			}
			_ = conn.Close()
			ms := int(time.Since(start).Milliseconds())
			if ms < 1 {
				ms = 1
			}
			results[idx] = api.PingResult{
				ProfileID: prof.ID,
				LatencyMs: ms,
			}
		}(i, p)
	}
	wg.Wait()

	okCount := 0
	for i, res := range results {
		prof := targets[i]
		if res.LatencyMs >= 0 && ctx.Err() == nil {
			_ = d.repo.SetLatencyIfUnchanged(ctx, prof, res.LatencyMs)
		}
		if res.LatencyMs > 0 {
			okCount++
		}
	}
	for _, r := range results {
		if r.Error != "" {
			d.appendLog("warn", "ping", fmt.Sprintf("节点 #%d 测速失败：%s", r.ProfileID, r.Error))
		}
	}
	d.appendLog("info", "ping", fmt.Sprintf("%s 测速完成：%d/%d 个节点响应", settings.TestMode, okCount, len(results)))
	writeJSON(w, http.StatusOK, results)
}

func (d *Daemon) handleRouting(w http.ResponseWriter, r *http.Request) {
	list, err := d.repo.ListRoutingProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (d *Daemon) reloadRunningRoutingRules(ctx context.Context, changedRoutingID int64) {
	if !d.engine.Running() || d.external.State().Kind != "" {
		return
	}
	d.mu.RLock()
	activeProf, activeRoute := d.activeProfile, d.activeRouting
	d.mu.RUnlock()
	if activeProf == nil || activeRoute == nil || (changedRoutingID > 0 && activeRoute.ID != changedRoutingID) {
		return
	}
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		return
	}
	rules, err := d.repo.ListRoutingRules(ctx, activeRoute.ID)
	if err != nil {
		return
	}
	policy, allProfiles, err := d.readPolicyInput(ctx)
	if err != nil {
		return
	}
	allProfiles, finishMembers, err := d.stageMembers(ctx, settings, policy, allProfiles, !directRouting(activeRoute))
	if err != nil {
		d.appendLog("warn", "routing", "未能准备代理组传输，将在下次重连时生效")
		return
	}
	defer finishMembers(false)
	rawJSON, err := buildWithTransport(builder.BuildInput{
		Profile:        activeProf,
		RoutingProfile: activeRoute,
		RoutingRules:   rules,
		RuleSets:       d.lists.active.Load(),
		Settings:       settings,
		Policy:         policy,
		PolicyProfiles: allProfiles,
	}, d.profileXray)
	if err != nil {
		d.appendLog("warn", "routing", "路由规则已保存，但在线编译未通过："+singbox.DiagnosticReason(err.Error()))
		return
	}
	if _, err := d.activateEmbedded(ctx, activeProf, activeRoute, settings, activationMode{preserveProxy: true}, rawJSON, d.profileXray, finishMembers); err != nil {
		d.appendLog("warn", "routing", "路由规则已保存，将在下次重连时生效："+err.Error())
		return
	}
	d.emitStatus(ctx)
}

func (d *Daemon) handleRoutingRules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method != http.MethodGet {
		d.policyMu.Lock()
		defer d.policyMu.Unlock()
	}
	switch r.Method {
	case http.MethodGet:
		rid, _ := strconv.ParseInt(r.URL.Query().Get("routing_profile_id"), 10, 64)
		if rid <= 0 {
			settings, _ := d.repo.LoadSettings(ctx)
			rid = settings.ActiveRoutingID
		}
		rules, err := d.repo.ListRoutingRules(ctx, rid)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, rules)
	case http.MethodPost:
		var rule storage.RoutingRule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			writeError(w, http.StatusBadRequest, "invalid rule payload")
			return
		}
		if rule.RoutingProfileID <= 0 {
			settings, _ := d.repo.LoadSettings(ctx)
			rule.RoutingProfileID = settings.ActiveRoutingID
		}
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.Name == "" {
			writeError(w, http.StatusBadRequest, "规则名称不能为空")
			return
		}
		conditions, err := rule.ParseConditions()
		if err != nil {
			writeError(w, 400, "规则条件格式无效")
			return
		}
		for _, tag := range conditions.RuleSets {
			if !rulesets.Known(tag) || d.lists.active.Load().Count(tag) == 0 {
				writeError(w, 400, "规则集不存在或尚未下载："+tag)
				return
			}
		}
		if rule.Action == "" {
			rule.Action = "proxy"
		}
		if rule.ID > 0 {
			if err := d.repo.UpdateRoutingRule(ctx, &rule); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			d.appendLog("info", "routing", fmt.Sprintf("已更新路由规则 %q (%s)", rule.Name, rule.Action))
			d.reloadRunningRoutingRules(ctx, rule.RoutingProfileID)
			writeJSON(w, http.StatusOK, rule)
			return
		}
		created, err := d.repo.CreateRoutingRule(ctx, &rule)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "routing", fmt.Sprintf("已新增路由规则 %q (%s)", created.Name, created.Action))
		d.reloadRunningRoutingRules(ctx, created.RoutingProfileID)
		writeJSON(w, http.StatusOK, created)
	case http.MethodDelete:
		id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if id <= 0 {
			writeError(w, http.StatusBadRequest, "missing rule id")
			return
		}
		if err := d.repo.DeleteRoutingRule(ctx, id); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "rule not found")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "routing", fmt.Sprintf("已删除路由规则 #%d", id))
		d.reloadRunningRoutingRules(ctx, 0)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *Daemon) handleTestRule(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.TestRuleReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule test request")
		return
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		writeError(w, http.StatusBadRequest, "请输入需要测试的域名或 IP")
		return
	}

	ctx := r.Context()
	settings, _ := d.repo.LoadSettings(ctx)
	rid := req.RoutingProfileID
	if rid <= 0 {
		rid = settings.ActiveRoutingID
	}
	rp, err := d.repo.GetRoutingProfile(ctx, rid)
	if err != nil {
		writeError(w, http.StatusNotFound, "未找到当前路由方案")
		return
	}
	rules, _ := d.repo.ListRoutingRules(ctx, rp.ID)

	policy, err := d.repo.LoadPolicy(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if blocked := storage.MatchAdBlock(settings, target); blocked != "" {
		writeJSON(w, 200, api.TestRuleResp{Target: target, MatchedRule: "广告域名过滤 " + blocked, Action: "block", Reason: "命中本地域名黑名单"})
		return
	}
	if builder.IsRuleMode(rp) {
		if matched := builder.MatchPolicyMetadata(policy, target, req.DestinationIP, req.ProcessName, req.ProcessPath); matched != nil {
			writeJSON(w, http.StatusOK, api.TestRuleResp{Target: target, MatchedRule: "自定义覆写 " + matched.Value, Action: matched.Target, Reason: "精确条件匹配"})
			return
		}
	} else {
		rules = nil
	}
	lists := d.lists.active.Load()
	if d.opts.RuleDirectory != "" && builder.PresetLists(rp) && lists == nil {
		writeError(w, 409, "请等待本地规则集下载完成")
		return
	}
	if lists != nil && builder.PresetLists(rp) && d.engine.Running() && !d.appliedLists(lists) {
		d.mu.RLock()
		pending := d.activeRouting != nil && d.activeRouting.ID == rp.ID
		d.mu.RUnlock()
		if pending {
			writeError(w, 409, "规则集已更新，请重新连接以测试最新规则。")
			return
		}
	}
	rules, err = builder.RoutingLists(rp, rules, policy, lists)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	resp := evaluateRoutingTarget(req, rp, rules, lists)
	if resp.MatchedRule == "默认兜底策略 (Final)" && rp.Name != "直连模式" && policy.DefaultTarget != "" {
		resp.Action = policy.DefaultTarget
	}
	writeJSON(w, http.StatusOK, resp)
}

func evaluateRoutingTarget(req api.TestRuleReq, rp *storage.RoutingProfile, rules []storage.RoutingRule, lists *rulesets.Collection) api.TestRuleResp {
	rawTarget := strings.TrimSpace(req.Target)
	host := strings.TrimSpace(rawTarget)
	if strings.Contains(host, "://") {
		if u, err := url.Parse(host); err == nil && u.Host != "" {
			host = u.Host
		}
	}
	var port uint16
	if h, pStr, err := net.SplitHostPort(host); err == nil {
		host = h
		if pNum, err := strconv.Atoi(pStr); err == nil && pNum > 0 && pNum <= 65535 {
			port = uint16(pNum)
		}
	}
	hostLower := strings.ToLower(strings.TrimSuffix(host, "."))
	parsedIP, ipErr := netip.ParseAddr(hostLower)
	if ipErr != nil && req.DestinationIP != "" {
		parsedIP, ipErr = netip.ParseAddr(req.DestinationIP)
	}
	isIP := ipErr == nil

	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		cond, err := rule.ParseConditions()
		if err != nil {
			continue
		}
		matched, reason := matchConditions(hostLower, isIP, parsedIP, port, cond, req, lists)
		if rule.Invert {
			matched = !matched
			if matched {
				reason = "反选条件命中"
			}
		}
		if matched {
			return api.TestRuleResp{
				Target:      rawTarget,
				MatchedRule: rule.Name,
				Action:      rule.Action,
				Reason:      reason,
			}
		}
	}

	return api.TestRuleResp{
		Target:      rawTarget,
		MatchedRule: "默认兜底策略 (Final)",
		Action:      rp.FinalOutbound,
		Reason:      fmt.Sprintf("未命中显式规则，按方案「%s」兜底出口路由", rp.Name),
	}
}

func matchConditions(host string, isIP bool, ip netip.Addr, port uint16, c storage.RoutingConditions, req api.TestRuleReq, lists *rulesets.Collection) (bool, string) {
	hasAny := false
	reasons := make([]string, 0, 2)

	if len(c.RuleSets) > 0 {
		tag := ""
		for _, name := range c.RuleSets {
			if lists.Match(name, host, ip, req.ProcessName) {
				tag = name
				break
			}
		}
		if tag == "" {
			return false, ""
		}
		hasAny = true
		reasons = append(reasons, "本地规则集 "+tag)
	}
	for _, field := range []struct {
		values []string
		actual string
	}{{c.ProcessNames, req.ProcessName}, {c.ProcessPaths, req.ProcessPath}} {
		if len(field.values) > 0 {
			if !slices.Contains(field.values, field.actual) {
				return false, ""
			}
			hasAny = true
			reasons = append(reasons, "匹配进程 "+field.actual)
		}
	}
	if len(c.DomainRegexes) > 0 {
		found := false
		for _, pattern := range c.DomainRegexes {
			if ok, _ := regexp.MatchString(pattern, host); ok {
				found = true
				break
			}
		}
		if !found {
			return false, ""
		}
		hasAny = true
		reasons = append(reasons, "命中域名正则")
	}
	if len(c.Domains) > 0 {
		hasAny = true
		ok := false
		for _, d := range c.Domains {
			if host == strings.ToLower(strings.TrimSpace(d)) {
				ok = true
				reasons = append(reasons, "完全匹配域名 "+d)
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if len(c.DomainSuffixes) > 0 {
		hasAny = true
		ok := false
		for _, s := range c.DomainSuffixes {
			suf := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), ".")
			if host == suf || strings.HasSuffix(host, "."+suf) {
				ok = true
				reasons = append(reasons, "命中域名后缀 ."+suf)
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if len(c.DomainKeywords) > 0 {
		hasAny = true
		ok := false
		for _, kw := range c.DomainKeywords {
			k := strings.ToLower(strings.TrimSpace(kw))
			if k != "" && strings.Contains(host, k) {
				ok = true
				reasons = append(reasons, "命中关键词 "+kw)
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if len(c.IPCIDRs) > 0 {
		hasAny = true
		if !isIP {
			return false, ""
		}
		ok := false
		for _, raw := range c.IPCIDRs {
			if pfx, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil && pfx.Contains(ip) {
				ok = true
				reasons = append(reasons, "命中网段 "+raw)
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if len(c.Ports) > 0 {
		hasAny = true
		if port == 0 {
			return false, ""
		}
		ok := false
		for _, p := range c.Ports {
			if p == port {
				ok = true
				reasons = append(reasons, fmt.Sprintf("命中端口 %d", p))
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if !hasAny {
		return false, ""
	}
	return true, strings.Join(reasons, " 且 ")
}

func (d *Daemon) handlePreviewRouting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.PreviewRoutingReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid preview request")
		return
	}
	ctx := r.Context()
	profile, err := d.repo.GetProfile(ctx, req.ProfileID)
	if err != nil {
		writeError(w, http.StatusNotFound, "profile not found")
		return
	}
	settings, _ := d.repo.LoadSettings(ctx)
	var (
		rp    *storage.RoutingProfile
		rules []storage.RoutingRule
	)
	rid := req.RoutingProfileID
	if rid <= 0 {
		rid = settings.ActiveRoutingID
	}
	if rid > 0 {
		if found, err := d.repo.GetRoutingProfile(ctx, rid); err == nil {
			rp = found
			rules, _ = d.repo.ListRoutingRules(ctx, rp.ID)
		}
	}
	policy, allProfiles, err := d.readPolicyInput(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := builder.Build(builder.BuildInput{
		Profile:        profile,
		RoutingProfile: rp,
		RoutingRules:   rules,
		RuleSets:       d.lists.active.Load(),
		Settings:       settings,
		Policy:         policy,
		PolicyProfiles: allProfiles,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, api.PreviewRoutingResp{JSON: string(raw)})
}

func (d *Daemon) handleConnections(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		raw := d.engine.Connections()
		if native := d.external.State(); native.Kind != "" {
			var err error
			raw, err = d.external.Connections(r.Context())
			if err != nil {
				writeError(w, 501, err.Error())
				return
			}
		}
		out := make([]api.ActiveConnection, 0, len(raw))
		for _, c := range raw {
			out = append(out, api.ActiveConnection{
				ID:            c.ID,
				Network:       c.Network,
				Host:          c.Host,
				Domain:        c.Domain,
				DestinationIP: c.DestinationIP,
				ProcessPath:   c.ProcessPath,
				ProcessName:   c.ProcessName,
				Inbound:       c.Inbound,
				Outbound:      c.Outbound,
				Rule:          c.Rule,
				UploadBytes:   c.UploadBytes,
				DownloadBytes: c.DownloadBytes,
				StartedAt:     c.StartedAt,
			})
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeError(w, http.StatusBadRequest, "missing connection id")
			return
		}
		closed := false
		if native := d.external.State(); native.Kind != "" {
			if err := d.external.CloseConnection(r.Context(), id); err != nil {
				writeError(w, 400, err.Error())
				return
			}
			closed = true
		} else {
			closed = d.engine.CloseConnection(id)
		}
		if !closed {
			writeError(w, http.StatusNotFound, "connection not found")
			return
		}
		d.appendLog("info", "conn", fmt.Sprintf("已手动断开连接 %s", id))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *Daemon) handleScanWARP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	endpoints := []string{
		"162.159.192.1:2408",
		"162.159.193.1:2408",
		"162.159.195.1:2408",
		"188.114.96.1:2408",
		"188.114.97.1:2408",
		"188.114.98.1:2408",
		"1.1.1.1:443",
		"1.0.0.1:443",
	}
	ctx := r.Context()
	results := make([]api.WARPEndpointResult, len(endpoints))
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	var wg sync.WaitGroup
	for i, ep := range endpoints {
		wg.Add(1)
		go func(idx int, target string) {
			defer wg.Done()
			start := time.Now()
			conn, err := dialer.DialContext(ctx, "tcp", target)
			if err != nil {
				results[idx] = api.WARPEndpointResult{
					Endpoint:  target,
					Reachable: false,
					Error:     err.Error(),
				}
				return
			}
			_ = conn.Close()
			ms := int(time.Since(start).Milliseconds())
			if ms < 1 {
				ms = 1
			}
			results[idx] = api.WARPEndpointResult{
				Endpoint:  target,
				LatencyMs: ms,
				Reachable: true,
			}
		}(i, ep)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].Reachable != results[j].Reachable {
			return results[i].Reachable
		}
		return results[i].LatencyMs < results[j].LatencyMs
	})
	d.appendLog("info", "tools", fmt.Sprintf("WARP 端点优选探测完成，共测试 %d 个端点", len(results)))
	writeJSON(w, http.StatusOK, results)
}

func (d *Daemon) handleCheckServices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	type probeTarget struct {
		Name     string
		URL      string
		Category string
	}
	targets := []probeTarget{
		{Name: "ChatGPT / OpenAI", URL: "https://chatgpt.com", Category: "AI 服务"},
		{Name: "Google Gemini", URL: "https://gemini.google.com", Category: "AI 服务"},
		{Name: "Claude AI", URL: "https://claude.ai", Category: "AI 服务"},
		{Name: "Netflix", URL: "https://www.netflix.com", Category: "流媒体"},
		{Name: "YouTube", URL: "https://www.youtube.com/generate_204", Category: "流媒体"},
		{Name: "GitHub", URL: "https://github.com", Category: "开发网络"},
		{Name: "Cloudflare DoH", URL: "https://1.1.1.1/cdn-cgi/trace", Category: "DNS 连通性"},
	}

	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	ctx := r.Context()
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, 500, "无法读取连接设置")
		return
	}
	ep, _, err := d.connectionEndpoint(settings)
	if err != nil {
		writeError(w, http.StatusConflict, "请先启动代理核心，检测必须经过 Velora")
		return
	}
	httpClient, err := connection.HTTPClient(ep, 4*time.Second, nil)
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	defer httpClient.CloseIdleConnections()

	results := make([]api.ServiceCheckResult, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(idx int, tgt probeTarget) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, tgt.URL, nil)
			if err != nil {
				results[idx] = api.ServiceCheckResult{
					Name:     tgt.Name,
					URL:      tgt.URL,
					Category: tgt.Category,
					Status:   "error",
					Detail:   err.Error(),
				}
				return
			}
			req.Header.Set("User-Agent", "Velora/1.0")
			start := time.Now()
			resp, err := httpClient.Do(req)
			ms := int(time.Since(start).Milliseconds())
			if err != nil {
				results[idx] = api.ServiceCheckResult{
					Name:      tgt.Name,
					URL:       tgt.URL,
					Category:  tgt.Category,
					Status:    "error",
					LatencyMs: 0,
					Detail:    "连接失败或超时",
				}
				return
			}
			_ = resp.Body.Close()
			if ms < 1 {
				ms = 1
			}
			status := "ok"
			detail := fmt.Sprintf("HTTP %d 可达", resp.StatusCode)
			if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnavailableForLegalReasons {
				status = "blocked"
				detail = fmt.Sprintf("HTTP %d 地区受限/风控", resp.StatusCode)
			}
			results[idx] = api.ServiceCheckResult{
				Name:      tgt.Name,
				URL:       tgt.URL,
				Category:  tgt.Category,
				Status:    status,
				LatencyMs: ms,
				Detail:    detail,
			}
		}(i, t)
	}
	wg.Wait()
	d.appendLog("info", "tools", fmt.Sprintf("服务连通性检测完成，共探测 %d 项服务", len(results)))
	writeJSON(w, http.StatusOK, results)
}

func (d *Daemon) handleSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		s, err := d.repo.LoadSettings(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, s)
	case http.MethodPost:
		d.policyMu.Lock()
		defer d.policyMu.Unlock()
		var s storage.GlobalSettings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			writeError(w, http.StatusBadRequest, "invalid settings payload")
			return
		}
		if err := storage.ValidateInterfaceFont(s); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		storage.NormalizeInterfaceFont(&s)
		if s.TUNInterfaceName == "" {
			s.TUNInterfaceName = tunname.Default
		}
		if err := tunname.Validate(s.TUNInterfaceName); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		excluded, err := localdns.Normalize(s.TUNFakeIPExclude)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.TUNFakeIPExclude = excluded
		if s.TestURL != "" && !storage.ValidTestURL(s.TestURL) {
			writeError(w, 400, "URL 测试地址必须为 HTTPS 且不包含凭据")
			return
		}
		if s.SubscriptionUserAgent != "" && !storage.ValidSubscriptionAgent(s.SubscriptionUserAgent) {
			writeError(w, 400, "订阅 User-Agent 必须是 1–256 字符且不含控制字符")
			return
		}
		if domains, e := storage.NormalizeAdBlockDomains(s.AdBlockDomains); e != nil || (s.AdBlockEnabled && len(domains) == 0) {
			writeError(w, 400, "广告域名过滤需要有效域名列表")
			return
		} else {
			s.AdBlockDomains = domains
		}
		if _, err := builder.SafeListenAddr(s); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if s.TLSFragmentEnabled {
			writeError(w, http.StatusNotImplemented, "TLS 记录分片按支持的 TCP TLS 节点独立设置，不接受旧全局配置")
			return
		}
		if s.DNSLeakProtect || s.StrictRoute {
			writeError(w, http.StatusNotImplemented, "当前版本的 TUN 路由/DNS 接管不等于全系统防泄漏保证，不能直接启用旧全局保护标记")
			return
		}
		old, e := d.repo.LoadSettings(ctx)
		if e != nil {
			writeError(w, http.StatusInternalServerError, "读取当前设置失败")
			return
		}
		// Only an explicit TUN choice can change this preference. A settings
		// draft or an older client may still contain an outdated value.
		s.TUNOnConnect = old.TUNOnConnect
		s.FavoriteIDs = old.FavoriteIDs
		if d.tunSession != nil && (old.TUNFakeIP != s.TUNFakeIP || !slices.Equal(old.TUNFakeIPExclude, s.TUNFakeIPExclude) ||
			old.TUNParallelDNS != s.TUNParallelDNS || old.TUNSplitDNS != s.TUNSplitDNS || old.TUNAutoMTU != s.TUNAutoMTU) {
			writeError(w, http.StatusConflict, "请先关闭 TUN 再修改 DNS 或 MTU 设置")
			return
		}
		if d.engine.Running() || d.external.State().Kind != "" || d.tunSession != nil {
			if old.XrayInterface != s.XrayInterface || old.TUNInterfaceName != s.TUNInterfaceName || old.MixedPort != s.MixedPort || old.MixedListenAddr != s.MixedListenAddr || old.TUNStack != s.TUNStack ||
				old.AllowLAN != s.AllowLAN || old.LANListenAddr != s.LANListenAddr || old.LANPort != s.LANPort ||
				old.LANUsername != s.LANUsername || old.LANPassword != s.LANPassword || old.AdBlockEnabled != s.AdBlockEnabled || strings.Join(old.AdBlockDomains, "\n") != strings.Join(s.AdBlockDomains, "\n") {
				writeError(w, 409, "请先断开连接，再修改出口网卡、监听端口、TUN 或广告域名过滤")
				return
			}
		}
		if old.XrayInterface != s.XrayInterface {
			if err := egress.Check(s.XrayInterface); err != nil {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
		}
		if old.TUNInterfaceName != s.TUNInterfaceName {
			if err := platformtun.CheckNameAvailable(s.TUNInterfaceName); err != nil {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
		}
		if native := d.external.State(); native.Kind != "" && native.Port != s.MixedPort {
			writeError(w, 409, "请先停止独立内核再修改代理端口")
			return
		}
		if err := d.repo.SaveSettings(ctx, s); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "settings", fmt.Sprintf("已保存系统设置 (端口=%d, 主题=%s, 强调色=%s)", s.MixedPort, s.ThemeMode, s.AccentColor))
		d.emitStatus(ctx)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *Daemon) handleLogs(w http.ResponseWriter, _ *http.Request) {
	d.logMu.RLock()
	out := make([]api.LogEntry, len(d.logRing))
	copy(out, d.logRing)
	d.logMu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}

func (d *Daemon) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	q := r.URL.Query()
	intervalMs, _ := strconv.Atoi(q.Get("interval_ms"))
	sub := &subscriber{
		req: api.EventSubReq{
			IncludeTrafficStats: q.Get("traffic") == "1",
			IncludeConnections:  q.Get("conns") == "1",
			IncludeLogs:         q.Get("logs") == "1",
			StatsIntervalMs:     intervalMs,
		},
		ch: make(chan api.DaemonEvent, 64),
	}

	d.subMu.Lock()
	d.subscribers[sub] = struct{}{}
	d.subMu.Unlock()
	defer func() {
		d.subMu.Lock()
		delete(d.subscribers, sub)
		d.subMu.Unlock()
	}()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	initSt := d.currentStatus(r.Context())
	_ = writeNDJSON(w, flusher, api.DaemonEvent{Type: "status", Status: &initSt})

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-sub.ch:
			if err := writeNDJSON(w, flusher, ev); err != nil {
				return
			}
		}
	}
}

func writeNDJSON(w http.ResponseWriter, flusher http.Flusher, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(b, '\n')); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, api.ErrorResp{Error: msg})
}
