// Package cores presents only verified, installed versions and explicit native
// capabilities. Downloading does not start a binary or change system proxy.
package cores

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"veyra/internal/api"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type Backend interface {
	ManagedCoreCatalog(context.Context) (api.ManagedCoreCatalog, error)
	CheckCoreRelease(context.Context, string) (api.ManagedCoreRelease, error)
	InstallCore(context.Context, api.ManagedCoreRequest) (api.ManagedCoreVersion, error)
	NativeCoreConfig(context.Context, string) (api.ManagedCoreConfig, error)
	SaveNativeCoreConfig(context.Context, api.ManagedCoreRequest) error
	StartNativeCore(context.Context, api.ManagedCoreRequest) error
}
type result struct {
	action  string
	catalog api.ManagedCoreCatalog
	release api.ManagedCoreRelease
	config  api.ManagedCoreConfig
	version api.ManagedCoreVersion
	err     error
}
type State struct {
	Kind, Version, Draft, Saved string
	Revision                    string
	Catalog                     api.ManagedCoreCatalog
	Latest                      api.ManagedCoreRelease
	Pending, Message            string
	MessageError                bool
	Loaded                      bool
	result                      chan result
	GroupEditor                 nativeGroupEditor
}

func (s *State) Open(b Backend, redraw func()) {
	if s.Loaded || s.Pending != "" {
		return
	}
	s.Kind = "mihomo"
	s.Loaded = true
	s.load(b, redraw)
}
func (s *State) run(action string, b Backend, redraw func(), fn func(context.Context) result) {
	if s.Pending != "" {
		return
	}
	if s.result == nil {
		s.result = make(chan result, 1)
	}
	s.Pending = action
	s.Message = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		r := fn(ctx)
		r.action = action
		s.result <- r
		if redraw != nil {
			redraw()
		}
	}()
}
func (s *State) load(b Backend, redraw func()) {
	kind := s.Kind
	s.run("读取内核信息", b, redraw, func(ctx context.Context) result {
		c, e := b.ManagedCoreCatalog(ctx)
		if e != nil {
			return result{err: e}
		}
		cfg, e := b.NativeCoreConfig(ctx, kind)
		return result{catalog: c, config: cfg, err: e}
	})
}
func (s *State) apply() {
	select {
	case r := <-s.result:
		s.Pending = ""
		s.MessageError = r.err != nil
		if r.err != nil {
			s.Message = r.err.Error()
			return
		}
		switch r.action {
		case "读取内核信息":
			s.Catalog = r.catalog
			s.Draft = r.config.Config
			s.Saved = s.Draft
			s.Revision = r.config.Revision
			s.Loaded = true
			s.Version = ""
			for _, v := range s.Catalog.Versions {
				if v.Kind == s.Kind {
					s.Version = v.Version
					break
				}
			}
		case "检查更新":
			s.Latest = r.release
			s.Message = "已查询官方稳定版本"
		case "下载安装":
			s.Catalog = r.catalog
			s.Version = r.version.Version
			s.Message = "已校验安装，尚未启动"
		case "校验并保存":
			s.Saved = r.config.Config
			s.Revision = r.config.Revision
			s.Message = "原生配置已通过该版本校验"
		case "启动内核":
			s.Message = "内核启动成功"
		}
	default:
	}
}
func View(s *State, b Backend, snap store.Snapshot, t theme.Tokens, redraw func()) {
	s.Open(b, redraw)
	s.apply()
	busy := s.Pending != ""
	st := snap.Status
	vcomp.SectionCard("运行状态", "", t, nil, func() {
		label := st.CoreType + " " + st.CoreVersion
		if !st.Running {
			label = "未运行 · 内嵌 sing-box " + s.Catalog.EmbeddedVersion
		}
		ui.Wrap(label).FillWidth().Weight(gfx.WeightSemibold).Color(t.TextPrimary)
		ui.Text("独立内核安装不代表启用；只允许一个核心运行。").Color(t.TextSecondary)
	})
	vcomp.SectionCard("内核版本", "", t, nil, func() {
		ui.Row().Gap(8).Children(func() {
			for _, kind := range []string{"mihomo", "sing-box", "xray"} {
				k := kind
				vcomp.ModeChoice(k, s.Kind == k, busy || s.Draft != s.Saved, t, func() {
					if s.Kind == k {
						return
					}
					s.Kind = k
					s.Latest = api.ManagedCoreRelease{}
					s.Version = ""
					s.load(b, redraw)
				})
			}
		})
		desc := "Mihomo：原生 YAML/JSON、策略组、规则模式与连接统计。"
		if s.Kind == "sing-box" {
			desc = "sing-box：原生 JSON；由外置内核实际提供控制和统计。"
		}
		if s.Kind == "xray" {
			desc = "Xray：原生 JSON 与 SOCKS/HTTP；无 Clash 策略组、三态模式或逐连接统计。"
		}
		ui.Wrap(desc).FillWidth().Color(t.TextSecondary)
		ui.Wrap("此版独立内核仅开放本机代理；TUN、DNS 防泄漏、脚本覆写及可视化跨内核转换未验收。").FillWidth().Color(t.TextMuted)
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			if vcomp.Button("检查官方版本").Small().Disabled(busy).Clicked() {
				kind := s.Kind
				s.run("检查更新", b, redraw, func(ctx context.Context) result {
					v, e := b.CheckCoreRelease(ctx, kind)
					return result{release: v, err: e}
				})
			}
			if s.Latest.Kind == s.Kind && s.Latest.Version != "" {
				ui.Text(s.Latest.Version).Color(t.AccentStrong)
				rel := s.Latest
				if vcomp.Button("下载安装").Small().Disabled(busy).Clicked() {
					s.run("下载安装", b, redraw, func(ctx context.Context) result {
						v, e := b.InstallCore(ctx, api.ManagedCoreRequest{Kind: rel.Kind, Version: rel.Version})
						if e != nil {
							return result{err: e}
						}
						c, e := b.ManagedCoreCatalog(ctx)
						return result{version: v, catalog: c, err: e}
					})
				}
			}
		})
		ui.Text("已校验安装的版本（选择旧版即可回退）").Color(t.TextSecondary)
		n := 0
		for _, v := range s.Catalog.Versions {
			if v.Kind != s.Kind {
				continue
			}
			n++
			vCopy := v
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				vcomp.ModeChoice(vCopy.Version, s.Version == vCopy.Version, busy, t, func() { s.Version = vCopy.Version })
				ui.Wrap(vCopy.Path).Grow(1).Color(t.TextMuted)
			})
		}
		if n == 0 {
			ui.Text("尚无独立安装版本").Color(t.TextMuted)
		}
		if busy {
			ui.Wrap(s.Pending + "…").FillWidth().Color(t.AccentStrong)
		}
		if s.Message != "" {
			fg := t.Success
			if s.MessageError {
				fg = t.Danger
			}
			ui.Wrap(s.Message).FillWidth().Color(fg)
		}
	})
	vcomp.SectionCard("原生配置", "每个内核独立保存。监听端口和控制 API 由 Veyra 接管，独立内核仅本机代理。", t, nil, func() {
		if !busy && vcomp.Button("重新读取已保存配置").Small().Secondary().Clicked() {
			s.load(b, redraw)
		}
		if s.Kind == "mihomo" && vcomp.Button("可视化代理组").Secondary().Small().Disabled(busy).Clicked() {
			s.GroupEditor.begin(s.Draft)
		}
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ready := s.Version != "" && strings.TrimSpace(s.Draft) != ""
			if vcomp.Button("校验并保存").Disabled(busy || !ready || s.Draft == s.Saved).Clicked() {
				req := api.ManagedCoreRequest{Kind: s.Kind, Version: s.Version, Config: s.Draft, ExpectedRevision: s.Revision}
				s.run("校验并保存", b, redraw, func(ctx context.Context) result {
					if e := b.SaveNativeCoreConfig(ctx, req); e != nil {
						return result{err: e}
					}
					cfg, e := b.NativeCoreConfig(ctx, req.Kind)
					if e == nil && cfg.Config != req.Config {
						e = fmt.Errorf("保存后配置已变化，请重新读取")
					}
					return result{config: cfg, err: e}
				})
			}
			canStart := ready && s.Draft == s.Saved && (!st.Running || st.CoreExternal)
			if vcomp.Button("启动 / 切换版本").Disabled(busy || !canStart).Clicked() {
				req := api.ManagedCoreRequest{Kind: s.Kind, Version: s.Version}
				s.run("启动内核", b, redraw, func(ctx context.Context) result { return result{err: b.StartNativeCore(ctx, req)} })
			}
		})
		if s.Draft != s.Saved {
			ui.Text("有未保存的配置更改").Color(t.Warning)
		}
		placeholder := "{...}"
		if s.Kind == "mihomo" {
			placeholder = "proxies: [...]\nproxy-groups: [...]\nrules: [...]"
		}
		if busy {
			ui.Text("操作进行中，配置编辑暂锁定").Color(t.TextMuted)
		} else {
			ui.TextArea(&s.Draft, "原生配置", placeholder).FillWidth().Height(270)
		}
		if st.Running && !st.CoreExternal {
			ui.Text("请先断开内嵌核心，再启动独立内核。").Color(t.Warning)
		}
		if st.CoreExternal {
			ui.Text(fmt.Sprintf("本机端口 127.0.0.1:%d，系统代理由顶栏手动切换", st.MixedPort)).Color(t.TextSecondary)
		}
	})
	s.GroupEditor.render(s, t)
}
