package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"vthrone/internal/api"
	"vthrone/internal/core/builder"
	"vthrone/internal/core/singbox"
	"vthrone/internal/parser"
	"vthrone/internal/platform/sysproxy"
	"vthrone/internal/storage"
)

const maxLogRingSize = 5000

type Options struct {
	Endpoint  api.Endpoint
	DBPath    string
	SysProxy  sysproxy.Manager
	StatsTick time.Duration
}

type subscriber struct {
	req api.EventSubReq
	ch  chan api.DaemonEvent
}

type Daemon struct {
	opts     Options
	repo     *storage.Repository
	engine   *singbox.Engine
	sysproxy sysproxy.Manager
	token    string

	mu            sync.RWMutex
	activeProfile *storage.Profile
	activeRouting *storage.RoutingProfile
	tunEnabled    bool
	killSwitch    bool
	lastUpBytes   int64
	lastDownBytes int64
	upRateBps     int64
	downRateBps   int64

	logMu   sync.RWMutex
	logRing []api.LogEntry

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
		opts.DBPath = filepath.Join(opts.Endpoint.DataDir, "vthrone.db")
	}
	if opts.SysProxy == nil {
		opts.SysProxy = sysproxy.NewSystemManager()
	}
	if opts.StatsTick <= 0 {
		opts.StatsTick = time.Second
	}

	repo, err := storage.Open(ctx, opts.DBPath)
	if err != nil {
		return nil, fmt.Errorf("daemon open storage: %w", err)
	}
	token, err := api.GenerateAndWriteToken(opts.Endpoint.TokenPath)
	if err != nil {
		_ = repo.Close()
		return nil, fmt.Errorf("daemon generate token: %w", err)
	}

	d := &Daemon{
		opts:        opts,
		repo:        repo,
		sysproxy:    opts.SysProxy,
		token:       token,
		logRing:     make([]api.LogEntry, 0, 256),
		subscribers: make(map[*subscriber]struct{}),
	}
	d.engine = singbox.NewEngine(func(level, msg string) {
		d.appendLog(level, "sing-box", msg)
	})
	d.appendLog("info", "daemon", "VThrone Core Daemon initialized")
	return d, nil
}

func (d *Daemon) Token() string   { return d.token }
func (d *Daemon) Address() string { return d.opts.Endpoint.Address }

