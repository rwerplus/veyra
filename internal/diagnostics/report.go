// Package diagnostics produces a local, privacy-minimized diagnostic report.
// It does not test external connectivity, inspect configurations or change
// networking. Raw IPC errors and arbitrary log text are never serialized.
package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"veyra/internal/api"
)

type Backend interface {
	GetStatus(context.Context) (*api.RuntimeStatus, error)
	GetRecentLogs(context.Context) ([]api.LogEntry, error)
}

type Exporter struct {
	backend Backend
	dataDir string
	version string
}

func New(backend Backend, dataDir, version string) *Exporter {
	return &Exporter{backend: backend, dataDir: dataDir, version: version}
}

type Report struct {
	Schema      int       `json:"schema"`
	GeneratedAt time.Time `json:"generated_at"`
	AppVersion  string    `json:"app_version"`
	OS          string    `json:"os"`
	Arch        string    `json:"arch"`
	IPC         string    `json:"ipc_status_read"`
	Runtime     *Runtime  `json:"runtime,omitempty"`
	LogRead     string    `json:"daemon_log_read"`
	Logs        []Event   `json:"events"`
	Omitted     int       `json:"omitted_events"`
	Unchecked   []string  `json:"unchecked"`
}
type Runtime struct {
	Running     bool   `json:"core_running"`
	CoreKind    string `json:"core_kind"`
	CoreVersion string `json:"core_version"`
	External    bool   `json:"external_core"`
	MixedPort   int    `json:"reported_mixed_port,omitempty"`
	SystemProxy bool   `json:"reported_system_proxy_enabled"`
	TUNEnabled  bool   `json:"managed_tun_enabled"`
	TUNState    string `json:"managed_tun_state"`
	KillSwitch  bool   `json:"reported_kill_switch"`
}
type Event struct {
	Timestamp int64  `json:"unix_time"`
	Level     string `json:"level"`
	Category  string `json:"category"`
	Code      string `json:"code"`
}

var versionPattern = regexp.MustCompile(`^v?[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}([.-](alpha|beta|rc|test|dev|m)([.-]?[0-9]{1,5})?)?$`)

func knownVersion(s string) string {
	if s == "dev" || versionPattern.MatchString(s) {
		return s
	}
	return "unknown"
}

func known(s string, values ...string) string {
	for _, v := range values {
		if s == v {
			return v
		}
	}
	return "unknown"
}

// Collect uses fresh authenticated daemon reads. A failed read does not
// substitute an older snapshot or report idle/disabled as a known result.
func (e *Exporter) Collect(ctx context.Context) Report {
	r := Report{
		Schema: 1, GeneratedAt: time.Now().UTC(), AppVersion: knownVersion(e.version),
		OS: runtime.GOOS, Arch: runtime.GOARCH, IPC: "unchecked", LogRead: "unchecked",
		Logs:      []Event{},
		Unchecked: []string{"daemon_privilege", "independent_local_port_listener", "system_proxy_ownership_or_endpoint", "independent_tun_route_probe", "external_connectivity", "dns_connectivity", "kill_switch_enforcement"},
	}
	if e.backend == nil {
		return r
	}
	statusCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	st, err := e.backend.GetStatus(statusCtx)
	cancel()
	if err != nil || st == nil {
		r.IPC = "unavailable"
	} else {
		r.IPC = "ready"
		port := st.MixedPort
		if port < 1 || port > 65535 {
			port = 0
		}
		r.Runtime = &Runtime{
			Running: st.Running, CoreKind: known(st.CoreType, "sing-box", "mihomo", "xray"),
			CoreVersion: knownVersion(st.CoreVersion), External: st.CoreExternal, MixedPort: port,
			SystemProxy: st.SystemProxy, TUNEnabled: st.TUNEnabled,
			TUNState:   known(st.TUNState, "active", "off", "restore_failed"),
			KillSwitch: st.KillSwitch,
		}
	}
	logCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	entries, err := e.backend.GetRecentLogs(logCtx)
	cancel()
	if err != nil {
		r.LogRead = "unavailable"
		return r
	}
	r.LogRead = "ready"
	// Bound export even if a server returns more than the normal ring limit.
	if len(entries) > 5000 {
		r.Omitted += len(entries) - 5000
		entries = entries[len(entries)-5000:]
	}
	for _, entry := range entries {
		if event, ok := classify(entry); ok {
			r.Logs = append(r.Logs, event)
		} else {
			r.Omitted++
		}
	}
	return r
}

