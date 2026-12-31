package storage

import (
	"encoding/json"

	"veyra/internal/tunname"
)

// Group represents a profile group (normal or subscription).
type Group struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"` // "normal" | "subscription"
	SortOrder        int    `json:"sort_order"`
	SubURL           string `json:"sub_url"`
	SubAutoUpdateMin int    `json:"sub_auto_update_min"`
	SubUseProxy      bool   `json:"sub_use_proxy"`
	SubUserinfoRaw   string `json:"sub_userinfo_raw"`
	SubLastUpdatedAt int64  `json:"sub_last_updated_at"`
	RoutingProfileID *int64 `json:"routing_profile_id,omitempty"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}

// Profile represents a single proxy node configuration.
type Profile struct {
	ID          int64  `json:"id"`
	GroupID     int64  `json:"group_id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`  // vless|vmess|ss|trojan|hy2|tuic|socks|http|custom
	CoreType    string `json:"core_type"` // singbox|xray|extra
	Address     string `json:"address"`
	Port        int    `json:"port"`
	ConfigJSON  string `json:"config_json"`
	LatencyMs   int    `json:"latency_ms"` // -1 untested, 0 timeout, >0 latency
	SpeedDLBps  int64  `json:"speed_dl_bps"`
	SpeedULBps  int64  `json:"speed_ul_bps"`
	CountryCode string `json:"country_code"`
	SortOrder   int    `json:"sort_order"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// RoutingProfile represents a named routing preset with route-level DNS settings.
type RoutingProfile struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	IsPreset        bool   `json:"is_preset"`
	PresetSourceURL string `json:"preset_source_url"`
	FinalOutbound   string `json:"final_outbound"`  // proxy|direct|block|profile:<id>
	DNSConfigJSON   string `json:"dns_config_json"` // JSON of DNSConfig
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

// RoutingConditions uses sing-box destination alternatives, AND with ports, processes and rule sets.
type RoutingConditions struct {
	Domains        []string `json:"domains,omitempty"`
	DomainSuffixes []string `json:"domain_suffixes,omitempty"`
	DomainKeywords []string `json:"domain_keywords,omitempty"`
	DomainRegexes  []string `json:"domain_regexes,omitempty"`
	IPCIDRs        []string `json:"ip_cidrs,omitempty"`
	RuleSets       []string `json:"rule_sets,omitempty"`
	Ports          []uint16 `json:"ports,omitempty"`
	ProcessNames   []string `json:"process_names,omitempty"`
	ProcessPaths   []string `json:"process_paths,omitempty"`
}

// RoutingRule represents one ordered rule within a RoutingProfile.
type RoutingRule struct {
	ID               int64  `json:"id"`
	RoutingProfileID int64  `json:"routing_profile_id"`
	Name             string `json:"name"`
	Enabled          bool   `json:"enabled"`
	Invert           bool   `json:"invert"`
	SortOrder        int    `json:"sort_order"`
	ConditionsJSON   string `json:"conditions_json"`
	Action           string `json:"action"` // proxy|direct|block|proxy_no_warp|profile:<id>
}

// ParseConditions decodes ConditionsJSON into a structured RoutingConditions.
func (r *RoutingRule) ParseConditions() (RoutingConditions, error) {
	var c RoutingConditions
	if r.ConditionsJSON == "" || r.ConditionsJSON == "{}" {
		return c, nil
	}
	err := json.Unmarshal([]byte(r.ConditionsJSON), &c)
	return c, err
}

// IPList stores a manual or URL-synced list of IPs/CIDRs/endpoints.
type IPList struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	SourceType      string `json:"source_type"` // manual|url
	SourceURL       string `json:"source_url"`
	AutoUpdateHours int    `json:"auto_update_hours"`
	EntriesText     string `json:"entries_text"`
	LastUpdatedAt   int64  `json:"last_updated_at"`
}

// GlobalSettings holds user-configurable application & inbound preferences.
type GlobalSettings struct {
	FavoriteIDs            []int64  `json:"favorite_ids,omitempty"`
	MixedListenAddr        string   `json:"mixed_listen_addr"`
	MixedPort              int      `json:"mixed_port"`
	AllowLAN               bool     `json:"allow_lan"`
	LANListenAddr          string   `json:"lan_listen_addr"`
	LANPort                int      `json:"lan_port"`
	LANUsername            string   `json:"lan_username"`
	LANPassword            string   `json:"lan_password"`
	ThemeMode              string   `json:"theme_mode"`   // "system" | "light" | "dark"
	VisualStyle            string   `json:"visual_style"` // classic | modern | glass | aurora
	ReduceMotion           bool     `json:"reduce_motion"`
	AccentColor            string   `json:"accent_color"`
	TextScalePercent       int      `json:"text_scale_percent"`
	UIFontMode             string   `json:"ui_font_mode"` // system | custom
	UIFontFamily           string   `json:"ui_font_family"`
	ColorfulLogo           bool     `json:"colorful_logo"`
	ExpertMode             bool     `json:"expert_mode"`
	SubscriptionUserAgent  string   `json:"subscription_user_agent"`
	SubscriptionTimeoutSec int      `json:"subscription_timeout_sec"`
	TestMode               string   `json:"test_mode"`
	TestURL                string   `json:"test_url"`
	TestConcurrency        int      `json:"test_concurrency"`
	TestTimeoutSec         int      `json:"test_timeout_sec"`
	LogLevel               string   `json:"log_level"` // "debug" | "info" | "warn" | "error"
	ActiveGroupID          int64    `json:"active_group_id"`
	ActiveProfileID        int64    `json:"active_profile_id"`
	ActiveRoutingID        int64    `json:"active_routing_id"`
	SystemProxyBypass      []string `json:"system_proxy_bypass"`
	AutoSetSystemProxy     bool     `json:"auto_set_system_proxy"`
	TUNOnConnect           bool     `json:"tun_on_connect"`
	StartHidden            bool     `json:"start_hidden"`
	DisableTray            bool     `json:"disable_tray"`
	SkipDeleteConfirm      bool     `json:"skip_delete_confirm"`
	MinimizeToTrayOnClose  bool     `json:"minimize_to_tray_on_close"`
	XrayInterface          string   `json:"xray_interface"`
	TUNInterfaceName       string   `json:"tun_interface_name"`
	TUNStack               string   `json:"tun_stack"` // "mixed" | "gvisor" | "system"
	TUNFakeIP              bool     `json:"tun_fake_ip"`
	TUNFakeIPExclude       []string `json:"tun_fake_ip_exclude"`
	TUNParallelDNS         bool     `json:"tun_parallel_dns"`
	TUNSplitDNS            bool     `json:"tun_split_dns"`
	TUNAutoMTU             bool     `json:"tun_auto_mtu"`
	DNSLeakProtect         bool     `json:"dns_leak_protect"`
	StrictRoute            bool     `json:"strict_route"`
	AdBlockEnabled         bool     `json:"ad_block_enabled"`
	AdBlockDomains         []string `json:"ad_block_domains"`
	TLSFragmentEnabled     bool     `json:"tls_fragment_enabled"`
	TLSFragmentRange       string   `json:"tls_fragment_range"`
}

// DefaultSettings returns sensible out-of-the-box Veyra defaults.
func DefaultSettings() GlobalSettings {
	return GlobalSettings{
		MixedListenAddr:        "127.0.0.1",
		MixedPort:              2080,
		AllowLAN:               false,
		LANPort:                2081,
		LANUsername:            "velora",
		ThemeMode:              "light",
		VisualStyle:            "aurora",
		AccentColor:            "violet",
		TextScalePercent:       100,
		UIFontMode:             "system",
		ColorfulLogo:           true,
		ExpertMode:             false,
		LogLevel:               "info",
		SubscriptionUserAgent:  "Velora/1.0 sing-box",
		SubscriptionTimeoutSec: 12,
		TestMode:               "url",
		TestURL:                "https://www.gstatic.com/generate_204",
		TestConcurrency:        8,
		TestTimeoutSec:         7,
		ActiveGroupID:          1,
		ActiveRoutingID:        1,
		AutoSetSystemProxy:     false,
		MinimizeToTrayOnClose:  true,
		TUNInterfaceName:       tunname.Default,
		TUNStack:               "mixed",
		DNSLeakProtect:         false,
		StrictRoute:            false,
		AdBlockEnabled:         false,
		TLSFragmentEnabled:     false,
		TLSFragmentRange:       "10-30",
		SystemProxyBypass: []string{
			"localhost",
			"127.*",
			"10.*",
			"172.16.*",
			"192.168.*",
			"<local>",
		},
	}
}

// NormalizeTextScale keeps persisted and older settings in a readable range.
func NormalizeTextScale(percent int) int {
	if percent == 0 {
		return 100
	}
	if percent < 100 {
		return 100
	}
	if percent > 150 {
		return 150
	}
	return percent
}
