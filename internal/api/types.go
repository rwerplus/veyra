package api

import "veyra/internal/storage"

type RuleSetInfo struct {
	Tag    string `json:"tag"`
	Label  string `json:"label"`
	Action string `json:"action"`
	Group  string `json:"group"`
	Count  int    `json:"count"`
}

type RuleSetStatus struct {
	Directory string        `json:"directory"`
	Updated   int64         `json:"updated"`
	Updating  bool          `json:"updating"`
	Applied   bool          `json:"applied"`
	Bundled   bool          `json:"bundled,omitempty"`
	Error     string        `json:"error,omitempty"`
	Lists     []RuleSetInfo `json:"lists"`
}

type RuleSetPage struct {
	Total   int      `json:"total"`
	Entries []string `json:"entries"`
}

type RuntimeStatus struct {
	TUNWorker               bool           `json:"tun_worker,omitempty"`
	AppBuild                string         `json:"app_build,omitempty"`
	TUNSplitActive          bool           `json:"tun_split_active"`
	RuleSets                *RuleSetStatus `json:"rule_sets,omitempty"`
	Running                 bool           `json:"running"`
	ConnectivityState       string         `json:"connectivity_state"`
	ConnectivityCheckedAt   int64          `json:"connectivity_checked_at"`
	ConnectivityLatencyMs   int            `json:"connectivity_latency_ms"`
	ConnectivityDetail      string         `json:"connectivity_detail"`
	ActiveProfileID         int64          `json:"active_profile_id"`
	ActiveName              string         `json:"active_name"`
	ActiveProtocol          string         `json:"active_protocol"`
	ActiveAddress           string         `json:"active_address"`
	ActiveLatencyMs         int            `json:"active_latency_ms"`
	ActiveRoutingID         int64          `json:"active_routing_id"`
	RoutingName             string         `json:"routing_name"`
	SystemProxy             bool           `json:"system_proxy"`
	TUNEnabled              bool           `json:"tun_enabled"`
	TUNOnConnect            bool           `json:"tun_on_connect"`
	WindowsTUNAccess        string         `json:"windows_tun_access,omitempty"`
	XrayTUNBlock            string         `json:"xray_tun_block,omitempty"`
	TUNState                string         `json:"tun_state"`
	KillSwitch              bool           `json:"kill_switch"`
	AllowLAN                bool           `json:"allow_lan"`
	MixedPort               int            `json:"mixed_port"`
	CoreType                string         `json:"core_type"`
	TransportCore           string         `json:"transport_core,omitempty"`
	CoreVersion             string         `json:"core_version"`
	CoreExternal            bool           `json:"core_external"`
	CoreMode                string         `json:"core_mode"`
	CoreModesAvailable      bool           `json:"core_modes_available"`
	CoreStatsAvailable      bool           `json:"core_stats_available"`
	CoreConnectionAvailable bool           `json:"core_connection_available"`
	StartedAt               int64          `json:"started_at"`
	UploadBytes             int64          `json:"upload_bytes"`
	DownloadBytes           int64          `json:"download_bytes"`
	UploadRateBps           int64          `json:"upload_rate_bps"`
	DownloadRateBps         int64          `json:"download_rate_bps"`
	ActiveConns             int64          `json:"active_conns"`
}

// TUNSelection returns the switch value and whether it edits a future connection.
// A pending route recovery must never be presented as a preselection.
func (s RuntimeStatus) TUNSelection() (checked, preselect bool) {
	if !s.Running && !s.CoreExternal && !s.TUNEnabled && (s.TUNState == "" || s.TUNState == "off") {
		return s.TUNOnConnect, true
	}
	return s.TUNEnabled, false
}

type StartProfileReq struct {
	ProfileID         int64 `json:"profile_id"`
	RoutingProfileID  int64 `json:"routing_profile_id,omitempty"`
	PreserveProxyMode bool  `json:"preserve_proxy_mode,omitempty"`
	UseTUNPreference  bool  `json:"use_tun_preference,omitempty"`
}

type ProxyModeReq struct {
	ConfirmTUNProxy bool  `json:"confirm_tun_proxy,omitempty"`
	SystemProxy     *bool `json:"system_proxy,omitempty"`
	TUNEnabled      *bool `json:"tun_enabled,omitempty"`
	TUNOnConnect    *bool `json:"tun_on_connect,omitempty"`
	KillSwitch      *bool `json:"kill_switch,omitempty"`
	AllowLAN        *bool `json:"allow_lan,omitempty"`
}

