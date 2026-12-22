package settings

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/vivaui/viva/ui"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

func renderLAN(state *State, s storage.GlobalSettings, snap store.Snapshot, t theme.Tokens, act Actions) {
	if !state.LANLoaded {
		state.LANAddress, state.LANPort, state.LANUser, state.LANSecret = s.LANListenAddr, strconv.Itoa(s.LANPort), s.LANUsername, s.LANPassword
		state.LANLoaded = true
	}
	lock := snap.Status.Running || snap.Status.TUNState == "restore_failed" || act.TUNPending
	vcomp.SectionCard("局域网共享", "", t, nil, func() {
		status := "未启用"
		if snap.Status.AllowLAN {
			status = "认证监听已启动"
		} else if s.AllowLAN {
			status = "已配置 · 下次启动生效"
		}
		color := t.TextMuted
		if snap.Status.AllowLAN {
			color = t.Success
		}
		ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Children(func() {
			vcomp.StatusPill(status, color, t.BgSubtle, false)
			if s.AllowLAN && vcomp.Button("关闭共享").Secondary().Small().Disabled(lock).Clicked() && act.OnSaveSettings != nil {
				next := s
				next.AllowLAN = false
				act.OnSaveSettings(next)
			}
		})
		if lock {
			ui.Text("停止核心并恢复路由后可修改共享设置").Color(t.TextMuted)
			return
		}
		ui.Wrap("绑定本机私网 IP 的独立 HTTP/SOCKS5 端口，必须认证；不改变系统防火墙。不加密局域网段的代理认证，请勿在公共网络使用。仅适用内嵌核心，不与 TUN 同时启用。").FillWidth().Color(t.TextSecondary)
		ui.Column().FillWidth().Gap(6).Children(func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.Column().Grow(1).Gap(4).Children(func() {
					ui.Text("本机私网 IPv4")
					ui.TextField(&state.LANAddress, "局域网 IP", "192.168.1.10").FillWidth()
				})
				ui.Column().Width(128).Gap(4).Children(func() { ui.Text("共享端口"); ui.TextField(&state.LANPort, "共享端口", "2081").FillWidth() })
			})
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Column().Grow(1).Gap(4).Children(func() { ui.Text("用户名"); ui.TextField(&state.LANUser, "共享用户名", "veyra").FillWidth() })
				ui.Column().Grow(1).Gap(4).Children(func() {
					ui.Text("密码（20–64 位字母数字）")
					if state.LANReveal {
						ui.TextField(&state.LANSecret, "共享密码", "密码").FillWidth()
					} else {
						ui.TextField(&state.LANSecret, "共享密码", "密码").Secure().FillWidth()
					}
				})
			})
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if vcomp.Button("生成密码").Small().Secondary().Clicked() {
					var b [16]byte
					if _, e := rand.Read(b[:]); e != nil {
						state.LANError = "生成密码失败"
					} else {
						state.LANSecret = hex.EncodeToString(b[:])
						state.LANError = ""
					}
				}
				lab := "显示密码"
				if state.LANReveal {
					lab = "隐藏密码"
				}
				if vcomp.Button(lab).Small().Ghost().Clicked() {
					state.LANReveal = !state.LANReveal
				}
				if vcomp.Button("保存并启用").Small().Clicked() && act.OnSaveSettings != nil {
					port, e := strconv.Atoi(state.LANPort)
					next := s
					next.AllowLAN = true
					next.LANListenAddr = state.LANAddress
					next.LANPort = port
					next.LANUsername = state.LANUser
					next.LANPassword = state.LANSecret
					if e != nil {
						state.LANError = "共享端口必须是数字"
					} else if e = storage.ValidateLAN(next); e != nil {
						state.LANError = e.Error()
					} else {
						state.LANError = ""
						state.LANConfirm = true
					}
				}
			})
			if state.LANError != "" {
				ui.Wrap(state.LANError).FillWidth().Color(t.Danger)
			}
		})
	})
	if state.LANConfirm {
		open := true
		ui.Modal(&open, "确认局域网共享", ui.ModalSpec{Width: 460}, func() {
			ui.Wrap(fmt.Sprintf("下次启动内嵌核心将在 %s:%s 创建经过身份认证的局域网代理。仅在可信局域网使用，客户端到本机的认证信息不会由 HTTP/SOCKS5 自身加密。", state.LANAddress, state.LANPort)).FillWidth().Color(t.TextPrimary)
		}, func() {
			if vcomp.Button("取消").Secondary().Clicked() {
				open = false
			}
			if vcomp.Button("确认保存").Clicked() && act.OnSaveSettings != nil {
				port, e := strconv.Atoi(state.LANPort)
				next := s
				next.AllowLAN = true
				next.LANListenAddr = state.LANAddress
				next.LANPort = port
				next.LANUsername = state.LANUser
				next.LANPassword = state.LANSecret
				if e == nil && storage.ValidateLAN(next) == nil && !lock {
					act.OnSaveSettings(next)
					state.LANReveal = false
				}
				open = false
			}
		})
		state.LANConfirm = open
	}
}
