package store

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"vthrone/internal/api"
	"vthrone/internal/storage"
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
	ListProfiles(ctx context.Context, groupID int64) ([]storage.Profile, error)
	SaveProfile(ctx context.Context, p storage.Profile) (*storage.Profile, error)
	DeleteProfile(ctx context.Context, id int64) error
	ImportContent(ctx context.Context, req api.ImportReq) (*api.ImportResult, error)
	ListRoutingProfiles(ctx context.Context) ([]storage.RoutingProfile, error)
	PreviewRoutingJSON(ctx context.Context, req api.PreviewRoutingReq) (string, error)
	GetSettings(ctx context.Context) (storage.GlobalSettings, error)
	UpdateSettings(ctx context.Context, s storage.GlobalSettings) error
	GetRecentLogs(ctx context.Context) ([]api.LogEntry, error)
	SubscribeEvents(ctx context.Context, sub api.EventSubReq) (<-chan api.DaemonEvent, error)
}

// Snapshot is an immutable read-only view of application state rendered per frame.
type Snapshot struct {
	Status          api.RuntimeStatus
	Settings        storage.GlobalSettings
	Groups          []storage.Group
	Profiles        []storage.Profile
	RoutingProfiles []storage.RoutingProfile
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
	groups          []storage.Group
	profiles        []storage.Profile
	routingProfiles []storage.RoutingProfile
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
	logs := make([]api.LogEntry, len(s.logs))
	copy(logs, s.logs)
	dl := make([]float32, len(s.dlHistory))
	copy(dl, s.dlHistory)
	ul := make([]float32, len(s.ulHistory))
	copy(ul, s.ulHistory)

	return Snapshot{
		Status:          s.status,
		Settings:        s.settings,
		Groups:          groups,
		Profiles:        profiles,
		RoutingProfiles: routing,
		Logs:            logs,
		DownloadSeries:  dl,
		UploadSeries:    ul,
		LastSubReq:      lastReq,
		Visible:         vis,
		LastError:       s.lastErr,
	}
}

// RefreshAll pulls initial status, settings, groups, profiles, routing presets, and logs.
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
	logs, _ := s.backend.GetRecentLogs(ctx)

	s.mu.Lock()
	s.status = *st
	s.settings = settings
	s.groups = groups
	s.profiles = profiles
	s.routingProfiles = routing
	if len(logs) > MaxUILogLines {
		logs = logs[len(logs)-MaxUILogLines:]
	}
	s.logs = logs
	s.lastErr = ""
	s.mu.Unlock()

	s.notify()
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
			s.applyEvent(ev)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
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

// StartProfile connects the selected profile (and active routing preset).
func (s *Store) StartProfile(ctx context.Context, profileID int64) (*api.RuntimeStatus, error) {
	s.mu.RLock()
	routingID := s.settings.ActiveRoutingID
	s.mu.RUnlock()

	st, err := s.backend.StartProfile(ctx, api.StartProfileReq{
		ProfileID:        profileID,
		RoutingProfileID: routingID,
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
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// ToggleConnection connects the preferred profile if idle, or stops core if running.
func (s *Store) ToggleConnection(ctx context.Context) (connected bool, name string, err error) {
	snap := s.Snapshot()
	if snap.Status.Running {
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
		return false, "", fmt.Errorf("no profiles available; import a share link first")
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
	if req.AllowLAN != nil {
		s.settings.AllowLAN = *req.AllowLAN
	}
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

// ImportContent imports one or more share URIs / Base64 subscription blobs into the target group.
func (s *Store) ImportContent(ctx context.Context, groupID int64, content string) (*api.ImportResult, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("paste a share link or subscription payload first")
	}
	res, err := s.backend.ImportContent(ctx, api.ImportReq{
		GroupID: groupID,
		Content: content,
	})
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

// SelectRouting updates the active routing preset and hot-reloads if currently connected.
func (s *Store) SelectRouting(ctx context.Context, routingID int64) error {
	snap := s.Snapshot()
	next := snap.Settings
	next.ActiveRoutingID = routingID
	if err := s.UpdateSettings(ctx, next); err != nil {
		return err
	}
	if snap.Status.Running && snap.Status.ActiveProfileID > 0 {
		_, err := s.StartProfile(ctx, snap.Status.ActiveProfileID)
		return err
	}
	return nil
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

// UpdateSettings persists GlobalSettings via IPC and updates local store immediately.
func (s *Store) UpdateSettings(ctx context.Context, next storage.GlobalSettings) error {
	if err := s.backend.UpdateSettings(ctx, next); err != nil {
		s.setError(err)
		return err
	}
	s.mu.Lock()
	s.settings = next
	s.status.AllowLAN = next.AllowLAN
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