type ImportReq struct {
	GroupID int64  `json:"group_id"`
	Content string `json:"content"`
}

type ImportResult struct {
	Imported []storage.Profile `json:"imported"`
	Errors   []string          `json:"errors,omitempty"`
}

type PingReq struct {
	ProfileIDs []int64 `json:"profile_ids,omitempty"`
}

type PingResult struct {
	ProfileID int64  `json:"profile_id"`
	LatencyMs int    `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type UpdateSubResp struct {
	Group    storage.Group `json:"group"`
	Imported int           `json:"imported"`
	Errors   []string      `json:"errors,omitempty"`
}

type PreviewRoutingReq struct {
	ProfileID        int64 `json:"profile_id"`
	RoutingProfileID int64 `json:"routing_profile_id"`
}

type PreviewRoutingResp struct {
	JSON string `json:"json"`
}

type TestRuleReq struct {
	RoutingProfileID int64  `json:"routing_profile_id"`
	Target           string `json:"target"`
	DestinationIP    string `json:"destination_ip,omitempty"`
	ProcessName      string `json:"process_name,omitempty"`
	ProcessPath      string `json:"process_path,omitempty"`
}

type TestRuleResp struct {
	Target      string `json:"target"`
	MatchedRule string `json:"matched_rule"`
	Action      string `json:"action"`
	Reason      string `json:"reason"`
}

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

type WARPEndpointResult struct {
	Endpoint  string `json:"endpoint"`
	LatencyMs int    `json:"latency_ms"`
	Reachable bool   `json:"reachable"`
	Error     string `json:"error,omitempty"`
}

type ServiceCheckResult struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Category  string `json:"category"`
	Status    string `json:"status"` // "ok" | "blocked" | "error"
	LatencyMs int    `json:"latency_ms"`
	Detail    string `json:"detail"`
}

type EventSubReq struct {
	IncludeTrafficStats bool `json:"include_traffic_stats"`
	IncludeConnections  bool `json:"include_connections"`
	IncludeLogs         bool `json:"include_logs"`
	StatsIntervalMs     int  `json:"stats_interval_ms"`
}

type LogEntry struct {
	Timestamp int64  `json:"timestamp"`
	Level     string `json:"level"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}

type TrafficTick struct {
	Timestamp       int64 `json:"timestamp"`
	UploadRateBps   int64 `json:"upload_rate_bps"`
	DownloadRateBps int64 `json:"download_rate_bps"`
	UploadBytes     int64 `json:"upload_bytes"`
	DownloadBytes   int64 `json:"download_bytes"`
	ActiveConns     int64 `json:"active_conns"`
}

type DaemonEvent struct {
	Type    string         `json:"type"`
	Status  *RuntimeStatus `json:"status,omitempty"`
	Traffic *TrafficTick   `json:"traffic,omitempty"`
	Log     *LogEntry      `json:"log,omitempty"`
}

type ErrorResp struct {
	Error string `json:"error"`
}

// ManagedCoreVersion describes an official, verified immutable installation.
type ManagedCoreVersion struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
}
type ManagedCoreCatalog struct {
	EmbeddedVersion string               `json:"embedded_version"`
	Versions        []ManagedCoreVersion `json:"versions"`
}
type ManagedCoreRelease struct {
	Kind       string `json:"kind"`
	Version    string `json:"version"`
	AssetName  string `json:"asset_name"`
	ReleaseURL string `json:"release_url"`
}
type ManagedCoreRequest struct {
	Kind             string `json:"kind"`
	Version          string `json:"version"`
	Config           string `json:"config,omitempty"`
	ExpectedRevision string `json:"expected_revision,omitempty"`
}
type ManagedCoreConfig struct {
	Kind     string `json:"kind"`
	Config   string `json:"config"`
	Revision string `json:"revision"`
}

// NativeRuleTargets contains only native exits and a revision of the running
// profile, never its credential-bearing configuration.
type NativeRuleTargets struct {
	Groups   []string `json:"groups,omitempty"`
	Revision string   `json:"revision"`
	Targets  []string `json:"targets"`
}
type NativeRuleRequest struct {
	ConnectionID string `json:"connection_id"`
	Kind         string `json:"kind"`
	Target       string `json:"target"`
	Revision     string `json:"revision"`
}
