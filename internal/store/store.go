package store

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"veyra/internal/api"
	"veyra/internal/storage"
)

const (
	TrafficHistoryLen = 48
	MaxUILogLines     = 5000
)

// Backend abstracts the IPC client so the GUI Store remains strictly decoupled
// from Core Daemon internals and trivially testable in headless E2E tests.
type Backend interface {
	GetStatus(ctx context.Context) (*api.RuntimeStatus, error)
	StartProfile(ctx context.Context, req api.StartProfileReq) (*api.RuntimeStatus, error)
	StopCore(ctx context.Context) error
	SetProxyMode(ctx context.Context, req api.ProxyModeReq) (*api.RuntimeStatus, error)
	ListGroups(ctx context.Context) ([]storage.Group, error)
	SaveGroup(ctx context.Context, g storage.Group) (*storage.Group, error)
	DeleteGroup(ctx context.Context, id int64) error
	UpdateSubscription(ctx context.Context, groupID int64) (*api.UpdateSubResp, error)
	ListProfiles(ctx context.Context, groupID int64) ([]storage.Profile, error)
	SaveProfile(ctx context.Context, p storage.Profile) (*storage.Profile, error)
	DeleteProfile(ctx context.Context, id int64) error
	ImportContent(ctx context.Context, req api.ImportReq) (*api.ImportResult, error)
	PingProfiles(ctx context.Context, req api.PingReq) ([]api.PingResult, error)
	ListRoutingProfiles(ctx context.Context) ([]storage.RoutingProfile, error)
	ListRoutingRules(ctx context.Context, routingProfileID int64) ([]storage.RoutingRule, error)
	SaveRoutingRule(ctx context.Context, rule storage.RoutingRule) (*storage.RoutingRule, error)
	DeleteRoutingRule(ctx context.Context, id int64) error
	TestRule(ctx context.Context, req api.TestRuleReq) (*api.TestRuleResp, error)
	PreviewRoutingJSON(ctx context.Context, req api.PreviewRoutingReq) (string, error)
	ListConnections(ctx context.Context) ([]api.ActiveConnection, error)
	CloseConnection(ctx context.Context, id string) error
	ScanWARP(ctx context.Context) ([]api.WARPEndpointResult, error)
	CheckServices(ctx context.Context) ([]api.ServiceCheckResult, error)
	GetSettings(ctx context.Context) (storage.GlobalSettings, error)
	GetPolicy(ctx context.Context) (storage.PolicyDocument, error)
	SavePolicy(ctx context.Context, next storage.PolicyDocument) (storage.PolicyDocument, error)
	UpdateSettings(ctx context.Context, s storage.GlobalSettings) error
	GetRecentLogs(ctx context.Context) ([]api.LogEntry, error)
	SubscribeEvents(ctx context.Context, sub api.EventSubReq) (<-chan api.DaemonEvent, error)
}

// Snapshot is an immutable read-only view of application state rendered per frame.
type Snapshot struct {
	Status          api.RuntimeStatus
	Settings        storage.GlobalSettings
	Policy          storage.PolicyDocument
	Groups          []storage.Group
	Profiles        []storage.Profile
	RoutingProfiles []storage.RoutingProfile
	RoutingRules    []storage.RoutingRule
	Connections     []api.ActiveConnection
	WARPResults     []api.WARPEndpointResult
	ServiceResults  []api.ServiceCheckResult
	Logs            []api.LogEntry
	DownloadSeries  []float32
	UploadSeries    []float32
	LastSubReq      api.EventSubReq
	Visible         bool
	LastError       string
}

// Store owns the reactive client-side state synchronized with the Core Daemon over IPC.
type Store struct {
	backend  Backend
	onChange func()

	mu              sync.RWMutex
	status          api.RuntimeStatus
	settings        storage.GlobalSettings
	policy          storage.PolicyDocument
	groups          []storage.Group
	profiles        []storage.Profile
	routingProfiles []storage.RoutingProfile
	routingRules    []storage.RoutingRule
	connections     []api.ActiveConnection
	warpResults     []api.WARPEndpointResult
	serviceResults  []api.ServiceCheckResult
	logs            []api.LogEntry
	dlHistory       []float32
	ulHistory       []float32
	lastErr         string

	subMu      sync.Mutex
	subCancel  context.CancelFunc
	visible    bool
	lastSubReq api.EventSubReq
	parentCtx  context.Context
	closed     bool
}

