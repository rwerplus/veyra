package parser

import "encoding/json"

// NodeConfig holds the normalized protocol parameters serialized inside Profile.ConfigJSON.
type NodeConfig struct {
	// Common auth fields
	UUID     string `json:"uuid,omitempty"`
	Password string `json:"password,omitempty"`
	Username string `json:"username,omitempty"`
	Method   string `json:"method,omitempty"`   // Shadowsocks cipher
	Security string `json:"security,omitempty"` // VMess security (auto, aes-128-gcm, etc.)
	AlterID  int    `json:"alter_id,omitempty"` // VMess alterId
	Flow     string `json:"flow,omitempty"`     // VLESS flow (e.g., xtls-rprx-vision)

	// Transport
	Network     string            `json:"network,omitempty"`      // tcp|ws|grpc|http|httpupgrade
	Path        string            `json:"path,omitempty"`         // WS/HTTP/HTTPUpgrade path
	Host        string            `json:"host,omitempty"`         // WS/HTTP Host header
	ServiceName string            `json:"service_name,omitempty"` // gRPC serviceName
	Headers     map[string]string `json:"headers,omitempty"`

	// TLS / Reality / uTLS
	TLS               bool     `json:"tls,omitempty"`
	SNI               string   `json:"sni,omitempty"`
	ALPN              []string `json:"alpn,omitempty"`
	Fingerprint       string   `json:"fingerprint,omitempty"`
	TLSRecordFragment bool     `json:"tls_record_fragment,omitempty"`
	Insecure          bool     `json:"insecure,omitempty"`
	Reality           bool     `json:"reality,omitempty"`
	RealityPubKey     string   `json:"reality_public_key,omitempty"`
	RealityShortID    string   `json:"reality_short_id,omitempty"`

	// Hysteria2 / TUIC specific
	ServerPorts             []string `json:"server_ports,omitempty"`
	HopInterval             string   `json:"hop_interval,omitempty"`
	HopIntervalMax          string   `json:"hop_interval_max,omitempty"`
	Obfs                    string   `json:"obfs,omitempty"`
	ObfsPassword            string   `json:"obfs_password,omitempty"`
	UpMbps                  int      `json:"up_mbps,omitempty"`
	DownMbps                int      `json:"down_mbps,omitempty"`
	BBRProfile              string   `json:"bbr_profile,omitempty"`
	IdleTimeout             string   `json:"idle_timeout,omitempty"`
	KeepAlivePeriod         string   `json:"keep_alive_period,omitempty"`
	StreamReceiveWindow     uint64   `json:"stream_receive_window,omitempty"`
	ConnectionReceiveWindow uint64   `json:"connection_receive_window,omitempty"`
	MaxConcurrentStreams    int      `json:"max_concurrent_streams,omitempty"`
	InitialPacketSize       int      `json:"initial_packet_size,omitempty"`
	DisablePathMTUDiscovery bool     `json:"disable_path_mtu_discovery,omitempty"`
	CongestionControl       string   `json:"congestion_control,omitempty"`
	UDPRelayMode            string   `json:"udp_relay_mode,omitempty"`
	ZeroRTT                 bool     `json:"zero_rtt,omitempty"`

	// Raw share URI for export / debugging
	RawURI string `json:"raw_uri,omitempty"`
}

// Marshal encodes NodeConfig to compact JSON.
func (c NodeConfig) Marshal() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeNodeConfig parses Profile.ConfigJSON into a NodeConfig.
func DecodeNodeConfig(raw string) (NodeConfig, error) {
	var cfg NodeConfig
	if raw == "" || raw == "{}" {
		return cfg, nil
	}
	err := json.Unmarshal([]byte(raw), &cfg)
	return cfg, err
}
