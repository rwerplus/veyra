package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"time"

	coretun "veyra/internal/core/tun"
	"veyra/internal/localdns"
	"veyra/internal/platform/egress"
	platformtun "veyra/internal/platform/tun"
	"veyra/internal/storage"
)

// The policyMu protects the session and every operation that changes the
// core. tunEnabled/tunState are read by status streams under d.mu.
type managedTUNSession struct {
	Options  coretun.Options
	Baseline platformtun.Snapshot
	BaseRaw  []byte
	// Only an explicit return to ordinary mode may resume the proxy. Stop,
	// startup rollback and network recovery must never turn it back on.
	suspendedProxy    bool
	deferredAutoProxy bool
}

func (s *managedTUNSession) resumeProxy(auto bool) bool {
	return s != nil && (s.suspendedProxy || (s.deferredAutoProxy && auto))
}

func (d *Daemon) suspendProxyForTUN() error {
	if runtime.GOOS != "windows" || !d.sysproxy.Current().Enabled {
		return nil
	}
	if err := d.sysproxy.Restore(); err != nil {
		return errors.New("无法恢复 Windows 原有系统代理设置")
	}
	d.tunSession.suspendedProxy = true
	d.appendLog("info", "sysproxy", "TUN 已接管，已暂停本机系统代理以兼容微软商店等应用")
	return nil
}

func (d *Daemon) setTUNState(enabled bool, state string) {
	d.mu.Lock()
	d.tunEnabled = enabled
	d.tunState = state
	d.mu.Unlock()
}
func (d *Daemon) tunVerified() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.tunEnabled
}
func directRouting(rp *storage.RoutingProfile) bool { return rp != nil && rp.Name == "直连模式" }
func tunReadbackContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 8*time.Second)
}
func (d *Daemon) reconcileTUNFailure(s *managedTUNSession, wasActive bool, err error) {
	var transition *coretun.TransitionError
	if errors.As(err, &transition) {
		if transition.PreviousRestored {
			if wasActive {
				d.tunSession = s
				d.setTUNState(true, "active")
			} else {
				d.tunSession = nil
				d.setTUNState(false, "off")
			}
			return
		}
		if transition.StoppedAndRestored {
			d.tunSession = nil
			d.setTUNState(false, "off")
			if e := d.sysproxy.Restore(); e != nil {
				d.appendLog("error", "sysproxy", "核心已停止，但系统代理恢复失败")
			}
			return
		}
	}
	// Preserve the baseline for a retry. Do not falsely report off or on.
	d.tunSession = s
	d.setTUNState(false, "restore_failed")
}
func managedTUNOptions(settings storage.GlobalSettings) coretun.Options {
	opts := coretun.DefaultOptions()
	opts.FakeIP = settings.TUNFakeIP
	opts.ParallelDNS = settings.TUNParallelDNS
	opts.SplitDNS = settings.TUNSplitDNS
	if opts.FakeIP || opts.SplitDNS || opts.ParallelDNS {
		opts.LocalDomains = localdns.Suffixes(settings.TUNFakeIPExclude)
	}
	// macOS assigns utun names itself, even for settings restored from Windows.
	if opts.Spec.Platform != "darwin" && settings.TUNInterfaceName != "" {
		opts.Spec.InterfaceName = settings.TUNInterfaceName
	}
	if settings.TUNStack != "" {
		opts.Stack = settings.TUNStack
	}
	return opts
}

func tunAccess(settings storage.GlobalSettings) error {
	if settings.AllowLAN {
		return errors.New("请先断开并关闭局域网共享，再开启 TUN")
	}
	if platformtun.WindowsAccess() == "standard" {
		return errors.New("使用 TUN 需要管理员权限。请从托盘退出 Velora，再右键以管理员身份运行，或取消预选 TUN 后连接")
	}
	return nil
}

// Caller holds policyMu. Disabling never depends on credentials or egress availability.
func (d *Daemon) tunPrerequisites(settings storage.GlobalSettings) error {
	if d.external.State().Kind != "" {
		return errors.New("请停止独立内核，改用「代理节点」里的连接按钮")
	}
	if !d.engine.Running() {
		return errors.New("请先连接一个节点，再开启 TUN")
	}
	if err := tunAccess(settings); err != nil {
		return err
	}
	if reason := d.policyXrays.tunBlock(); reason != "" {
		return errors.New(reason)
	}
	if len(d.policyXrays) > 0 {
		if settings.XrayInterface == "" || !d.policyXrays.running() {
			return errors.New("请重新连接并确认代理组的出口网卡")
		}
		if err := egress.Check(settings.XrayInterface); err != nil {
			return err
		}
	}
	if d.profileXray != nil {
		iface := d.profileXray.ProfileInterface()
		if reason := xrayTUNBlock(d.activeProfile, iface); reason != "" {
			return errors.New(reason)
		}
		if !d.profileXray.State().Running || iface != settings.XrayInterface {
			return errors.New("节点传输状态已变化，请重新连接")
		}
		if err := egress.Check(iface); err != nil {
			return err
		}
	}
	return nil
}

