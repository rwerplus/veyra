package builder

import (
	"errors"
	"strings"

	"veyra/internal/parser"
	"veyra/internal/storage"
)

// sing-box 1.12.12 accepts record_fragment as a boolean on outbound TLS.
// It is not applicable to QUIC, plaintext, or Reality in this managed form.
// Require an actual domain SNI to avoid presenting an ineffective toggle.
func ValidateTLSRecordFragment(p storage.Profile, cfg parser.NodeConfig) error {
	if !cfg.TLSRecordFragment {
		return nil
	}
	switch strings.ToLower(p.Protocol) {
	case "vless", "vmess", "http", "https":
		if !cfg.TLS {
			return errors.New("TLS 记录分片需要启用 TLS")
		}
	case "trojan":
	default:
		return errors.New("TLS 记录分片仅支持 TCP TLS 节点，不支持当前协议")
	}
	if cfg.Reality {
		return errors.New("当前托管节点不支持 Reality TLS 记录分片")
	}
	sni := cfg.SNI
	if sni == "" {
		sni = p.Address
	}
	if d, e := storage.NormalizeAdBlockDomains([]string{sni}); e != nil || len(d) != 1 || d[0] != strings.ToLower(sni) {
		return errors.New("TLS 记录分片需要合法域名 SNI")
	}
	return nil
}
