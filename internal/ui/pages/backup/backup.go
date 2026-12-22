// Package backup renders the local encrypted backup workflow. A preview is
// mandatory before the versioned replace action, and a successful restore
// never starts a core or enables OS proxy/TUN/LAN sharing.
package backup

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"veyra/internal/api"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type Backend interface {
	ListBackups(context.Context) (api.BackupListResp, error)
	CreateBackup(context.Context, string) (api.BackupEntry, error)
	PreviewBackup(context.Context, api.BackupRequest) (api.BackupPreviewResp, error)
	RestoreBackup(context.Context, api.BackupRequest) (api.BackupRestoreResp, error)
	StopCore(context.Context) error
}
type result struct {
	action  string
	list    api.BackupListResp
	entry   api.BackupEntry
	preview api.BackupPreviewResp
	restore api.BackupRestoreResp
	err     error
}
type State struct {
	OnRestored                    func()
	Open                          bool
	mode                          string
	Pending                       string
	Message                       string
	Failed                        bool
	list                          api.BackupListResp
	name, passphrase, confirmPass string
	confirmRestore                bool
	preview                       *api.BackupPreviewResp
	results                       chan result
}

func (s *State) run(action string, redraw func(), fn func(context.Context) result) {
	if s.Pending != "" {
		return
	}
	if s.results == nil {
		s.results = make(chan result, 1)
	}
	s.Pending = action
	s.Message = ""
	s.Failed = false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		r := fn(ctx)
		r.action = action
		s.results <- r
		if redraw != nil {
			redraw()
		}
	}()
}
func (s *State) load(b Backend, redraw func()) {
	s.run("读取备份", redraw, func(ctx context.Context) result { v, e := b.ListBackups(ctx); return result{list: v, err: e} })
}
func (s *State) resetSecret() {
	s.passphrase = ""
	s.confirmPass = ""
	s.confirmRestore = false
	s.preview = nil
	s.name = ""
}
func (s *State) Begin(b Backend, redraw func()) {
	if s.Pending != "" {
		return
	}
	s.Open = true
	s.mode = "list"
	s.resetSecret()
	s.Message = ""
	s.Failed = false
	s.load(b, redraw)
}
func (s *State) apply(b Backend, redraw func()) {
	select {
	case r := <-s.results:
		s.Pending = ""
		s.Failed = r.err != nil
		if r.err != nil {
			if r.action == "恢复备份" && r.restore.RollbackName != "" {
				if s.OnRestored != nil {
					s.OnRestored()
				}
				s.Message = "配置已恢复、回滚备份已保留；界面刷新失败，请重新读取设置"
				s.mode = "list"
				s.resetSecret()
			} else {
				s.Message = r.err.Error()
			}
			if r.action == "创建备份" {
				s.passphrase = ""
				s.confirmPass = ""
			}
			if r.action == "恢复备份" && r.restore.RollbackName == "" {
				s.mode = "unlock"
				s.preview = nil
				s.confirmRestore = false
			}
			return
		}
		switch r.action {
		case "读取备份":
			s.list = r.list
		case "创建备份":
			s.mode = "list"
			s.resetSecret()
			s.Message = "已创建加密备份：" + r.entry.Name
			// refresh after completion without clearing the verified outcome
			s.list.Items = append([]api.BackupEntry{r.entry}, s.list.Items...)
		case "预览备份":
			s.preview = &r.preview
			s.mode = "preview"
			s.confirmRestore = false
		case "停止核心":
			s.Message = "停止操作完成，请重新预览以确认当前网络恢复状态"
			s.mode = "unlock"
			s.preview = nil
			s.confirmRestore = false
		case "恢复备份":
			if s.OnRestored != nil {
				s.OnRestored()
			}
			s.mode = "list"
			s.resetSecret()
			s.Message = "配置已恢复，所有核心保持停止。回滚备份：" + r.restore.RollbackName
		}
	default:
	}
}

