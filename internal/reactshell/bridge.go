// Package reactshell exposes an explicit, typed desktop UI bridge. No method
// dispatches arbitrary HTTP requests, shell commands, or caller-chosen paths.
package reactshell

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"veyra/internal/api"
	"veyra/internal/appupdate"
	"veyra/internal/core/builder"
	"veyra/internal/core/drivers/mihomo"
	"veyra/internal/core/overlayjs"
	"veyra/internal/diagnostics"
	"veyra/internal/storage"
	"veyra/internal/store"
	"veyra/internal/tunname"
)

type Capabilities struct {
	AutoStart      *bool  `json:"auto_start,omitempty"`
	Tray           bool   `json:"tray"`
	DefaultTUNName string `json:"default_tun_name"`
	ResumingTUN    int64  `json:"resuming_tun_profile,omitempty"`
}
type Snapshot struct {
	Status          api.RuntimeStatus        `json:"status"`
	Settings        storage.GlobalSettings   `json:"settings"`
	Policy          storage.PolicyDocument   `json:"policy"`
	SteamGroups     []builder.SteamGroup     `json:"steam_groups"`
	Groups          []storage.Group          `json:"groups"`
	Profiles        []storage.Profile        `json:"profiles"`
	RoutingProfiles []storage.RoutingProfile `json:"routing_profiles"`
	RoutingRules    []storage.RoutingRule    `json:"routing_rules"`
	Connections     []api.ActiveConnection   `json:"connections"`
	WARPResults     []api.WARPEndpointResult `json:"warp_results"`
	ServiceResults  []api.ServiceCheckResult `json:"service_results"`
	Logs            []api.LogEntry           `json:"logs"`
	Visible         bool                     `json:"visible"`
	LastError       string                   `json:"last_error"`
	StatusVerified  bool                     `json:"status_verified"`
	StatusError     string                   `json:"status_error"`
	AppVersion      string                   `json:"app_version"`
	Capabilities    Capabilities             `json:"capabilities"`
}
type ToggleResult struct {
	Connected bool   `json:"connected"`
	Name      string `json:"name"`
}
type DiagnosticsResult struct {
	Path    string `json:"path"`
	IPC     string `json:"ipc"`
	LogRead string `json:"log_read"`
	Events  int    `json:"events"`
}

// Bridge is the sole Wails bound object. It contains no exported fields or
// generic method/path dispatch; IPC endpoint and bearer token stay in Go.
type Bridge struct {
	ctx         context.Context
	cancel      context.CancelFunc
	client      *api.Client
	store       *store.Store
	updater     *appupdate.Manager
	diagnostics *diagnostics.Exporter
	version     string
	mutations   sync.Mutex
	benchMu     sync.Mutex
	benchCancel context.CancelFunc
	pingSlots   chan struct{}
	ready       sync.Once
	hostMu      sync.RWMutex
	emit        func(string, any)
	clipboard   func() (string, error)
	copyText    func(string) error
	openJSON    func() (string, error)
	saveJSON    func(string, string) (string, error)
	quit        func()
	restartTUN  func(int64, func() error) error
	closeWindow func()
	caps        Capabilities
}