// Both a new connection and an explicit live switch must pass the same HTTPS
// probes and route readbacks. Recovery must survive a cancelled IPC request.
func (d *Daemon) switchTUN(ctx context.Context, on bool, settings storage.GlobalSettings) (int, error) {
	enabling := on && !d.tunVerified()
	if enabling {
		if err := d.tunPrerequisites(settings); err != nil {
			return 409, err
		}
		if err := d.verifyRunningPath(ctx, settings); err != nil {
			return 409, fmt.Errorf("未修改 TUN 路由：%w", err)
		}
	}
	if err := d.setManagedTUN(ctx, on, settings); err != nil {
		return 409, err
	}
	if enabling {
		if err := d.verifyRunningPath(ctx, settings); err != nil {
			if restoreErr := d.setManagedTUN(context.Background(), false, settings); restoreErr != nil {
				return 500, errors.New("TUN 启用后连通性失败，路由恢复未确认")
			}
			return 409, errors.New("TUN 启用后连通性失败，已恢复原路由")
		}
		if err := d.suspendProxyForTUN(); err != nil {
			if restoreErr := d.setManagedTUN(context.Background(), false, settings); restoreErr != nil {
				return 500, errors.New("暂停系统代理失败，TUN 路由恢复未确认")
			}
			return 409, fmt.Errorf("%w，已撤销本次 TUN 切换", err)
		}
	}
	return 200, nil
}

func (d *Daemon) setManagedTUN(ctx context.Context, on bool, settings storage.GlobalSettings) error {
	if on {
		if err := d.tunPrerequisites(settings); err != nil {
			return err
		}
		if d.tunSession != nil {
			if d.tunVerified() {
				return nil
			}
			return errors.New("上次 TUN 恢复未确认，请先停止核心并验证原路由")
		}
		raw := d.engine.CurrentConfig()
		opts := managedTUNOptions(settings)
		d.mu.RLock()
		opts.DirectDNS = directRouting(d.activeRouting)
		d.mu.RUnlock()
		bootstrap, e := netip.ParseAddr(opts.Bootstrap.IP)
		if e != nil {
			return e
		}
		dns, e := netip.ParseAddr(opts.DNS.IP)
		if e != nil {
			return e
		}
		baseline, e := platformtun.Capture(ctx, opts.Spec, bootstrap, dns)
		if e != nil {
			return e
		}
		if settings.TUNAutoMTU {
			opts.MTU = baseline.RecommendedMTU()
		}
		next, e := coretun.Build(ctx, raw, opts)
		if e != nil {
			return e
		}
		session := &managedTUNSession{Options: opts, Baseline: baseline, BaseRaw: append([]byte(nil), raw...)}
		verify, cancel := tunReadbackContext()
		defer cancel()
		e = coretun.Replace(verify, d.engine, next, coretun.Checks{Next: baseline.WaitActive, Previous: baseline.WaitRestored, Stopped: baseline.WaitRestored})
		if e != nil {
			d.reconcileTUNFailure(session, false, e)
			return e
		}
		d.tunSession = session
		d.setTUNState(true, "active")
		d.appendLog("info", "tun", fmt.Sprintf("TUN 双栈网卡及探测路由已核实启用（%s，MTU %d），不代表系统断网保护", opts.Stack, opts.MTU))
		return nil
	}
	if d.tunSession == nil {
		d.setTUNState(false, "off")
		return nil
	}
	session := d.tunSession
	if !d.tunVerified() {
		return d.stopEmbeddedAndRestoreTUN()
	}
	verify, cancel := tunReadbackContext()
	defer cancel()
	e := coretun.Replace(verify, d.engine, session.BaseRaw, coretun.Checks{Next: session.Baseline.WaitRestored, Previous: session.Baseline.WaitActive, Stopped: session.Baseline.WaitRestored})
	if e != nil {
		d.reconcileTUNFailure(session, true, e)
		return e
	}
	d.tunSession = nil
	d.setTUNState(false, "off")
	d.appendLog("info", "tun", "TUN 网卡地址与探测路由已核实恢复")
	return nil
}

