package reactshell

import (
	"context"
	"errors"
	"fmt"
	"time"

	"veyra/internal/api"
)

// The WebView can request only a TUN action, never a command or a file path.
// Verify it against the live daemon both before UAC and after the user replies.
func checkTUNRestart(s *api.RuntimeStatus, action string, id int64) error {
	if s == nil || s.WindowsTUNAccess != "standard" || s.CoreExternal || s.TUNEnabled ||
		(s.TUNState != "" && s.TUNState != "off") {
		return errors.New("TUN 状态已变化，请刷新后重试")
	}
	if s.AllowLAN {
		return errors.New("请先关闭局域网共享，再启用 TUN")
	}
	if s.Running && s.XrayTUNBlock != "" {
		return errors.New(s.XrayTUNBlock)
	}
	switch action {
	case "enable":
		if s.Running && id > 0 && id == s.ActiveProfileID {
			return nil
		}
	case "preselect":
		if !s.Running && !s.TUNOnConnect && id == 0 {
			return nil
		}
	case "connect":
		if !s.Running && s.TUNOnConnect && id > 0 {
			return nil
		}
	}
	return errors.New("节点或预选状态已变化，请刷新后重试")
}

func (b *Bridge) RestartForTUN(action string, id int64) error {
	if !b.mutations.TryLock() {
		return errors.New("正在处理其他操作，请稍后重试")
	}
	defer b.mutations.Unlock()
	b.hostMu.RLock()
	restart := b.restartTUN
	b.hostMu.RUnlock()
	if restart == nil {
		return errors.New("当前窗口未启动此后台，请先从托盘退出其他 Velora 实例，再重新打开")
	}
	check := func() error {
		s, err := b.GetStatus()
		if err != nil {
			return errors.New("无法核实后台状态，已取消重启")
		}
		if err := checkTUNRestart(s, action, id); err != nil {
			return err
		}
		snapshot := b.store.Snapshot()
		if snapshot.Settings.AllowLAN {
			return errors.New("请先关闭局域网共享，再启用 TUN")
		}
		if action == "connect" {
			for _, p := range snapshot.Profiles {
				if p.ID == id {
					return nil
				}
			}
			return errors.New("请选择有效节点")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	released := false
	err := restart(id, func() error {
		if err := check(); err != nil {
			return err
		}
		ctx, cancel := b.context()
		defer cancel()
		if err := b.stopCore(ctx); err != nil {
			return fmt.Errorf("无法确认原连接和系统代理已恢复：%w", err)
		}
		if err := b.client.ReleaseForTUN(); err != nil {
			return err
		}
		released = true
		return nil
	})
	if !released {
		return err
	}
	if attachErr := b.client.AttachForTUN(); attachErr != nil {
		return errors.Join(err, attachErr)
	}
	if err != nil {
		return err
	}
	b.hostMu.Lock()
	b.restartTUN = nil
	b.hostMu.Unlock()
	defer b.event("veyra:state", nil)
	return b.resumeTUNLocked(id)
}

func (b *Bridge) resumeTUN(id int64) error {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	return b.resumeTUNLocked(id)
}
func (b *Bridge) resumeTUNLocked(id int64) error {
	ctx, cancel := context.WithTimeout(b.ctx, 90*time.Second)
	defer cancel()
	s, err := b.client.GetStatus(ctx)
	if err != nil || s == nil || s.WindowsTUNAccess != "admin" {
		return errors.New("未确认新后台的管理员权限，未启用 TUN")
	}
	if _, idle := s.TUNSelection(); !idle || s.SystemProxy || s.AllowLAN {
		return errors.New("网络状态已变化，未自动启用 TUN")
	}
	if !s.TUNOnConnect {
		on := true
		if err := b.store.SetProxyMode(ctx, api.ProxyModeReq{TUNOnConnect: &on}); err != nil {
			return err
		}
		if !b.store.Snapshot().Status.TUNOnConnect {
			return errors.New("未确认 TUN 预选生效，已取消连接")
		}
	}
	if id == 0 {
		return nil
	}
	actual, err := b.startProfile(ctx, id)
	if err != nil {
		return fmt.Errorf("管理员重启后连接节点失败：%w", err)
	}
	if !actual.TUNEnabled || actual.TUNState != "active" {
		return errors.New("未确认 TUN 已接管，请检查连接状态")
	}
	return nil
}