func newBridge(parent context.Context, client *api.Client, version, dataDir string) *Bridge {
	ctx, cancel := context.WithCancel(parent)
	b := &Bridge{ctx: ctx, cancel: cancel, client: client, version: version, updater: appupdate.New(filepath.Join(dataDir, "updates"), version), diagnostics: diagnostics.New(client, dataDir, version)}
	b.pingSlots = make(chan struct{}, 16)
	b.store = store.New(client, func() { b.event("veyra:state", nil) })
	return b
}
func (b *Bridge) start() {
	ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
	_ = b.store.RefreshAll(ctx)
	cancel()
	b.store.StartStream(b.ctx)
}
func (b *Bridge) close() {
	b.cancel()
	b.store.Close()
}
func (b *Bridge) event(name string, value any) {
	b.hostMu.RLock()
	emit := b.emit
	b.hostMu.RUnlock()
	if emit != nil {
		emit(name, value)
	}
}
func (b *Bridge) context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(b.ctx, 25*time.Second)
}
func mutate[T any](b *Bridge, fn func(context.Context) (T, error)) (T, error) {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	ctx, cancel := b.context()
	defer cancel()
	return fn(ctx)
}
func query[T any](b *Bridge, fn func(context.Context) (T, error)) (T, error) {
	ctx, cancel := b.context()
	defer cancel()
	return fn(ctx)
}
func mutation(b *Bridge, fn func(context.Context) error) error {
	_, err := mutate(b, func(ctx context.Context) (struct{}, error) { return struct{}{}, fn(ctx) })
	return err
}
func (b *Bridge) Snapshot() Snapshot {
	s := b.store.Snapshot()
	// Never report a cache as verified runtime state if IPC is unavailable.
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Second)
	defer cancel()
	status, err := b.client.GetStatus(ctx)
	fresh := err == nil && status != nil
	statusError := ""
	if fresh {
		s.Status = *status
		if status.AppBuild != "" && status.AppBuild != b.version {
			fresh = false
			statusError = status.CheckBuild(b.version).Error()
		} else if runtime.GOOS == "windows" && status.WindowsTUNAccess == "" {
			statusError = "当前仍连接着旧版后台。请从托盘退出旧版 Veyra 和 Velora，再启动新版 velora.exe。"
		}
		b.ready.Do(func() { fmt.Fprintln(os.Stderr, "Velora React bridge ready") })
	} else {
		statusError = "无法读取当前核心状态；以下为最近一次记录"
	}
	b.hostMu.RLock()
	caps := b.caps
	b.hostMu.RUnlock()
	caps.AutoStart = startupStatus()
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		caps.DefaultTUNName = tunname.Default
	}
	summarizeGroups(s.Groups)
	summarizeProfiles(s.Profiles)
	return Snapshot{
		Status: s.Status, Settings: publicSettings(s.Settings), Policy: s.Policy, Groups: s.Groups, Profiles: s.Profiles,
		SteamGroups: builder.SteamGroups(), RoutingProfiles: s.RoutingProfiles, RoutingRules: s.RoutingRules, Connections: s.Connections,
		WARPResults: s.WARPResults, ServiceResults: s.ServiceResults, Logs: s.Logs,
		Visible: s.Visible, LastError: s.LastError, StatusVerified: fresh, StatusError: statusError, AppVersion: b.version, Capabilities: caps,
	}
}
func (b *Bridge) RefreshAll() error         { return mutation(b, b.store.RefreshAll) }
func (b *Bridge) RefreshConnections() error { return mutation(b, b.store.RefreshConnections) }

// ListLiveConnections reads the current daemon connection list, never a
// cached store snapshot. Short timeout prevents an unavailable core from
// silently presenting old connections or blocking other UI mutations.
func (b *Bridge) ListLiveConnections() ([]api.ActiveConnection, error) {
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Second)
	defer cancel()
	return b.client.ListConnections(ctx)
}
func (b *Bridge) SetVisible(v bool)                      { b.store.SetVisible(v) }
func (b *Bridge) DismissError()                          { b.store.DismissError() }
func (b *Bridge) GetStatus() (*api.RuntimeStatus, error) { return query(b, b.client.GetStatus) }
func (b *Bridge) GetSettings() (storage.GlobalSettings, error) {
	settings, err := query(b, b.client.GetSettings)
	return publicSettings(settings), err
}
func (b *Bridge) ListProfiles(groupID int64) ([]storage.Profile, error) {
	list, err := query(b, func(ctx context.Context) ([]storage.Profile, error) { return b.client.ListProfiles(ctx, groupID) })
	summarizeProfiles(list)
	return list, err
}
func (b *Bridge) ListGroups() ([]storage.Group, error) {
	list, err := query(b, b.client.ListGroups)
	summarizeGroups(list)
	return list, err
}
func (b *Bridge) ListRoutingProfiles() ([]storage.RoutingProfile, error) {
	return query(b, b.client.ListRoutingProfiles)
}
func (b *Bridge) ListRoutingRules(id int64) ([]storage.RoutingRule, error) {
	return query(b, func(ctx context.Context) ([]storage.RoutingRule, error) { return b.client.ListRoutingRules(ctx, id) })
}

