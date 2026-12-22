package settings

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/ui"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

func renderAdBlock(state *State, s storage.GlobalSettings, snap store.Snapshot, t theme.Tokens, act Actions) {
	if !state.AdBlockLoaded {
		state.AdBlockText = strings.Join(s.AdBlockDomains, "\n")
		state.AdBlockLoaded = true
	}
	locked := snap.Status.Running || snap.Status.TUNState == "restore_failed" || act.TUNPending
	vcomp.SectionCard("广告域名过滤", "", t, nil, func() {
		status := "未开启"
		if s.AdBlockEnabled {
			status = fmt.Sprintf("已开启 · %d 个域名后缀", len(s.AdBlockDomains))
		}
		ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Children(func() {
			ui.Text(status).Color(t.TextPrimary)
			if s.AdBlockEnabled && vcomp.Button("关闭过滤").Small().Secondary().Disabled(locked).Clicked() && act.OnSaveSettings != nil {
				next := s
				next.AdBlockEnabled = false
				act.OnSaveSettings(next)
			}
		})
		ui.Wrap("自定义本地域名列表，匹配域名及其子域并拒绝连接。仅影响经过内嵌核心的流量，不是全系统广告拦截；不下载第三方规则。停止核心后修改。").Color(t.TextSecondary).FillWidth()
		if !locked {
			ui.TextArea(&state.AdBlockText, "拦截域名列表", "每行一个完整域名，例如 ads.example.com").FillWidth().Height(130)
			if vcomp.Button("保存并启用过滤").Small().Clicked() && act.OnSaveSettings != nil {
				domains, e := storage.NormalizeAdBlockDomains(strings.Split(state.AdBlockText, "\n"))
				if e != nil {
					state.AdBlockError = e.Error()
				} else if len(domains) == 0 {
					state.AdBlockError = "至少填写一个域名"
				} else {
					next := s
					next.AdBlockEnabled = true
					next.AdBlockDomains = domains
					state.AdBlockError = ""
					act.OnSaveSettings(next)
				}
			}
		}
		if state.AdBlockError != "" {
			ui.Wrap(state.AdBlockError).FillWidth().Color(t.Danger)
		}
	})
}
