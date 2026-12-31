package builder

import (
	"fmt"
	"slices"
)

// SteamGroup is a built-in service group. Only the chosen exit is persisted,
// so existing installations pick up new domains without importing a policy.
type SteamGroup struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	DefaultOutbound string   `json:"default_outbound"`
	DomainSuffixes  []string `json:"domain_suffixes"`
	Domains         []string `json:"domains,omitempty"`
}

// Keep CM ahead of the broader steampowered.com suffix. All three services
// share the same client process, so a process-wide rule cannot separate them.
func SteamGroups() []SteamGroup {
	return []SteamGroup{
		{
			ID: "steam-session", Name: "Steam 客户端连接", DefaultOutbound: "direct",
			DomainSuffixes: []string{
				"steamserver.net",
				"cm.steampowered.com",
			},
		},
		{
			ID: "steam-download", Name: "Steam 游戏下载", DefaultOutbound: "direct",
			DomainSuffixes: []string{
				"steamcontent.com",
				"content.steamchina.com",
				"steampipe.akamaized.net",
				"steampipe-kr.akamaized.net",
				"steampipe-partner.akamaized.net",
				"steamcontent.tnkjmec.com",
				"dl.steam.ksyna.com",
				"dl.steam.clngaa.com",
				"st.dl.bscstorage.net",
				"st.dl.eccdnx.com",
				"st.dl.pinyuncloud.com",
				"wmsjsteam.com",
				"dota2.wmsj.cn",
				"csgo.wmsj.cn",
				"steam.apac.qtlglb.com",
				"steam.naeu.qtlglb.com",
				"steam.eca.qtlglb.com",
				"steam.ru.qtlglb.com",
				"steam.cdn.on.net",
				"steam.cdn.orcon.net.nz",
				"steam.cdn.slingshot.co.nz",
				"steam.cdn.webra.ru",
				"edge.steam-dns.top.comcast.net",
			},
			Domains: []string{"xz.pphimalayanrt.com", "lv.queniujq.cn"},
		},
		{
			ID: "steam-store", Name: "Steam 商店与社区", DefaultOutbound: "proxy",
			DomainSuffixes: []string{
				"steampowered.com",
				"steamcommunity.com",
				"steamstatic.com",
				"steamstore-a.akamaihd.net",
				"steamcommunity-a.akamaihd.net",
				"steamuserimages-a.akamaihd.net",
				"steamcdn-a.akamaihd.net",
				"steamusercontent.com",
				"steamusercontent-a.akamaihd.net",
				"steam-chat.com",
				"steam-api.com",
				"s.team",
			},
		},
	}
}

func validateSteamChoices(choices map[string]string) error {
	if len(choices) == 0 {
		return nil
	}
	groups := SteamGroups()
	for id, action := range choices {
		if !slices.ContainsFunc(groups, func(g SteamGroup) bool { return g.ID == id }) {
			return fmt.Errorf("未知的 Steam 分组 %q", id)
		}
		if action != "direct" && action != "proxy" {
			return fmt.Errorf("Steam 分组 %q 只支持直连或代理", id)
		}
	}
	return nil
}
