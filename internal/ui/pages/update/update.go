package update

import (
	"context"
	"fmt"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"veyra/internal/appupdate"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type Backend interface {
	Check(context.Context, string) (appupdate.Status, error)
	Download(context.Context, string, string, func(appupdate.Progress)) (appupdate.Downloaded, error)
	Resolve(string) (appupdate.Downloaded, error)
}
type updateResult struct {
	status     appupdate.Status
	downloaded appupdate.Downloaded
	err        error
	action     string
}
type State struct {
	Current, Channel string
	Latest           appupdate.Status
	Checked          bool
	Pending          string
	Message          string
	Failed           bool
	Downloaded       appupdate.Downloaded
	progress         appupdate.Progress
	results          chan updateResult
	updates          chan appupdate.Progress
	cancel           context.CancelFunc
}

func (s *State) Init(current string) {
	s.Current = current
	s.Channel = appupdate.SuggestedChannel(current)
}
func (s *State) poll() {
	for {
		select {
		case p := <-s.updates:
			s.progress = p
		case r := <-s.results:
			s.Pending = ""
			s.cancel = nil
			s.Failed = r.err != nil
			if r.err != nil {
				s.Message = r.err.Error()
				continue
			}
			switch r.action {
			case "check":
				s.Latest = r.status
				s.Checked = true
				s.Message = r.status.Reason
				if s.Message == "" {
					s.Message = "版本检查完成"
				}
			case "download":
				s.Downloaded = r.downloaded
				s.Message = "已下载并校验安装包，尚未安装"
			case "reveal":
				s.Message = "已定位校验后的安装包"
			}
		default:
			return
		}
	}
}
func (s *State) run(label string, redraw func(), fn func(context.Context) updateResult) {
	if s.Pending != "" {
		return
	}
	if s.results == nil {
		s.results = make(chan updateResult, 1)
	}
	if s.updates == nil {
		s.updates = make(chan appupdate.Progress, 64)
	}
	s.Pending = label
	s.Message = ""
	s.Failed = false
	s.progress = appupdate.Progress{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	s.cancel = cancel
	go func() {
		defer cancel()
		r := fn(ctx)
		r.action = label
		s.results <- r
		if redraw != nil {
			redraw()
		}
	}()
}
func View(s *State, b Backend, t theme.Tokens, redraw func()) {
	if s.Channel == "" {
		s.Init("dev")
	}
	s.poll()
	vcomp.SectionCard("客户端更新", "", t, func() { vcomp.StatusPill(s.Current, t.TextSecondary, t.BgSubtle, false) }, func() {
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("发行通道").Color(t.TextSecondary)
			for _, ch := range []struct{ id, label string }{{"stable", "稳定版"}, {"test", "测试版"}} {
				vcomp.ModeChoice(ch.label, s.Channel == ch.id, s.Pending != "", t, func() {
					if s.Channel != ch.id {
						s.Channel = ch.id
						s.Checked = false
						s.Latest = appupdate.Status{}
						s.Downloaded = appupdate.Downloaded{}
						s.Message = ""
					}
				})
			}
		})
		if vcomp.Button("检查客户端更新").Small().Disabled(b == nil || s.Pending != "").Clicked() {
			ch := s.Channel
			s.Checked = false
			s.Latest = appupdate.Status{}
			s.Downloaded = appupdate.Downloaded{}
			s.run("check", redraw, func(ctx context.Context) updateResult {
				r, e := b.Check(ctx, ch)
				return updateResult{status: r, err: e}
			})
		}
		if s.Checked && s.Latest.Latest != nil {
			release := *s.Latest.Latest
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.Text("可用版本 · " + release.Version).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
				ui.Text(theme.FormatBytes(release.Size)).Color(t.TextMuted)
				if vcomp.Button("下载并校验").Disabled(s.Pending != "" || b == nil || (!s.Latest.UpdateAvailable && s.Latest.Comparable)).Clicked() {
					ch := s.Channel
					s.run("download", redraw, func(ctx context.Context) updateResult {
						r, e := b.Download(ctx, ch, release.Tag, func(p appupdate.Progress) {
							select {
							case s.updates <- p:
							default:
							}
							if redraw != nil {
								redraw()
							}
						})
						return updateResult{downloaded: r, err: e}
					})
				}
			})
		}
		if s.Pending != "" {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				label := "检查中"
				if s.Pending == "download" {
					label = fmt.Sprintf("下载/校验 · %d%%", s.progress.Percent)
					if s.progress.Phase == "verify" {
						label = "校验 SHA-256 中"
					}
				}
				if s.Pending == "reveal" {
					label = "重新验证安装包"
				}
				ui.Text(label).Color(t.AccentStrong)
				if vcomp.Button("取消").Small().Secondary().Clicked() && s.cancel != nil {
					s.cancel()
				}
			})
		}
		if s.Downloaded.Path != "" {
			d := s.Downloaded
			ui.Wrap(d.Release.Name).FillWidth().Color(t.Success)
			ui.Wrap(d.InstallInstructions).FillWidth().Color(t.TextSecondary)
			if vcomp.Button("打开下载目录").Small().Clicked() {
				s.run("reveal", redraw, func(context.Context) updateResult {
					verified, e := b.Resolve(d.Release.Tag)
					if e == nil {
						e = vivaapp.RevealPath(verified.Path)
					}
					return updateResult{err: e}
				})
			}
			ui.Wrap("完整性已校验；发行包尚无独立签名验证，手动安装前请退出客户端。").FillWidth().Color(t.TextMuted)
		}
		if s.Message != "" {
			fg := t.TextSecondary
			if s.Failed {
				fg = t.Danger
			}
			ui.Wrap(s.Message).FillWidth().Color(fg)
		}
	})
}