func (b *Bridge) startProfile(ctx context.Context, id int64) (*api.RuntimeStatus, error) {
	if id <= 0 {
		return nil, errors.New("请选择有效节点")
	}
	started, err := b.store.StartProfile(ctx, id)
	if err != nil {
		return nil, err
	}
	actual, err := b.client.GetStatus(ctx)
	if err != nil || actual == nil || !actual.Running || actual.ActiveProfileID != id || actual.CoreExternal {
		return nil, errors.New("未确认目标节点实际运行")
	}
	if started.TUNEnabled && (!actual.TUNEnabled || actual.TUNState != "active") {
		return nil, errors.New("未确认 TUN 实际接管，请检查路由状态")
	}
	return actual, nil
}
func mutateConnection[T any](b *Bridge, fn func(context.Context) (T, error)) (T, error) {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	ctx, cancel := context.WithTimeout(b.ctx, b.store.ConnectionTimeout(25*time.Second))
	defer cancel()
	return fn(ctx)
}
func (b *Bridge) StartProfile(id int64) (*api.RuntimeStatus, error) {
	return mutateConnection(b, func(ctx context.Context) (*api.RuntimeStatus, error) { return b.startProfile(ctx, id) })
}
func (b *Bridge) stopCore(ctx context.Context) error {
	// Avoid Store.StopCore's legacy fallback, which may invent a stopped
	// state after an unsuccessful runtime readback.
	if err := b.client.StopCore(ctx); err != nil {
		return err
	}
	actual, err := b.client.GetStatus(ctx)
	if err != nil || actual == nil {
		return errors.New("核心停止请求已返回，但实际状态无法确认")
	}
	if actual.Running || actual.SystemProxy || actual.TUNEnabled || (actual.TUNState != "off" && actual.TUNState != "") {
		return errors.New("未确认核心、系统代理和 TUN 已恢复")
	}
	return b.store.RefreshAll(ctx)
}
func (b *Bridge) StopCore() error { return mutation(b, b.stopCore) }
func (b *Bridge) CheckConnection() (*api.RuntimeStatus, error) {
	return mutate(b, b.client.CheckConnection)
}
func (b *Bridge) ToggleConnection() (ToggleResult, error) {
	return mutateConnection(b, func(ctx context.Context) (ToggleResult, error) {
		actual, err := b.client.GetStatus(ctx)
		if err != nil || actual == nil {
			return ToggleResult{}, errors.New("当前核心状态无法确认")
		}
		if actual.Running {
			if err = b.stopCore(ctx); err != nil {
				return ToggleResult{}, err
			}
			return ToggleResult{Connected: false, Name: actual.ActiveName}, nil
		}
		s := b.store.Snapshot()
		id := s.Settings.ActiveProfileID
		if id <= 0 && len(s.Profiles) > 0 {
			id = s.Profiles[0].ID
		}
		if id <= 0 {
			return ToggleResult{}, errors.New("当前没有可用节点")
		}
		st, err := b.startProfile(ctx, id)
		if err != nil {
			return ToggleResult{}, err
		}
		return ToggleResult{Connected: st.Running, Name: st.ActiveName}, nil
	})
}
func (b *Bridge) SetProxyMode(req api.ProxyModeReq) error {
	return mutation(b, func(ctx context.Context) error {
		if err := b.store.SetProxyMode(ctx, req); err != nil {
			return err
		}
		actual, err := b.client.GetStatus(ctx)
		if err != nil || actual == nil {
			return errors.New("代理模式实际状态无法确认")
		}
		if req.TUNOnConnect != nil && actual.TUNOnConnect != *req.TUNOnConnect {
			return errors.New("未确认 TUN 预选已保存，请从托盘退出旧版后台后重试")
		}
		if req.SystemProxy != nil && actual.SystemProxy != *req.SystemProxy || req.TUNEnabled != nil && actual.TUNEnabled != *req.TUNEnabled || req.AllowLAN != nil && actual.AllowLAN != *req.AllowLAN || req.KillSwitch != nil && actual.KillSwitch != *req.KillSwitch {
			return errors.New("代理模式未确认生效")
		}
		return nil
	})
}
func (b *Bridge) SelectRouting(id int64) error {
	return mutation(b, func(ctx context.Context) error { return b.store.SelectRouting(ctx, id) })
}
func (b *Bridge) UpdateSettings(s storage.GlobalSettings) error {
	return mutation(b, func(ctx context.Context) error {
		if s.LANPassword == savedPassword {
			current, err := b.client.GetSettings(ctx)
			if err != nil {
				return err
			}
			s.LANPassword = current.LANPassword
		}
		switch s.UIFontMode {
		case "system":
			s.UIFontFamily = ""
		case "custom":
			families, err := b.FontFamilies()
			if err != nil {
				return err
			}
			found := false
			for _, name := range families {
				if strings.EqualFold(name, s.UIFontFamily) {
					s.UIFontFamily = name
					found = true
					break
				}
			}
			if !found {
				return errors.New("所选字体不在本机已安装字体族中，请选用系统字体或重新选择")
			}
		default:
			return errors.New("请选择系统字体或已安装的自定义字体")
		}
		if err := b.store.UpdateSettings(ctx, s); err != nil {
			return err
		}
		return b.store.RefreshAll(ctx)
	})
}
func (b *Bridge) SaveGroup(g storage.Group) (*storage.Group, error) {
	if g.SubURL == "…" || strings.HasSuffix(g.SubURL, "/…") {
		return nil, errors.New("请重新打开订阅编辑器")
	}
	return mutate(b, func(ctx context.Context) (*storage.Group, error) {
		saved, err := b.store.SaveGroup(ctx, g)
		if saved != nil {
			list := []storage.Group{*saved}
			summarizeGroups(list)
			saved = &list[0]
		}
		return saved, err
	})
}
func (b *Bridge) DeleteGroup(id int64) error {
	return mutation(b, func(ctx context.Context) error { return b.store.DeleteGroup(ctx, id) })
}
func (b *Bridge) UpdateSubscription(id int64) (*api.UpdateSubResp, error) {
	return mutate(b, func(ctx context.Context) (*api.UpdateSubResp, error) { return b.store.UpdateSubscription(ctx, id) })
}
func (b *Bridge) ImportContent(groupID int64, content string) (*api.ImportResult, error) {
	return mutate(b, func(ctx context.Context) (*api.ImportResult, error) {
		result, err := b.store.ImportContent(ctx, groupID, content)
		if result != nil {
			summarizeProfiles(result.Imported)
		}
		return result, err
	})
}