func (d *Daemon) Start(ctx context.Context) error {
	ln, err := api.Listen(d.opts.Endpoint.Address)
	if err != nil {
		return err
	}
	d.listener = ln

	runCtx, cancel := context.WithCancel(ctx)
	d.cancel = cancel

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", d.handleStatus)
	mux.HandleFunc("/v1/core/start", d.handleStartProfile)
	mux.HandleFunc("/v1/core/stop", d.handleStopCore)
	mux.HandleFunc("/v1/proxy/mode", d.handleProxyMode)
	mux.HandleFunc("/v1/groups", d.handleGroups)
	mux.HandleFunc("/v1/profiles", d.handleProfiles)
	mux.HandleFunc("/v1/profiles/save", d.handleSaveProfile)
	mux.HandleFunc("/v1/profiles/import", d.handleImport)
	mux.HandleFunc("/v1/routing", d.handleRouting)
	mux.HandleFunc("/v1/routing/preview", d.handlePreviewRouting)
	mux.HandleFunc("/v1/settings", d.handleSettings)
	mux.HandleFunc("/v1/logs", d.handleLogs)
	mux.HandleFunc("/v1/events", d.handleEvents)

	d.srv = &http.Server{
		Handler:           d.authMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	d.wg.Add(2)
	go func() {
		defer d.wg.Done()
		_ = d.srv.Serve(ln)
	}()
	go func() {
		defer d.wg.Done()
		d.trafficLoop(runCtx)
	}()
	return nil
}

func (d *Daemon) Shutdown(ctx context.Context) error {
	if d.cancel != nil {
		d.cancel()
	}
	_ = d.sysproxy.Restore()
	_ = d.engine.Stop()
	if d.srv != nil {
		_ = d.srv.Shutdown(ctx)
	}
	d.wg.Wait()
	if d.opts.Endpoint.Address != "" && !strings.HasPrefix(d.opts.Endpoint.Address, `\\.\pipe\`) {
		_ = os.Remove(d.opts.Endpoint.Address)
	}
	return d.repo.Close()
}

func (d *Daemon) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		got := strings.TrimPrefix(auth, "Bearer ")
		if auth == "" || got == auth || !api.ConstantTimeTokenMatch(got, d.token) {
			writeError(w, http.StatusUnauthorized, "unauthorized IPC request")
			return
		}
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
	proxyCfg := d.sysproxy.Current()

	d.mu.RLock()
	defer d.mu.RUnlock()

	st := api.RuntimeStatus{
		Running:         d.engine.Running(),
		SystemProxy:     proxyCfg.Enabled,
		TUNEnabled:      d.tunEnabled,
		KillSwitch:      d.killSwitch,
		AllowLAN:        settings.AllowLAN,
		MixedPort:       settings.MixedPort,
		CoreType:        "sing-box",
		UploadBytes:     stats.UploadBytes,
		DownloadBytes:   stats.DownloadBytes,
		UploadRateBps:   d.upRateBps,
		DownloadRateBps: d.downRateBps,
		ActiveConns:     stats.ActiveConns,
	}
	if st.Running {
		st.StartedAt = d.engine.StartedAt().Unix()
	}
	if d.activeProfile != nil {
		st.ActiveProfileID = d.activeProfile.ID
		st.ActiveName = d.activeProfile.Name
		st.ActiveProtocol = d.activeProfile.Protocol
		st.ActiveAddress = fmt.Sprintf("%s:%d", d.activeProfile.Address, d.activeProfile.Port)
		st.ActiveLatencyMs = d.activeProfile.LatencyMs
	}
	if d.activeRouting != nil {
		st.ActiveRoutingID = d.activeRouting.ID
		st.RoutingName = d.activeRouting.Name
	} else {
		st.ActiveRoutingID = settings.ActiveRoutingID
		if rp, err := d.repo.GetRoutingProfile(ctx, settings.ActiveRoutingID); err == nil {
			st.RoutingName = rp.Name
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
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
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

	rawJSON, err := builder.Build(builder.BuildInput{
		Profile:        profile,
		RoutingProfile: rp,
		RoutingRules:   rules,
		Settings:       settings,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := d.engine.Start(context.Background(), rawJSON); err != nil {
		d.appendLog("error", "core", fmt.Sprintf("failed to start %s: %v", profile.Name, err))
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	d.mu.Lock()
	d.activeProfile = profile
	d.activeRouting = rp
	d.mu.Unlock()

	settings.ActiveProfileID = profile.ID
	if rp != nil {
		settings.ActiveRoutingID = rp.ID
	}
	_ = d.repo.SaveSettings(ctx, settings)

	if settings.AutoSetSystemProxy {
		_ = d.sysproxy.Apply(sysproxy.Config{
			Enabled: true,
			Host:    settings.MixedListenAddr,
			Port:    settings.MixedPort,
			Bypass:  settings.SystemProxyBypass,
		})
	}

	d.appendLog("info", "daemon", fmt.Sprintf("connected profile %q (%s %s:%d) on mixed port %d", profile.Name, profile.Protocol, profile.Address, profile.Port, settings.MixedPort))
	d.emitStatus(ctx)
	writeJSON(w, http.StatusOK, d.currentStatus(ctx))
}

func (d *Daemon) handleStopCore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	_ = d.sysproxy.Restore()
	if err := d.engine.Stop(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	d.appendLog("info", "daemon", "disconnected core and restored system proxy")
	d.emitStatus(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *Daemon) handleProxyMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.ProxyModeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ctx := r.Context()
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.SystemProxy != nil {
		if err := d.sysproxy.Apply(sysproxy.Config{
			Enabled: *req.SystemProxy,
			Host:    settings.MixedListenAddr,
			Port:    settings.MixedPort,
			Bypass:  settings.SystemProxyBypass,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "sysproxy", fmt.Sprintf("system proxy set to %v (127.0.0.1:%d)", *req.SystemProxy, settings.MixedPort))
	}

	d.mu.Lock()
	if req.TUNEnabled != nil {
		d.tunEnabled = *req.TUNEnabled
	}
	if req.KillSwitch != nil {
		d.killSwitch = *req.KillSwitch
	}
	d.mu.Unlock()

	if req.AllowLAN != nil {
		settings.AllowLAN = *req.AllowLAN
		_ = d.repo.SaveSettings(ctx, settings)
	}

	d.emitStatus(ctx)
	writeJSON(w, http.StatusOK, d.currentStatus(ctx))
}

func (d *Daemon) handleGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := d.repo.ListGroups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, groups)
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
		if err := d.repo.DeleteProfile(ctx, id); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				writeError(w, http.StatusNotFound, "profile not found")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "profiles", fmt.Sprintf("deleted profile #%d", id))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *Daemon) handleSaveProfile(w http.ResponseWriter, r *http.Request) {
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

func (d *Daemon) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.ImportReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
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
	res := api.ImportResult{}
	for _, e := range errs {
		res.Errors = append(res.Errors, e.Error())
	}
	for _, p := range parsed {
		p.GroupID = groupID
		created, err := d.repo.CreateProfile(ctx, p)
		if err != nil {
			res.Errors = append(res.Errors, err.Error())
			continue
		}
		res.Imported = append(res.Imported, *created)
	}
	d.appendLog("info", "import", fmt.Sprintf("imported %d profiles into group #%d (%d warnings)", len(res.Imported), groupID, len(res.Errors)))
	writeJSON(w, http.StatusOK, res)
}

func (d *Daemon) handleRouting(w http.ResponseWriter, r *http.Request) {
	list, err := d.repo.ListRoutingProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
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
	raw, err := builder.Build(builder.BuildInput{
		Profile:        profile,
		RoutingProfile: rp,
		RoutingRules:   rules,
		Settings:       settings,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, api.PreviewRoutingResp{JSON: string(raw)})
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
		var s storage.GlobalSettings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			writeError(w, http.StatusBadRequest, "invalid settings payload")
			return
		}
		if err := d.repo.SaveSettings(ctx, s); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.appendLog("info", "settings", fmt.Sprintf("updated settings (port=%d, theme=%s, expert=%v)", s.MixedPort, s.ThemeMode, s.ExpertMode))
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