// New creates a new reactive Store backed by the Daemon IPC client.
func New(backend Backend, onChange func()) *Store {
	return &Store{
		backend:   backend,
		onChange:  onChange,
		settings:  storage.DefaultSettings(),
		dlHistory: make([]float32, TrafficHistoryLen),
		ulHistory: make([]float32, TrafficHistoryLen),
		logs:      make([]api.LogEntry, 0, 128),
		visible:   true,
	}
}

func (s *Store) notify() {
	if s.onChange != nil {
		s.onChange()
	}
}

// Snapshot returns a race-free copy of the current UI state for frame rendering.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	s.subMu.Lock()
	vis := s.visible
	lastReq := s.lastSubReq
	s.subMu.Unlock()

	groups := make([]storage.Group, len(s.groups))
	copy(groups, s.groups)
	profiles := make([]storage.Profile, len(s.profiles))
	copy(profiles, s.profiles)
	routing := make([]storage.RoutingProfile, len(s.routingProfiles))
	copy(routing, s.routingProfiles)
	rules := make([]storage.RoutingRule, len(s.routingRules))
	copy(rules, s.routingRules)
	conns := make([]api.ActiveConnection, len(s.connections))
	copy(conns, s.connections)
	warpRes := make([]api.WARPEndpointResult, len(s.warpResults))
	copy(warpRes, s.warpResults)
	svcRes := make([]api.ServiceCheckResult, len(s.serviceResults))
	copy(svcRes, s.serviceResults)
	logs := make([]api.LogEntry, len(s.logs))
	copy(logs, s.logs)
	dl := make([]float32, len(s.dlHistory))
	copy(dl, s.dlHistory)
	ul := make([]float32, len(s.ulHistory))
	copy(ul, s.ulHistory)

	return Snapshot{
		Status:          s.status,
		Settings:        s.settings,
		Policy:          s.policy.Clone(),
		Groups:          groups,
		Profiles:        profiles,
		RoutingProfiles: routing,
		RoutingRules:    rules,
		Connections:     conns,
		WARPResults:     warpRes,
		ServiceResults:  svcRes,
		Logs:            logs,
		DownloadSeries:  dl,
		UploadSeries:    ul,
		LastSubReq:      lastReq,
		Visible:         vis,
		LastError:       s.lastErr,
	}
}

// RefreshAll pulls initial status, settings, groups, profiles, routing presets/rules, connections, and logs.
func (s *Store) RefreshAll(ctx context.Context) error {
	st, err := s.backend.GetStatus(ctx)
	if err != nil {
		s.setError(err)
		return err
	}
	settings, err := s.backend.GetSettings(ctx)
	if err != nil {
		s.setError(err)
		return err
	}
	policy, err := s.backend.GetPolicy(ctx)
	if err != nil {
		s.setError(err)
		return err
	}
	groups, err := s.backend.ListGroups(ctx)
	if err != nil {
		s.setError(err)
		return err
	}
	profiles, err := s.backend.ListProfiles(ctx, 0)
	if err != nil {
		s.setError(err)
		return err
	}
	routing, err := s.backend.ListRoutingProfiles(ctx)
	if err != nil {
		s.setError(err)
		return err
	}
	activeRID := settings.ActiveRoutingID
	if activeRID <= 0 && len(routing) > 0 {
		activeRID = routing[0].ID
	}
	rules, _ := s.backend.ListRoutingRules(ctx, activeRID)
	conns, _ := s.backend.ListConnections(ctx)
	logs, _ := s.backend.GetRecentLogs(ctx)

	s.mu.Lock()
	s.status = *st
	s.settings = settings
	s.policy = policy.Clone()
	s.groups = groups
	s.profiles = profiles
	s.routingProfiles = routing
	s.routingRules = rules
	s.connections = conns
	if len(logs) > MaxUILogLines {
		logs = logs[len(logs)-MaxUILogLines:]
	}
	s.logs = logs
	s.lastErr = ""
	s.mu.Unlock()

	s.notify()
	return nil
}

