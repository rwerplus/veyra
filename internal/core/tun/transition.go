package tun

import (
	"bytes"
	"context"
	"errors"
	"time"
)

// Runtime is the embedded core's existing lifecycle surface. The caller must
// serialize transitions with all other start/stop/policy/system proxy work.
type Runtime interface {
	Running() bool
	CurrentConfig() []byte
	Reload(context.Context, []byte) error
	Stop() error
}
type Checks struct {
	// Required readbacks for the desired and previous states.
	Next     func(context.Context) error
	Previous func(context.Context) error
	// Required when arbitrary failure leaves the old core unrestorable. Must
	// verify the original OS routing snapshot after stopping the core.
	Stopped func(context.Context) error
}
type TransitionError struct {
	Stage              string
	PreviousRestored   bool
	StoppedAndRestored bool
}

func (e *TransitionError) Error() string {
	if e.PreviousRestored {
		return "TUN 切换失败，原有运行状态已核实恢复"
	}
	if e.StoppedAndRestored {
		return "TUN 切换失败，已停止核心并核实系统路由恢复"
	}
	return "TUN 切换失败且未能核实系统路由恢复，请检查当前网卡及其他 VPN"
}

// Replace reloads next and verifies the actual OS routing state. An HTTP
// request's context must not end the new core: reloads use a lifetime context,
// while the supplied ctx bounds only readback. Rollback remains independent of
// cancelled requests. Sensitive core/JSON errors are never returned verbatim.
func Replace(ctx context.Context, core Runtime, next []byte, checks Checks) error {
	if core == nil || checks.Next == nil || checks.Previous == nil || checks.Stopped == nil || len(next) == 0 {
		return errors.New("TUN 切换缺少真实状态验证")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !core.Running() {
		return errors.New("请先启动内置代理核心")
	}
	previous := append([]byte(nil), core.CurrentConfig()...)
	if len(previous) == 0 {
		return errors.New("无法获取原有运行配置，未修改 TUN")
	}
	stage := "reload"
	if bytes.Equal(previous, next) {
		if checks.Next(ctx) == nil {
			return nil
		}
		stage = "verify"
	} else if err := core.Reload(context.Background(), next); err == nil {
		stage = "verify"
		if checks.Next(ctx) == nil {
			return nil
		}
	}
	failure := &TransitionError{Stage: stage}
	// Fresh checks cannot inherit a cancelled UI request. Do not claim success
	// unless the old core *and* its expected routing state are confirmed.
	restoreCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	restoredCore := core.Running() && bytes.Equal(core.CurrentConfig(), previous)
	if !restoredCore {
		restoredCore = core.Reload(context.Background(), previous) == nil
	}
	if restoredCore && core.Running() && bytes.Equal(core.CurrentConfig(), previous) && checks.Previous(restoreCtx) == nil {
		failure.PreviousRestored = true
		return failure
	}
	// A partial TUN must not keep masquerading as a working proxy. Stop only
	// the managed core; never delete unknown OS routes or firewall entries.
	stopErr := core.Stop()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopCancel()
	failure.StoppedAndRestored = stopErr == nil && !core.Running() && checks.Stopped(stopCtx) == nil
	return failure
}
