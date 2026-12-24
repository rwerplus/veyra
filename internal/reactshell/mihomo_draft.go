package reactshell

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"veyra/internal/core/drivers/xray"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

// Only an explicit UI request creates this local, unsaved config. Do not
// translate XHTTP or fall back to raw TCP for unsupported links.
type MihomoDraft struct {
	Config   string `json:"config"`
	Included int    `json:"included"`
	Skipped  int    `json:"skipped"`
}

func (b *Bridge) MihomoProfileDraft() (MihomoDraft, error) {
	return realityDraft(b.store.Snapshot().Profiles)
}

func realityDraft(profiles []storage.Profile) (MihomoDraft, error) {
	var proxies []any
	for _, p := range profiles {
		if xray.XHTTPProfile(p) {
			continue
		}
		// Reuse the strict TCP REALITY link parser (including flow, TLS and extension checks).
		if _, err := xray.BuildProfile(p); err != nil {
			continue
		}
		c, err := parser.DecodeNodeConfig(p.ConfigJSON)
		if err != nil || !c.Reality {
			continue
		}
		if c.RawURI != "" {
			u, err := url.Parse(c.RawURI)
			if err != nil {
				continue
			}
			if spx := u.Query().Get("spx"); spx != "" && spx != "/" {
				continue
			}
		}
		fp := c.Fingerprint
		if fp == "" {
			fp = "chrome"
		}
		name := strings.Map(func(r rune) rune {
			if r == ',' || r < ' ' || r == 127 {
				return '-'
			}
			return r
		}, p.Name)
		node := map[string]any{
			"type": "vless", "name": fmt.Sprintf("N%d · %s", p.ID, name), "server": p.Address, "port": p.Port, "uuid": c.UUID,
			"network": "tcp", "tls": true, "servername": c.SNI, "client-fingerprint": fp, "udp": true,
			"reality-opts": map[string]any{"public-key": c.RealityPubKey, "short-id": c.RealityShortID},
		}
		if c.Flow != "" {
			node["flow"] = c.Flow
		}
		proxies = append(proxies, node)
	}
	if len(proxies) == 0 {
		return MihomoDraft{}, errors.New("没有可转换的 VLESS TCP REALITY 节点，请粘贴含 proxies 的 Mihomo 配置")
	}
	raw, err := json.MarshalIndent(map[string]any{"mode": "rule", "proxies": proxies}, "", "  ")
	if err != nil {
		return MihomoDraft{}, errors.New("生成本地节点配置失败")
	}
	return MihomoDraft{Config: string(raw), Included: len(proxies), Skipped: len(profiles) - len(proxies)}, nil
}