// RefreshConnections fetches live active connections from the daemon.
func (s *Store) RefreshConnections(ctx context.Context) error {
	conns, err := s.backend.ListConnections(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.connections = conns
	s.mu.Unlock()
	s.notify()
	return nil
}

// CloseConnection terminates an active connection and refreshes the list.
func (s *Store) CloseConnection(ctx context.Context, id string) error {
	if err := s.backend.CloseConnection(ctx, id); err != nil {
		s.setError(err)
		return err
	}
	_ = s.RefreshConnections(ctx)
	return nil
}

// StartStream starts visibility-aware event streaming from the Daemon.
func (s *Store) StartStream(ctx context.Context) {
	s.subMu.Lock()
	s.parentCtx = ctx
	s.closed = false
	vis := s.visible
	s.subMu.Unlock()

	s.resubscribeLocked(vis)
}

// SetVisible toggles the GUI window visibility.
// When hidden or minimized to tray, high-frequency traffic and log streams are
// unsubscribed so the GUI stays at ~0% idle CPU.
func (s *Store) SetVisible(visible bool) {
	s.subMu.Lock()
	if s.visible == visible && s.subCancel != nil {
		s.subMu.Unlock()
		return
	}
	s.visible = visible
	closed := s.closed
	s.subMu.Unlock()

	if !closed {
		s.resubscribeLocked(visible)
	}
	s.notify()
}

// Close stops active event streams cleanly.
func (s *Store) Close() {
	s.subMu.Lock()
	s.closed = true
	if s.subCancel != nil {
		s.subCancel()
		s.subCancel = nil
	}
	s.subMu.Unlock()
}

func (s *Store) resubscribeLocked(visible bool) {
	s.subMu.Lock()
	if s.subCancel != nil {
		s.subCancel()
		s.subCancel = nil
	}
	parent := s.parentCtx
	if parent == nil {
		s.subMu.Unlock()
		return
	}
	subCtx, cancel := context.WithCancel(parent)
	s.subCancel = cancel

	req := api.EventSubReq{
		IncludeTrafficStats: visible,
		IncludeConnections:  visible,
		IncludeLogs:         visible,
		StatsIntervalMs:     1000,
	}
	if !visible {
		req.StatsIntervalMs = 0
	}
	s.lastSubReq = req
	s.subMu.Unlock()

	go s.runSubscriptionLoop(subCtx, req)
}

func (s *Store) runSubscriptionLoop(ctx context.Context, req api.EventSubReq) {
	for {
		if ctx.Err() != nil {
			return
		}
		ch, err := s.backend.SubscribeEvents(ctx, req)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(750 * time.Millisecond):
				continue
			}
		}
		for ev := range ch {
			if ev.Type == "profiles_changed" {
				s.refreshProfilesAndGroups(ctx)
				continue
			}
			s.applyEvent(ev)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *Store) refreshProfilesAndGroups(ctx context.Context) {
	groups, e := s.backend.ListGroups(ctx)
	if e != nil {
		s.setError(e)
		return
	}
	profiles, e := s.backend.ListProfiles(ctx, 0)
	if e != nil {
		s.setError(e)
		return
	}
	s.mu.Lock()
	s.groups = groups
	s.profiles = profiles
	s.mu.Unlock()
	s.notify()
}

func (s *Store) applyEvent(ev api.DaemonEvent) {
	s.mu.Lock()
	switch ev.Type {
	case "status":
		if ev.Status != nil {
			s.status = *ev.Status
		}
	case "traffic":
		if ev.Traffic != nil {
			s.status.UploadRateBps = ev.Traffic.UploadRateBps
			s.status.DownloadRateBps = ev.Traffic.DownloadRateBps
			s.status.UploadBytes = ev.Traffic.UploadBytes
			s.status.DownloadBytes = ev.Traffic.DownloadBytes
			s.status.ActiveConns = ev.Traffic.ActiveConns

			dlKB := float32(ev.Traffic.DownloadRateBps) / 1024.0
			ulKB := float32(ev.Traffic.UploadRateBps) / 1024.0
			copy(s.dlHistory, s.dlHistory[1:])
			s.dlHistory[len(s.dlHistory)-1] = dlKB
			copy(s.ulHistory, s.ulHistory[1:])
			s.ulHistory[len(s.ulHistory)-1] = ulKB
		}
	case "log":
		if ev.Log != nil {
			if len(s.logs) >= MaxUILogLines {
				copy(s.logs, s.logs[1:])
				s.logs[len(s.logs)-1] = *ev.Log
			} else {
				s.logs = append(s.logs, *ev.Log)
			}
		}
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Store) setError(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.lastErr = err.Error()
	s.mu.Unlock()
	s.notify()
}

// ConnectionTimeout allows for both HTTPS probes and route readback on a
// cold TUN start. Keep the caller's normal budget for all other connections.
func (s *Store) ConnectionTimeout(normal time.Duration) time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if checked, preselect := s.status.TUNSelection(); checked && preselect {
		return max(normal, 90*time.Second)
	}
	return normal
}

// StartProfile connects the selected profile (and active routing preset).
func (s *Store) StartProfile(ctx context.Context, profileID int64) (*api.RuntimeStatus, error) {
	s.mu.RLock()
	routingID := s.settings.ActiveRoutingID
	s.mu.RUnlock()

	st, err := s.backend.StartProfile(ctx, api.StartProfileReq{
		ProfileID:        profileID,
		RoutingProfileID: routingID,
		UseTUNPreference: true,
	})
	if err != nil {
		s.setError(err)
		return nil, err
	}
	s.mu.Lock()
	s.status = *st
	s.settings.ActiveProfileID = profileID
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return st, nil
}

// StopCore disconnects the active sing-box core and restores system proxy.
func (s *Store) StopCore(ctx context.Context) error {
	if err := s.backend.StopCore(ctx); err != nil {
		s.setError(err)
		return err
	}
	st, err := s.backend.GetStatus(ctx)
	s.mu.Lock()
	if err == nil && st != nil {
		s.status = *st
	} else {
		s.status.Running = false
		s.status.SystemProxy = false
	}
	s.connections = nil
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// ToggleConnection connects the preferred profile if idle, or stops core if running.
func (s *Store) ToggleConnection(ctx context.Context) (connected bool, name string, err error) {
	snap := s.Snapshot()
	if snap.Status.Running || snap.Status.CoreExternal {
		return false, snap.Status.ActiveName, s.StopCore(ctx)
	}
	targetID := snap.Status.ActiveProfileID
	if targetID <= 0 {
		targetID = snap.Settings.ActiveProfileID
	}
	if targetID <= 0 && len(snap.Profiles) > 0 {
		targetID = snap.Profiles[0].ID
	}
	if targetID <= 0 {
		return false, "", fmt.Errorf("当前没有可用节点，请先导入链接或添加订阅")
	}
	st, err := s.StartProfile(ctx, targetID)
	if err != nil {
		return false, "", err
	}
	return true, st.ActiveName, nil
}

// SetProxyMode updates System Proxy / TUN / KillSwitch / AllowLAN flags on the Daemon.
func (s *Store) SetProxyMode(ctx context.Context, req api.ProxyModeReq) error {
	st, err := s.backend.SetProxyMode(ctx, req)
	if err != nil {
		s.setError(err)
		return err
	}
	s.mu.Lock()
	s.status = *st
	s.settings.TUNOnConnect = st.TUNOnConnect
	if req.AllowLAN != nil {
		s.settings.AllowLAN = *req.AllowLAN
	}
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// SaveGroup creates or updates a profile group / subscription and refreshes groups.
func (s *Store) SaveGroup(ctx context.Context, g storage.Group) (*storage.Group, error) {
	saved, err := s.backend.SaveGroup(ctx, g)
	if err != nil {
		s.setError(err)
		return nil, err
	}
	if groups, err := s.backend.ListGroups(ctx); err == nil {
		s.mu.Lock()
		s.groups = groups
		s.lastErr = ""
		s.mu.Unlock()
		s.notify()
	}
	return saved, nil
}

// DeleteGroup removes a group and refreshes groups & profiles.
func (s *Store) DeleteGroup(ctx context.Context, id int64) error {
	if err := s.backend.DeleteGroup(ctx, id); err != nil {
		s.setError(err)
		return err
	}
	groups, _ := s.backend.ListGroups(ctx)
	profiles, _ := s.backend.ListProfiles(ctx, 0)
	s.mu.Lock()
	s.groups = groups
	s.profiles = profiles
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// UpdateSubscription fetches remote subscription nodes for a group and refreshes local state.
func (s *Store) UpdateSubscription(ctx context.Context, groupID int64) (*api.UpdateSubResp, error) {
	resp, err := s.backend.UpdateSubscription(ctx, groupID)
	if err != nil {
		s.setError(err)
		return nil, err
	}
	groups, _ := s.backend.ListGroups(ctx)
	profiles, _ := s.backend.ListProfiles(ctx, 0)
	s.mu.Lock()
	if groups != nil {
		s.groups = groups
	}
	if profiles != nil {
		s.profiles = profiles
	}
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return resp, nil
}

// ImportContent imports one or more share URIs / Base64 subscription blobs into the target group.
func (s *Store) ImportContent(ctx context.Context, groupID int64, content string) (*api.ImportResult, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		err := fmt.Errorf("请先粘贴分享链接或订阅内容")
		s.setError(err)
		return nil, err
	}
	res, err := s.backend.ImportContent(ctx, api.ImportReq{GroupID: groupID, Content: content})
	if err != nil {
		s.setError(err)
		return nil, err
	}
	if res == nil || len(res.Imported) == 0 {
		err := fmt.Errorf("导入失败：没有可用节点")
		if res != nil && len(res.Errors) > 0 {
			err = fmt.Errorf("导入失败：%s", res.Errors[0])
		}
		s.setError(err)
		return nil, err
	}
	list, err := s.backend.ListProfiles(ctx, 0)
	s.mu.Lock()
	if err == nil {
		s.profiles = list
	}
	s.lastErr = ""
	if len(res.Errors) > 0 {
		s.lastErr = fmt.Sprintf("已导入 %d 个节点，%d 条失败：%s", len(res.Imported), len(res.Errors), res.Errors[0])
	}
	if err != nil {
		s.lastErr = "导入已保存，但节点列表刷新失败；请重新打开节点列表"
	}
	s.mu.Unlock()
	s.notify()
	return res, nil
}

// DismissError clears only the foreground notice, not the daemon's log history.
func (s *Store) DismissError() { s.mu.Lock(); s.lastErr = ""; s.mu.Unlock(); s.notify() }

// RefreshRecentLogs fetches the complete bounded ring, including errors that
// occurred before the UI subscribed or while the window was hidden.
func (s *Store) RefreshRecentLogs(ctx context.Context) error {
	logs, err := s.backend.GetRecentLogs(ctx)
	if err != nil {
		s.setError(err)
		return err
	}
	if len(logs) > MaxUILogLines {
		logs = logs[len(logs)-MaxUILogLines:]
	}
	s.mu.Lock()
	s.logs = logs
	s.mu.Unlock()
	s.notify()
	return nil
}

// PingProfiles runs concurrent TCP latency tests and refreshes the profile list.
func (s *Store) PingProfiles(ctx context.Context, ids []int64) ([]api.PingResult, error) {
	res, err := s.backend.PingProfiles(ctx, api.PingReq{ProfileIDs: ids})
	if err != nil {
		s.setError(err)
		return nil, err
	}
	if list, err := s.backend.ListProfiles(ctx, 0); err == nil {
		s.mu.Lock()
		s.profiles = list
		s.lastErr = ""
		for _, r := range res {
			if r.Error != "" {
				s.lastErr = fmt.Sprintf("测速失败（节点 #%d）：%s", r.ProfileID, r.Error)
				break
			}
		}
		s.mu.Unlock()
		s.notify()
	}
	return res, nil
}

// SaveProfile persists profile edits via IPC and refreshes the list.
func (s *Store) SaveProfile(ctx context.Context, p storage.Profile) (*storage.Profile, error) {
	saved, err := s.backend.SaveProfile(ctx, p)
	if err != nil {
		s.setError(err)
		return nil, err
	}
	if list, err := s.backend.ListProfiles(ctx, 0); err == nil {
		s.mu.Lock()
		s.profiles = list
		s.lastErr = ""
		s.mu.Unlock()
		s.notify()
	}
	return saved, nil
}

// DeleteProfile deletes a profile via IPC and refreshes the list.
func (s *Store) DeleteProfile(ctx context.Context, id int64) error {
	if err := s.backend.DeleteProfile(ctx, id); err != nil {
		s.setError(err)
		return err
	}
	if list, err := s.backend.ListProfiles(ctx, 0); err == nil {
		s.mu.Lock()
		s.profiles = list
		s.lastErr = ""
		s.mu.Unlock()
		s.notify()
	}
	return nil
}

// SelectRouting updates the active routing preset, refreshes its rules, and hot-reloads if currently connected.
func (s *Store) SelectRouting(ctx context.Context, routingID int64) error {
	snap := s.Snapshot()
	if snap.Settings.ActiveRoutingID == routingID {
		return nil
	}
	found := false
	for _, profile := range snap.RoutingProfiles {
		if profile.ID == routingID {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("未找到代理模式")
	}
	// Do not publish the requested mode before the daemon accepts it.
	if snap.Status.Running && snap.Status.ActiveProfileID > 0 {
		st, err := s.backend.StartProfile(ctx, api.StartProfileReq{
			ProfileID: snap.Status.ActiveProfileID, RoutingProfileID: routingID, PreserveProxyMode: true,
		})
		if err != nil {
			if observed, readErr := s.backend.GetStatus(ctx); readErr == nil && observed != nil {
				s.mu.Lock()
				s.status = *observed
				s.mu.Unlock()
			}
			s.setError(err)
			return err
		}
		if st == nil || !st.Running || st.ActiveRoutingID != routingID {
			err := fmt.Errorf("未确认核心已应用所选模式")
			s.setError(err)
			return err
		}
		s.mu.Lock()
		s.status = *st
		s.settings.ActiveRoutingID = routingID
		s.lastErr = ""
		s.mu.Unlock()
	} else {
		next := snap.Settings
		next.ActiveRoutingID = routingID
		if err := s.UpdateSettings(ctx, next); err != nil {
			return err
		}
	}
	rules, err := s.backend.ListRoutingRules(ctx, routingID)
	if err != nil {
		s.setError(err)
		return err
	}
	s.mu.Lock()
	s.routingRules = rules
	s.mu.Unlock()
	s.notify()
	return nil
}

// SaveRoutingRule persists a routing rule and refreshes active routing rules.
func (s *Store) SaveRoutingRule(ctx context.Context, rule storage.RoutingRule) (*storage.RoutingRule, error) {
	saved, err := s.backend.SaveRoutingRule(ctx, rule)
	if err != nil {
		s.setError(err)
		return nil, err
	}
	if rules, err := s.backend.ListRoutingRules(ctx, saved.RoutingProfileID); err == nil {
		s.mu.Lock()
		s.routingRules = rules
		s.lastErr = ""
		s.mu.Unlock()
		s.notify()
	}
	return saved, nil
}

// DeleteRoutingRule deletes a routing rule and refreshes active routing rules.
func (s *Store) DeleteRoutingRule(ctx context.Context, id int64) error {
	if err := s.backend.DeleteRoutingRule(ctx, id); err != nil {
		s.setError(err)
		return err
	}
	s.mu.RLock()
	rid := s.settings.ActiveRoutingID
	s.mu.RUnlock()
	if rules, err := s.backend.ListRoutingRules(ctx, rid); err == nil {
		s.mu.Lock()
		s.routingRules = rules
		s.lastErr = ""
		s.mu.Unlock()
		s.notify()
	}
	return nil
}

// TestRule evaluates a target domain/IP against the active routing preset.
func (s *Store) TestRule(ctx context.Context, target string) (*api.TestRuleResp, error) {
	s.mu.RLock()
	rid := s.settings.ActiveRoutingID
	s.mu.RUnlock()
	return s.backend.TestRule(ctx, api.TestRuleReq{
		RoutingProfileID: rid,
		Target:           target,
	})
}

// PreviewRoutingJSON compiles the selected profile + active routing preset to sing-box JSON.
func (s *Store) PreviewRoutingJSON(ctx context.Context, profileID int64) (string, error) {
	s.mu.RLock()
	routingID := s.settings.ActiveRoutingID
	s.mu.RUnlock()
	return s.backend.PreviewRoutingJSON(ctx, api.PreviewRoutingReq{
		ProfileID:        profileID,
		RoutingProfileID: routingID,
	})
}

// ScanWARP probes Cloudflare WARP endpoints concurrently and stores results.
func (s *Store) ScanWARP(ctx context.Context) ([]api.WARPEndpointResult, error) {
	res, err := s.backend.ScanWARP(ctx)
	if err != nil {
		s.setError(err)
		return nil, err
	}
	s.mu.Lock()
	s.warpResults = res
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return res, nil
}

// CheckServices probes AI/Streaming/Network endpoints concurrently and stores results.
func (s *Store) CheckServices(ctx context.Context) ([]api.ServiceCheckResult, error) {
	res, err := s.backend.CheckServices(ctx)
	if err != nil {
		s.setError(err)
		return nil, err
	}
	s.mu.Lock()
	s.serviceResults = res
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return res, nil
}

// UpdateSettings persists GlobalSettings via IPC and updates local store immediately.
func (s *Store) UpdateSettings(ctx context.Context, next storage.GlobalSettings) error {
	next.TextScalePercent = storage.NormalizeTextScale(next.TextScalePercent)
	if err := s.backend.UpdateSettings(ctx, next); err != nil {
		s.setError(err)
		return err
	}
	s.mu.Lock()
	s.settings = next
	s.status.MixedPort = next.MixedPort
	for _, rp := range s.routingProfiles {
		if rp.ID == next.ActiveRoutingID {
			s.status.ActiveRoutingID = rp.ID
			s.status.RoutingName = rp.Name
			break
		}
	}
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// ClearLocalLogs clears the GUI's displayed log buffer without touching daemon state.
func (s *Store) ClearLocalLogs() {
	s.mu.Lock()
	s.logs = s.logs[:0]
	s.mu.Unlock()
	s.notify()
}

// SavePolicy submits an optimistic revision and only updates the GUI after
// successful daemon acknowledgement, then refreshes actual runtime status.
func (s *Store) SavePolicy(ctx context.Context, next storage.PolicyDocument) error {
	p, err := s.backend.SavePolicy(ctx, next)
	if err != nil {
		if current, e := s.backend.GetPolicy(ctx); e == nil {
			s.mu.Lock()
			s.policy = current.Clone()
			s.mu.Unlock()
		}
		if status, e := s.backend.GetStatus(ctx); e == nil && status != nil {
			s.mu.Lock()
			s.status = *status
			s.mu.Unlock()
		}
		s.setError(err)
		return err
	}
	s.mu.Lock()
	s.policy = p.Clone()
	s.lastErr = ""
	s.mu.Unlock()
	if status, e := s.backend.GetStatus(ctx); e == nil && status != nil {
		s.mu.Lock()
		s.status = *status
		s.mu.Unlock()
	}
	s.notify()
	return nil
}