// PingOne requests exactly one node independently. Parallel workers can
// return results immediately without holding the global mutation mutex.
func (b *Bridge) PingOne(id int64) (api.PingResult, error) {
	if id <= 0 {
		return api.PingResult{}, errors.New("无效节点")
	}
	ctx, cancel := context.WithTimeout(b.ctx, 90*time.Second)
	defer cancel()
	select {
	case b.pingSlots <- struct{}{}:
		defer func() { <-b.pingSlots }()
	case <-ctx.Done():
		return api.PingResult{}, errors.New("测速请求已取消")
	}
	result, err := b.client.PingProfiles(ctx, api.PingReq{ProfileIDs: []int64{id}})
	if err != nil {
		return api.PingResult{}, err
	}
	if len(result) != 1 || result[0].ProfileID != id {
		return api.PingResult{}, errors.New("未收到请求节点的测速结果")
	}
	return result[0], nil
}

// Legacy batch bridge remains available, but divides requests into waves
// with independent deadlines rather than imposing one 25-second budget.
func (b *Bridge) PingProfiles(ids []int64) ([]api.PingResult, error) {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
	settings, err := b.client.GetSettings(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	if len(ids) == 0 {
		profiles, e := b.client.ListProfiles(ctx, 0)
		if e != nil {
			cancel()
			return nil, e
		}
		for _, p := range profiles {
			ids = append(ids, p.ID)
		}
	}
	cancel()
	if len(ids) > 1000 {
		return nil, errors.New("单次最多测试 1000 个节点")
	}
	concurrency := settings.TestConcurrency
	if concurrency < 1 || concurrency > 16 {
		concurrency = 8
	}
	out := make([]api.PingResult, 0, len(ids))
	for i := 0; i < len(ids); i += concurrency {
		end := i + concurrency
		if end > len(ids) {
			end = len(ids)
		}
		batch, done := context.WithTimeout(b.ctx, 90*time.Second)
		results, e := b.store.PingProfiles(batch, ids[i:end])
		done()
		if e != nil {
			return out, e
		}
		out = append(out, results...)
	}
	return out, nil
}
func (b *Bridge) SaveProfile(p storage.Profile) (*storage.Profile, error) {
	var flags struct {
		Summary bool `json:"summary_only"`
	}
	if json.Unmarshal([]byte(p.ConfigJSON), &flags) == nil && flags.Summary {
		return nil, errors.New("请重新打开节点编辑器")
	}
	return mutate(b, func(ctx context.Context) (*storage.Profile, error) {
		saved, err := b.store.SaveProfile(ctx, p)
		if saved != nil {
			list := []storage.Profile{*saved}
			summarizeProfiles(list)
			saved = &list[0]
		}
		return saved, err
	})
}
func (b *Bridge) DeleteProfile(id int64) error {
	return mutation(b, func(ctx context.Context) error { return b.store.DeleteProfile(ctx, id) })
}
func (b *Bridge) SaveRoutingRule(r storage.RoutingRule) (*storage.RoutingRule, error) {
	return mutate(b, func(ctx context.Context) (*storage.RoutingRule, error) { return b.store.SaveRoutingRule(ctx, r) })
}
func (b *Bridge) DeleteRoutingRule(id int64) error {
	return mutation(b, func(ctx context.Context) error { return b.store.DeleteRoutingRule(ctx, id) })
}
func (b *Bridge) SetFavorite(id int64, favorite bool) error {
	return mutation(b, func(ctx context.Context) error {
		if err := b.client.SetFavorite(ctx, id, favorite); err != nil {
			return err
		}
		return b.store.RefreshAll(ctx)
	})
}

func (b *Bridge) UpdateRuleSets() error {
	return mutation(b, b.client.UpdateRuleSets)
}
func (b *Bridge) SearchRuleSet(tag, filter string, offset int) (*api.RuleSetPage, error) {
	return query(b, func(ctx context.Context) (*api.RuleSetPage, error) {
		return b.client.SearchRuleSet(ctx, tag, filter, offset)
	})
}
func (b *Bridge) TestRule(req api.TestRuleReq) (*api.TestRuleResp, error) {
	return query(b, func(ctx context.Context) (*api.TestRuleResp, error) {
		if req.RoutingProfileID <= 0 {
			req.RoutingProfileID = b.store.Snapshot().Settings.ActiveRoutingID
		}
		return b.client.TestRule(ctx, req)
	})
}
func (b *Bridge) PreviewRoutingJSON(req api.PreviewRoutingReq) (string, error) {
	return query(b, func(ctx context.Context) (string, error) {
		if req.RoutingProfileID <= 0 {
			req.RoutingProfileID = b.store.Snapshot().Settings.ActiveRoutingID
		}
		return b.client.PreviewRoutingJSON(ctx, req)
	})
}
func (b *Bridge) GetPolicy() (storage.PolicyDocument, error) { return query(b, b.client.GetPolicy) }
func (b *Bridge) SavePolicy(p storage.PolicyDocument) (storage.PolicyDocument, error) {
	return mutate(b, func(ctx context.Context) (storage.PolicyDocument, error) {
		if err := b.store.SavePolicy(ctx, p); err != nil {
			return storage.PolicyDocument{}, err
		}
		return b.client.GetPolicy(ctx)
	})
}
func (b *Bridge) CloseConnection(id string) error {
	return mutation(b, func(ctx context.Context) error { return b.store.CloseConnection(ctx, id) })
}
func (b *Bridge) RefreshRecentLogs() error                    { return mutation(b, b.store.RefreshRecentLogs) }
func (b *Bridge) ClearLocalLogs()                             { b.store.ClearLocalLogs() }
func (b *Bridge) ScanWARP() ([]api.WARPEndpointResult, error) { return mutate(b, b.store.ScanWARP) }
func (b *Bridge) CheckServices() ([]api.ServiceCheckResult, error) {
	return mutate(b, b.store.CheckServices)
}

func (b *Bridge) ManagedCoreCatalog() (api.ManagedCoreCatalog, error) {
	return query(b, b.store.ManagedCoreCatalog)
}
func (b *Bridge) CheckCoreRelease(kind string) (api.ManagedCoreRelease, error) {
	return query(b, func(ctx context.Context) (api.ManagedCoreRelease, error) { return b.store.CheckCoreRelease(ctx, kind) })
}
func (b *Bridge) InstallCore(req api.ManagedCoreRequest) (api.ManagedCoreVersion, error) {
	return mutate(b, func(ctx context.Context) (api.ManagedCoreVersion, error) { return b.store.InstallCore(ctx, req) })
}
func (b *Bridge) NativeCoreConfig(kind string) (api.ManagedCoreConfig, error) {
	return query(b, func(ctx context.Context) (api.ManagedCoreConfig, error) { return b.store.NativeCoreConfig(ctx, kind) })
}

// Native config checks and a subsequent verified restart can both need
// geodata downloads. Keep a bounded budget for the whole user operation.
func (b *Bridge) nativeMutation(fn func(context.Context) error) error {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Minute)
	defer cancel()
	return fn(ctx)
}
func (b *Bridge) SaveNativeCoreConfig(req api.ManagedCoreRequest) error {
	return b.nativeMutation(func(ctx context.Context) error { return b.store.SaveNativeCoreConfig(ctx, req) })
}
func (b *Bridge) StartNativeCore(req api.ManagedCoreRequest) error {
	return b.nativeMutation(func(ctx context.Context) error { return b.store.StartNativeCore(ctx, req) })
}
func (b *Bridge) SetNativeCoreMode(mode string) error {
	return mutation(b, func(ctx context.Context) error { return b.store.SetNativeCoreMode(ctx, mode) })
}
func (b *Bridge) NativeRuleTargets() (api.NativeRuleTargets, error) {
	return query(b, b.store.NativeRuleTargets)
}
func (b *Bridge) AssignConnectionRule(req api.NativeRuleRequest) error {
	return mutation(b, func(ctx context.Context) error {
		if _, err := b.client.AssignConnectionRule(ctx, req); err != nil {
			return err
		}
		if err := b.store.RefreshAll(ctx); err != nil {
			return errors.New("分流规则已保存，请刷新查看最新状态")
		}
		return nil
	})
}
func (b *Bridge) AssignNativeRule(req api.NativeRuleRequest) error {
	return b.nativeMutation(func(ctx context.Context) error { return b.store.AssignNativeRule(ctx, req) })
}

