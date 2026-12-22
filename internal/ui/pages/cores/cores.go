// Package cores presents only verified, installed versions and explicit native
// capabilities. Downloading does not start a binary or change system proxy.
package cores

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
	"veyra/internal/api"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/pages/nativeform"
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
	JSEditor                    jsEditor
	FormEditor                  nativeform.State
	ShowRaw                     bool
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
	ch := s.result
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		r := fn(ctx)
		r.action = action
		ch <- r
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
	label := st.CoreType + " " + st.CoreVersion
	if !st.Running {
		label = "内嵌 sing-box " + s.Catalog.EmbeddedVersion
	}
	vcomp.SectionCard("内核版本", "", t, func() {
		if st.Running {
			vcomp.StatusPill("运行中 · "+label, t.Success, t.BgSubtle, true)
		} else {
			vcomp.StatusPill("未运行 · "+label, t.TextSecondary, t.BgSubtle, true)
		}
	}, func() {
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
		desc := "YAML / JSON · 策略组 · 模式切换 · 连接统计"
		if s.Kind == "sing-box" {
			desc = "JSON · 模式与统计取决于内核控制接口"
		}
		if s.Kind == "xray" {
			desc = "JSON · 无 Clash 策略组、三态模式或逐连接统计"
		}
		ui.Wrap(desc).FillWidth().Color(t.TextSecondary)
		ui.Wrap("本机代理 · TUN / DNS 防泄漏 需独立验收").FillWidth().Color(t.TextMuted)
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
		ui.Text("已安装版本 · 选择旧版回退").Color(t.TextSecondary)
		n := 0
		for _, v := range s.Catalog.Versions {
			if v.Kind != s.Kind {
				continue
			}
			n++
			vCopy := v
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				vcomp.ModeChoice(vCopy.Version, s.Version == vCopy.Version, busy, t, func() { s.Version = vCopy.Version })
				if st.Running && st.CoreExternal && strings.EqualFold(st.CoreType, vCopy.Kind) && st.CoreVersion == vCopy.Version {
					ui.Text("运行中").Color(t.Success)
				}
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
	vcomp.SectionCard("原生配置", "", t, func() {
		ui.Row().Gap(6).Items(ui.Center).Children(func() {
			if vcomp.Button("JS 覆写").Small().Secondary().Disabled(busy || strings.TrimSpace(s.Draft) == "").Clicked() {
				s.JSEditor.begin(s.Draft, s.Kind)
			}
			if vcomp.Button("重新读取已保存配置").Small().Secondary().Disabled(busy).Clicked() {
				s.load(b, redraw)
			}
		})
	}, func() {
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			if vcomp.Button("表单编辑").Small().Disabled(busy).Clicked() {
				_ = s.FormEditor.Begin(s.Kind, s.Draft)
			}
			if s.Kind == "mihomo" && vcomp.Button("可视化代理组").Secondary().Small().Disabled(busy).Clicked() {
				s.GroupEditor.begin(s.Draft)
			}
			ready := s.Version != "" && strings.TrimSpace(s.Draft) != ""
			if vcomp.Button("校验并保存").Small().Disabled(busy || !ready || s.Draft == s.Saved).Clicked() {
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
			if vcomp.Button("启动 / 切换版本").Small().Disabled(busy || !canStart).Clicked() {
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
			rawLabel := "高级：YAML / JSON"
			if s.ShowRaw {
				rawLabel = "收起原始配置"
			}
			if vcomp.Button(rawLabel).Small().Secondary().Clicked() {
				s.ShowRaw = !s.ShowRaw
			}
			if s.ShowRaw {
				ui.TextArea(&s.Draft, "原生配置", placeholder).FillWidth().Height(270)
			}
		}
		if st.Running && !st.CoreExternal {
			ui.Text("请先断开内嵌核心，再启动独立内核。").Color(t.Warning)
		}
		if st.CoreExternal {
			ui.Text(fmt.Sprintf("本机端口 127.0.0.1:%d，系统代理由顶栏手动切换", st.MixedPort)).Color(t.TextSecondary)
		}
	})
	s.FormEditor.Render(s.Kind, &s.Draft, t)
	s.GroupEditor.render(s, t)
	s.JSEditor.render(s, t, redraw)
}