// classify never emits a message or a user-controlled substring. Prefix
// recognition deliberately throws away even the part that follows a known
// diagnostic label. Unknown core strings remain a generic event.
func classify(e api.LogEntry) (Event, bool) {
	category := known(e.Source, "daemon", "core", "sing-box", "sysproxy", "tun", "guard", "inbound", "sub", "import", "profiles", "groups", "routing", "policy", "settings", "ping", "tools")
	// Connection records and arbitrary sources are excluded entirely.
	if category == "unknown" {
		return Event{}, false
	}
	level := known(strings.ToLower(e.Level), "trace", "debug", "info", "warn", "error", "fatal", "panic")
	code := "event_redacted"
	switch category {
	case "daemon", "core", "sing-box", "tun", "sysproxy":
		for _, pattern := range []struct{ prefix, code string }{
			{"Velora 核心守护进程已初始化", "daemon_initialized"},
			{"本地代理核心已启动", "local_core_started"},
			{"已断开核心连接并恢复系统代理", "core_stopped"},
			{"节点配置校验失败", "configuration_invalid"},
			{"启动节点失败", "core_start_failed"},
			{"独立核心意外退出", "external_core_exit"},
			{"启动失败且原配置恢复失败", "rollback_failed"},
			{"核心已停止，但系统代理恢复失败", "proxy_restore_failed"},
			{"核心已启动，但系统代理设置失败", "proxy_apply_failed"},
			{"恢复系统代理失败", "proxy_restore_failed"},
			{"TUN 双栈网卡及探测路由已核实启用", "tun_active_verified"},
			{"TUN 网卡地址与探测路由已核实恢复", "tun_restored_verified"},
			{"核心停止后 TUN 探测路由恢复未确认", "tun_restore_unconfirmed"},
			{"已停止核心并核实 TUN 网卡地址及探测路由恢复", "tun_restored_verified"},
			{"TUN 路由读回失败", "tun_readback_failed"},
			{"节点要求跳过 TLS", "tls_verification_required"},
			{"TLS 握手或证书校验失败", "tls_failed"},
			{"远端认证失败", "authentication_failed"},
			{"代理连通性检测未返回预期 HTTP 204", "probe_http_status"},
			{"本地代理端口已被占用", "port_conflict"},
			{"目标连接被拒绝", "connection_refused"},
			{"连接超时", "timeout"},
			{"DNS 解析或域名连接失败", "dns_failed"},
			{"目标网络不可达", "network_unreachable"},
			{"混淆配置或握手错误", "obfs_failed"},
			{"内核不支持此协议或配置参数", "unsupported_configuration"},
			{"内核权限不足", "permission_failed"},
			{"内核配置校验或初始化失败", "configuration_invalid"},
		} {
			if strings.HasPrefix(e.Message, pattern.prefix) {
				code = pattern.code
				break
			}
		}
	}
	return Event{Timestamp: e.Timestamp, Level: level, Category: category, Code: code}, true
}

// Export saves only a fresh minimized report under a new private directory.
// It never overwrites existing reports. A canceled or failed write removes
// only the new staging file/directory; no raw error is included in the report.
type ExportResult struct {
	Path    string
	IPC     string
	LogRead string
	Events  int
}

func (e *Exporter) Export(ctx context.Context) (string, error) {
	result, err := e.ExportWithSummary(ctx)
	return result.Path, err
}

func (e *Exporter) ExportWithSummary(ctx context.Context) (ExportResult, error) {
	r := e.Collect(ctx)
	if err := ctx.Err(); err != nil {
		return ExportResult{}, err
	}
	if e.dataDir == "" {
		return ExportResult{}, errors.New("诊断存储目录未初始化")
	}
	if err := api.PreparePrivateDir(e.dataDir); err != nil {
		return ExportResult{}, errors.New("应用数据目录不可安全写入")
	}
	root := filepath.Join(e.dataDir, "diagnostics")
	if err := api.PreparePrivateDir(root); err != nil {
		return ExportResult{}, errors.New("诊断目录不可安全写入")
	}
	dir, err := os.MkdirTemp(root, "report-"+r.GeneratedAt.Format("20060102-150405")+"-")
	if err != nil {
		return ExportResult{}, errors.New("无法创建独立诊断目录")
	}
	complete := false
	tmp := filepath.Join(dir, ".report.tmp")
	defer func() {
		if !complete {
			_ = os.Remove(tmp)
			_ = os.Remove(dir)
		}
	}()
	if err := api.PreparePrivateDir(dir); err != nil {
		return ExportResult{}, errors.New("无法保护诊断目录")
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ExportResult{}, errors.New("无法创建诊断文件")
	}
	defer f.Close()
	if err = api.SecurePrivateFile(tmp); err != nil {
		return ExportResult{}, errors.New("无法保护诊断文件")
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(r); err != nil {
		return ExportResult{}, errors.New("无法写入诊断文件")
	}
	if err = f.Sync(); err != nil {
		return ExportResult{}, errors.New("无法同步诊断文件")
	}
	if err = f.Close(); err != nil {
		return ExportResult{}, errors.New("无法关闭诊断文件")
	}
	if err := ctx.Err(); err != nil {
		return ExportResult{}, err
	}
	final := filepath.Join(dir, "report.json")
	if err = os.Rename(tmp, final); err != nil {
		return ExportResult{}, errors.New("无法完成诊断文件")
	}
	complete = true
	return ExportResult{Path: final, IPC: r.IPC, LogRead: r.LogRead, Events: len(r.Logs)}, nil
}