// View is suitable for a Settings tab or card. The store implementation
// refreshes the client snapshot after a successful restore.
func View(s *State, b Backend, snap store.Snapshot, t theme.Tokens, redraw func()) {
	s.apply(b, redraw)
	vcomp.SectionCard("本地加密备份", "备份节点、订阅、规则、代理组、设置及原生内核配置。", t, func() {
		if vcomp.Button("备份与恢复").Small().Disabled(s.Pending != "").Clicked() {
			s.Begin(b, redraw)
		}
	}, func() {
		ui.Wrap("备份包含账号、节点密码、订阅地址等敏感数据；使用独立口令加密。请妥善保管备份文件与口令。").FillWidth().Color(t.TextSecondary)
	})
	if !s.Open {
		return
	}
	open := s.Open
	busy := s.Pending != ""
	ui.Modal(&open, "本地备份与恢复", ui.ModalSpec{Width: 670}, func() {
		switch s.mode {
		case "create":
			s.createPanel(b, t, redraw, busy)
		case "unlock":
			s.unlockPanel(b, t, redraw, busy)
		case "preview":
			s.previewPanel(b, snap, t, redraw, busy)
		default:
			s.listPanel(b, t, redraw, busy)
		}
		if s.Pending != "" {
			ui.Text(s.Pending + "…").Color(t.TextSecondary)
		}
		if s.Message != "" {
			fg := t.Success
			if s.Failed {
				fg = t.Danger
			}
			ui.Wrap(s.Message).FillWidth().Color(fg)
		}
	}, func() {
		if vcomp.Button("关闭").Ghost().Disabled(busy).Clicked() {
			open = false
		}
	})
	if !open && !busy {
		s.Open = false
		s.resetSecret()
		s.mode = ""
	} else {
		s.Open = true
	}
}
func (s *State) listPanel(b Backend, t theme.Tokens, redraw func(), busy bool) {
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		if vcomp.Button("新建加密备份").Small().Disabled(busy).Clicked() {
			s.mode = "create"
			s.resetSecret()
			s.Message = ""
		}
		if vcomp.Button("刷新列表").Small().Secondary().Disabled(busy).Clicked() {
			s.load(b, redraw)
		}
	})
	if s.list.Directory != "" {
		ui.Wrap("备份目录：" + s.list.Directory).FillWidth().Color(t.TextMuted)
	}
	ui.Scroll().FillWidth().Height(220).Children(func() {
		if len(s.list.Items) == 0 {
			ui.Text("暂无本地备份").Color(t.TextMuted)
		}
		for _, v := range s.list.Items {
			item := v
			ui.Key("backup-entry-" + item.Name)
			ui.Row().FillWidth().Gap(7).Items(ui.Center).PadY(5).Children(func() {
				ui.Column().Grow(1).Gap(3).Children(func() {
					ui.Wrap(filepath.Base(item.Name)).FillWidth().Weight(gfx.WeightMedium).Color(t.TextPrimary)
					ui.Text(fmt.Sprintf("%s · %.1f KB", time.Unix(item.Modified, 0).Format("2006-01-02 15:04"), float64(item.Size)/1024)).Color(t.TextMuted)
				})
				if vcomp.Button("预览").Small().Secondary().Disabled(busy).Clicked() {
					s.mode = "unlock"
					s.resetSecret()
					s.name = item.Name
					s.Message = ""
				}
			})
			vcomp.HairlineH(t)
		}
	})
}
func (s *State) createPanel(b Backend, t theme.Tokens, redraw func(), busy bool) {
	ui.Wrap("创建本地加密配置备份。口令不会保存，丢失口令将无法恢复。").FillWidth().Color(t.TextSecondary)
	ui.TextField(&s.passphrase, "备份口令（至少 12 字符）", "").Secure().FillWidth()
	ui.TextField(&s.confirmPass, "再次输入口令", "").Secure().FillWidth()
	if s.passphrase != "" && s.confirmPass != "" && s.passphrase != s.confirmPass {
		ui.Text("两次输入的口令不一致").Color(t.Danger)
	}
	ui.Row().Gap(7).Children(func() {
		if vcomp.Button("返回").Secondary().Disabled(busy).Clicked() {
			s.mode = "list"
			s.resetSecret()
		}
		if vcomp.Button("创建备份").Disabled(busy || utf8.RuneCountInString(s.passphrase) < 12 || s.passphrase != s.confirmPass).Clicked() {
			pass := s.passphrase
			s.confirmPass = ""
			s.run("创建备份", redraw, func(ctx context.Context) result { v, e := b.CreateBackup(ctx, pass); return result{entry: v, err: e} })
		}
	})
}
func (s *State) unlockPanel(b Backend, t theme.Tokens, redraw func(), busy bool) {
	ui.Wrap(s.name).FillWidth().Weight(gfx.WeightSemibold).Color(t.TextPrimary)
	ui.TextField(&s.passphrase, "备份口令", "").Secure().FillWidth()
	ui.Row().Gap(7).Children(func() {
		if vcomp.Button("返回列表").Secondary().Disabled(busy).Clicked() {
			s.mode = "list"
			s.resetSecret()
		}
		if vcomp.Button("验证并预览").Disabled(busy || utf8.RuneCountInString(s.passphrase) < 12).Clicked() {
			req := api.BackupRequest{Name: s.name, Passphrase: s.passphrase}
			s.run("预览备份", redraw, func(ctx context.Context) result { v, e := b.PreviewBackup(ctx, req); return result{preview: v, err: e} })
		}
	})
}
func (s *State) previewPanel(b Backend, snap store.Snapshot, t theme.Tokens, redraw func(), busy bool) {
	p := s.preview
	if p == nil {
		ui.Text("请先预览备份").Color(t.Danger)
		return
	}
	ui.Wrap("备份时间：" + time.Unix(p.CreatedAt, 0).Format("2006-01-02 15:04")).FillWidth().Color(t.TextPrimary)
	ui.Row().FillWidth().Justify(ui.Between).Children(func() { ui.Text("数据范围").Color(t.TextMuted); ui.Text("当前 → 备份").Color(t.TextMuted) })
	rows := []struct {
		label    string
		old, new int
	}{{"节点", p.Current.Nodes, p.Backup.Nodes}, {"订阅 / 分组", p.Current.Groups, p.Backup.Groups}, {"路由配置", p.Current.RoutingProfiles, p.Backup.RoutingProfiles}, {"路由规则", p.Current.Rules, p.Backup.Rules}, {"代理组覆写", p.Current.PolicyGroups, p.Backup.PolicyGroups}, {"覆写规则", p.Current.PolicyRules, p.Backup.PolicyRules}, {"IP 列表", p.Current.IPLists, p.Backup.IPLists}, {"原生内核配置", len(p.Current.NativeKinds), len(p.Backup.NativeKinds)}}
	ui.Scroll().FillWidth().Height(145).Children(func() {
		for _, r := range rows {
			ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(3).Children(func() {
				ui.Text(r.label).Color(t.TextPrimary)
				ui.Text(fmt.Sprintf("%d → %d", r.old, r.new)).Color(t.TextPrimary)
			})
		}
	})
	ui.Wrap("恢复将替换所有上述数据，先生成加密回滚备份。局域网共享及自动系统代理将关闭；不会启动任何内核。").FillWidth().Color(t.Warning)
	blocked := !p.Stopped || snap.Status.Running || snap.Status.SystemProxy || snap.Status.TUNEnabled || snap.Status.TUNState == "restore_failed"
	if blocked {
		ui.Wrap("请先停止全部内核并确认系统代理、TUN 已恢复，再重新预览。").FillWidth().Color(t.Danger)
		if vcomp.Button("停止核心并恢复网络").Small().Secondary().Disabled(busy).Clicked() {
			s.run("停止核心", redraw, func(ctx context.Context) result { return result{err: b.StopCore(ctx)} })
		}
	} else {
		vcomp.Switch(&s.confirmRestore, "我确认替换当前配置", t)
	}
	ui.Row().Gap(7).Children(func() {
		if vcomp.Button("返回").Secondary().Disabled(busy).Clicked() {
			s.mode = "unlock"
			s.preview = nil
			s.confirmRestore = false
		}
		if vcomp.Button("确认恢复").Danger().Disabled(busy || blocked || !s.confirmRestore).Clicked() {
			req := api.BackupRequest{Name: p.Name, Passphrase: s.passphrase, BackupDigest: p.BackupDigest, StateDigest: p.StateDigest}
			s.passphrase = ""
			s.confirmPass = ""
			s.run("恢复备份", redraw, func(ctx context.Context) result { v, e := b.RestoreBackup(ctx, req); return result{restore: v, err: e} })
		}
	})
}
