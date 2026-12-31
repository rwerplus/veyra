package reactshell

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"veyra/internal/storage"
)

const savedPassword = "••••••••"

func publicSettings(s storage.GlobalSettings) storage.GlobalSettings {
	if s.LANPassword != "" {
		s.LANPassword = savedPassword
	}
	return s
}

// Never include raw URIs, client keys, paths or query strings in the recurring
// WebView snapshot. Only explicitly requested editors need the source values.
func summarizeProfiles(list []storage.Profile) {
	for i := range list {
		var cfg struct {
			Network string   `json:"network"`
			Ports   []string `json:"server_ports"`
			URI     string   `json:"raw_uri"`
		}
		_ = json.Unmarshal([]byte(list[i].ConfigJSON), &cfg)
		data, _ := json.Marshal(struct {
			Network string   `json:"network,omitempty"`
			Ports   []string `json:"server_ports,omitempty"`
			Share   bool     `json:"has_raw_uri,omitempty"`
			Summary bool     `json:"summary_only"`
		}{cfg.Network, cfg.Ports, strings.TrimSpace(cfg.URI) != "", true})
		list[i].ConfigJSON = string(data)
	}
}
func summarizeGroups(list []storage.Group) {
	for i, g := range list {
		if g.SubURL == "" {
			continue
		}
		list[i].SubURL = "…"
		if u, err := url.Parse(g.SubURL); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
			list[i].SubURL = u.Scheme + "://" + u.Host + "/…"
		}
	}
}
func (b *Bridge) ProfileForEdit(id int64) (storage.Profile, error) {
	for _, p := range b.store.Snapshot().Profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return storage.Profile{}, storage.ErrNotFound
}
func (b *Bridge) GroupForEdit(id int64) (storage.Group, error) {
	for _, g := range b.store.Snapshot().Groups {
		if g.ID == id {
			return g, nil
		}
	}
	return storage.Group{}, storage.ErrNotFound
}
func (b *Bridge) CopyProfileLink(id int64) error {
	p, err := b.ProfileForEdit(id)
	if err != nil {
		return err
	}
	var cfg struct {
		URI string `json:"raw_uri"`
	}
	if json.Unmarshal([]byte(p.ConfigJSON), &cfg) != nil || strings.TrimSpace(cfg.URI) == "" {
		return errors.New("此节点没有分享链接")
	}
	return b.CopyText(cfg.URI)
}
func (b *Bridge) RevealLANPassword() string { return b.store.Snapshot().Settings.LANPassword }
func (b *Bridge) CopyLANPassword() error {
	password := b.RevealLANPassword()
	if password == "" {
		return errors.New("未设置局域网密码")
	}
	return b.CopyText(password)
}