func (b *Bridge) ListBackups() (api.BackupListResp, error) { return query(b, b.store.ListBackups) }
func (b *Bridge) CreateBackup(pass string) (api.BackupEntry, error) {
	return mutate(b, func(ctx context.Context) (api.BackupEntry, error) { return b.store.CreateBackup(ctx, pass) })
}
func (b *Bridge) PreviewBackup(req api.BackupRequest) (api.BackupPreviewResp, error) {
	return query(b, func(ctx context.Context) (api.BackupPreviewResp, error) { return b.store.PreviewBackup(ctx, req) })
}
func (b *Bridge) RestoreBackup(req api.BackupRequest) (api.BackupRestoreResp, error) {
	return mutate(b, func(ctx context.Context) (api.BackupRestoreResp, error) { return b.store.RestoreBackup(ctx, req) })
}

func (b *Bridge) CheckAppUpdate(channel string) (appupdate.Status, error) {
	return query(b, func(ctx context.Context) (appupdate.Status, error) { return b.updater.Check(ctx, channel) })
}
func (b *Bridge) DownloadAppUpdate(channel, version string) (appupdate.Downloaded, error) {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	ctx, cancel := context.WithTimeout(b.ctx, 4*time.Minute)
	defer cancel()
	return b.updater.Download(ctx, channel, version, func(p appupdate.Progress) { b.event("veyra:update-progress", p) })
}
func (b *Bridge) ResolveAppUpdate(version string) (appupdate.Downloaded, error) {
	return b.updater.Resolve(version)
}
func (b *Bridge) ExportDiagnostics() (DiagnosticsResult, error) {
	return query(b, func(ctx context.Context) (DiagnosticsResult, error) {
		r, err := b.diagnostics.ExportWithSummary(ctx)
		return DiagnosticsResult{Path: r.Path, IPC: r.IPC, LogRead: r.LogRead, Events: r.Events}, err
	})
}
func (b *Bridge) BuiltinMihomoScript() string { return overlayjs.BuiltinMihomo }