// applyEmbeddedTUN transforms a newly compiled mixed configuration when TUN
// is active, preserving the same interface and baseline, and returns a
// transaction rollback closure for callers that must persist settings/policy.
func (d *Daemon) applyEmbeddedTUN(ctx context.Context, raw []byte, direct bool) (func() error, error) {
	if d.tunSession == nil {
		return nil, errors.New("TUN 会话不存在")
	}
	if !d.tunVerified() {
		return nil, errors.New("上次 TUN 路由恢复未确认，请先停止核心")
	}
	old := d.tunSession
	opts := old.Options
	opts.DirectDNS = direct
	next, e := coretun.Build(ctx, raw, opts)
	if e != nil {
		return nil, e
	}
	previous := d.engine.CurrentConfig()
	verify, cancel := tunReadbackContext()
	defer cancel()
	checks := coretun.Checks{Next: old.Baseline.WaitActive, Previous: old.Baseline.WaitActive, Stopped: old.Baseline.WaitRestored}
	if e = coretun.Replace(verify, d.engine, next, checks); e != nil {
		d.reconcileTUNFailure(old, true, e)
		return nil, e
	}
	current := *old
	current.Options = opts
	current.BaseRaw = append([]byte(nil), raw...)
	d.tunSession = &current
	return func() error {
		check, cancel := tunReadbackContext()
		defer cancel()
		e := coretun.Replace(check, d.engine, previous, checks)
		if e != nil {
			d.reconcileTUNFailure(&current, true, e)
			return e
		}
		d.tunSession = old
		return nil
	}, nil
}
func (d *Daemon) stopEmbeddedAndRestoreTUN() error {
	// Calling stop from recovery may have an active owned system proxy; restore
	// first to avoid leaving a dead local endpoint.
	if d.tunSession != nil {
		if e := d.sysproxy.Restore(); e != nil {
			return errors.New("系统代理恢复失败，暂不停止核心")
		}
	}
	stopErr := d.engine.Stop()
	if err := d.policyXrays.stopExcept(nil, nil); err != nil {
		stopErr = errors.Join(stopErr, err)
	} else {
		d.mu.Lock()
		d.policyXrays = nil
		d.mu.Unlock()
	}
	if d.profileXray != nil {
		if err := d.profileXray.Stop(); err != nil {
			return errors.Join(stopErr, err)
		}
		d.mu.Lock()
		d.profileXray = nil
		d.mu.Unlock()
	}
	if d.tunSession == nil {
		return stopErr
	}
	ctx, cancel := tunReadbackContext()
	defer cancel()
	if stopErr != nil || d.tunSession.Baseline.WaitRestored(ctx) != nil {
		d.setTUNState(false, "restore_failed")
		d.appendLog("error", "tun", "核心停止后 TUN 探测路由恢复未确认")
		return errors.New("TUN 网卡地址或探测路由恢复未确认，请重试停止")
	}
	d.tunSession = nil
	d.setTUNState(false, "off")
	d.appendLog("info", "tun", "已停止核心并核实 TUN 网卡地址及探测路由恢复")
	return nil
}

// Periodic route ownership check is independent of UI visibility. If verified
// routes vanish, stop only our core after restoring our system proxy. This is
// not a firewall kill switch and does not promise zero leak between checks.
func (d *Daemon) watchTUN(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !d.tunVerified() || !d.policyMu.TryLock() {
				continue
			}
			if d.tunSession != nil && d.tunVerified() {
				check, cancel := context.WithTimeout(ctx, 2*time.Second)
				e := d.tunSession.Baseline.WaitActive(check)
				cancel()
				if e == nil && d.profileXray != nil {
					e = egress.Check(d.profileXray.ProfileInterface())
				}
				for _, relay := range d.policyXrays {
					if e != nil {
						break
					}
					e = egress.Check(relay.supervisor.ProfileInterface())
				}
				if e != nil && ctx.Err() == nil {
					d.appendLog("error", "tun", "TUN 路由或出口网卡检查失败，正在尝试安全停止与恢复")
					d.setTUNState(false, "restore_failed")
					_ = d.stopEmbeddedAndRestoreTUN()
					d.emitStatus(context.Background())
				}
			}
			d.policyMu.Unlock()
		}
	}
}