func (b *Bridge) PreviewJS(kind, raw, script string, trusted bool) (string, error) {
	if !trusted {
		return "", overlayjs.ErrTrustRequired
	}
	if kind != "mihomo" && kind != "sing-box" && kind != "xray" {
		return "", errors.New("不支持该原生核心")
	}
	if len(raw) > overlayjs.MaxConfigBytes || len(script) > overlayjs.MaxScriptBytes {
		return "", overlayjs.ErrInput
	}
	data := []byte(raw)
	if kind == "mihomo" {
		var err error
		data, err = mihomo.OverlayJSON(data)
		if err != nil {
			return "", err
		}
	}
	return query(b, func(ctx context.Context) (string, error) {
		out, err := overlayjs.Preview(ctx, overlayjs.Request{Config: json.RawMessage(data), Script: script, ProfileName: kind, Trusted: trusted})
		return string(out), err
	})
}
func (b *Bridge) ImportPolicyJSON(text string) (storage.PolicyDocument, error) {
	s := b.store.Snapshot()
	return builder.ImportPolicyJSON([]byte(text), s.Policy, s.Profiles)
}
func (b *Bridge) ExportPolicyJSON(p storage.PolicyDocument) (string, error) {
	valid, err := builder.ValidatePolicy(p, b.store.Snapshot().Profiles)
	if err != nil {
		return "", err
	}
	raw, err := json.MarshalIndent(valid, "", "  ")
	return string(raw), err
}
func (b *Bridge) ExportGroupJSON(p storage.PolicyDocument) (string, error) {
	raw, err := builder.ExportGroupJSON(p, b.store.Snapshot().Profiles)
	return string(raw), err
}
func (b *Bridge) NativeJSON(kind, raw string) (string, error) {
	if len(raw) > overlayjs.MaxConfigBytes {
		return "", errors.New("原生配置超过 1 MiB")
	}
	switch kind {
	case "mihomo":
		out, err := mihomo.OverlayJSON([]byte(raw))
		return string(out), err
	case "sing-box", "xray":
		raw = strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, "{") || !json.Valid([]byte(raw)) {
			return "", errors.New("原生配置必须为 JSON 对象")
		}
		var out bytes.Buffer
		if err := json.Indent(&out, []byte(raw), "", "  "); err != nil {
			return "", err
		}
		return out.String(), nil
	default:
		return "", errors.New("不支持该原生核心")
	}
}

// Quit is an explicit UI exit, distinct from a close-to-tray request.
func (b *Bridge) Quit() error {
	b.hostMu.RLock()
	f := b.quit
	b.hostMu.RUnlock()
	if f == nil {
		return errors.New("桌面窗口尚未就绪")
	}
	f()
	return nil
}

// CloseWindow follows the native window close policy, including close-to-tray.
func (b *Bridge) CloseWindow() error {
	b.hostMu.RLock()
	f := b.closeWindow
	b.hostMu.RUnlock()
	if f == nil {
		return errors.New("桌面窗口尚未就绪")
	}
	f()
	return nil
}

func (b *Bridge) ReorderRoutingRules(rid int64, ids []int64) error {
	return mutation(b, func(ctx context.Context) error {
		if err := b.client.ReorderRoutingRules(ctx, rid, ids); err != nil {
			return err
		}
		return b.store.RefreshAll(ctx)
	})
}
