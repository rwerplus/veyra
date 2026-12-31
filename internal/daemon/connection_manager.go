package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"time"

	"veyra/internal/core/builder"
	"veyra/internal/core/connection"
	"veyra/internal/core/external"
	"veyra/internal/core/singbox"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

// Check before starting a relay or touching the proxy. Never probe someone
// else's listener as a candidate. An existing owned session can reuse its port.
func checkMixedPort(settings storage.GlobalSettings) error {
	host, err := builder.SafeListenAddr(settings)
	if err != nil {
		return err
	}
	if settings.MixedPort < 1 || settings.MixedPort > 65535 {
		return errors.New("本地端口应为 1 到 65535 之间的整数")
	}
	addr := net.JoinHostPort(host, strconv.Itoa(settings.MixedPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("本地端口 %d 已被占用或无法监听。请在「网络与代理」选择空闲端口，或退出占用程序", settings.MixedPort)
	}
	return ln.Close()
}

// Source reference: Throne 1.4.7 ConnectionManager / StartCoordinator.
// Veyra uses its own Go runtime and IPC. The coordinator serializes transitions
// under policyMu; no Throne executable or API is part of this architecture.
func (d *Daemon) connectionEndpoint(settings storage.GlobalSettings) (connection.Endpoint, string, error) {
	if native := d.external.State(); native.Kind != "" {
		if !native.Running {
			return connection.Endpoint{}, "", errors.New("独立代理核心未运行")
		}
		return connection.Endpoint{Host: "127.0.0.1", Port: native.Port}, fmt.Sprintf("%s:%s:%d:%d:%s", native.Kind, native.Mode, native.StartedAt.UnixNano(), native.Port, settings.TestURL), nil
	}
	if !d.engine.Running() {
		return connection.Endpoint{}, "", errors.New("代理核心未运行")
	}
	return connection.Endpoint{Host: settings.MixedListenAddr, Port: settings.MixedPort}, fmt.Sprintf("sing-box:%d:%s:%d:%s", d.engine.StartedAt().UnixNano(), settings.MixedListenAddr, settings.MixedPort, settings.TestURL), nil
}

func (d *Daemon) verifyLocalProxy(ctx context.Context, s storage.GlobalSettings) error {
	ep, _, err := d.connectionEndpoint(s)
	if err != nil {
		return err
	}
	return connection.VerifyListener(ctx, ep)
}

// verifyRunningPath tests the actual mixed inbound of the current session;
// no system proxy changes, no environment proxy or fallback to the direct path.
func (d *Daemon) verifyRunningPath(ctx context.Context, s storage.GlobalSettings) error {
	ep, generation, err := d.connectionEndpoint(s)
	if err != nil {
		return err
	}
	evidence := connection.Evidence{State: "failed", CheckedAt: time.Now().Unix()}
	if err = connection.VerifyListener(ctx, ep); err == nil {
		timeout := time.Duration(s.TestTimeoutSec) * time.Second
		if timeout < 3*time.Second || timeout > 20*time.Second {
			timeout = 7 * time.Second
		}
		test := d.opts.connectionProbe
		if test == nil {
			test = func(c context.Context, ep connection.Endpoint, url string, timeout time.Duration) (int, error) {
				return connection.ProbePath(c, ep, url, timeout, nil)
			}
		}
		// The mixed listener may only report EOF for upstream failures.
		// Include the bounded core diagnostic only if new during this probe.
		before := d.realityFailures.Load()
		evidence.LatencyMS, err = test(ctx, ep, s.TestURL, timeout)
		if err != nil && d.realityFailures.Load() != before {
			err = fmt.Errorf("%w。检测期间内核报告 %s", err, singbox.RealityVerificationFailed)
		}
	}
	evidence.CheckedAt = time.Now().Unix()
	if err != nil {
		evidence.Detail = err.Error()
		d.connection.Record(generation, evidence)
		d.appendLog("warn", "connection", evidence.Detail)
		return err
	}
	evidence.State = "verified"
	evidence.Detail = "检测目标经当前本地代理返回 HTTPS 204"
	d.connection.Record(generation, evidence)
	d.appendLog("info", "connection", evidence.Detail)
	return nil
}

func (d *Daemon) handleCheckConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	ctx := r.Context()
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, 500, "无法读取连接设置")
		return
	}
	if err = d.verifyRunningPath(ctx, settings); err != nil {
		d.emitStatus(ctx)
		writeError(w, 409, err.Error())
		return
	}
	d.emitStatus(ctx)
	writeJSON(w, 200, d.currentStatus(ctx))
}

// applyVerifiedSystemProxy makes a failing route a precondition error, never
// a system proxy takeover. Only an explicit enable or reapply calls this.
func (d *Daemon) applyVerifiedSystemProxy(ctx context.Context, settings storage.GlobalSettings, cfg sysproxy.Config) error {
	if err := d.verifyRunningPath(ctx, settings); err != nil {
		return fmt.Errorf("未接管系统代理：%w", err)
	}
	if err := d.sysproxy.Apply(cfg); err != nil {
		return fmt.Errorf("系统代理设置失败: %w", err)
	}
	return nil
}

func (d *Daemon) resumeSystemProxy(ctx context.Context, settings storage.GlobalSettings) error {
	if d.sysproxy.Current().Enabled {
		return nil
	}
	if err := d.verifyRunningPath(ctx, settings); err != nil {
		return fmt.Errorf("TUN 已关闭，连接验证失败，未接管系统代理：%w", err)
	}
	apply := d.sysproxy.Apply
	if m, ok := d.sysproxy.(interface{ ApplyIfDisabled(sysproxy.Config) error }); ok {
		apply = m.ApplyIfDisabled
	}
	if err := apply(sysproxy.Config{
		Enabled: true, Host: settings.MixedListenAddr, Port: settings.MixedPort, Bypass: settings.SystemProxyBypass,
	}); err != nil {
		return fmt.Errorf("TUN 已关闭，未能恢复系统代理：%w", err)
	}
	return nil
}

func (d *Daemon) restorePreviousProxy(settings storage.GlobalSettings, cfg sysproxy.Config) error {
	if !cfg.Enabled {
		return nil
	}
	// A cancelled UI request cannot cancel network recovery. Never reapply a
	// proxy pointing at an unverified old listener.
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := d.applyVerifiedSystemProxy(ctx, settings, cfg); err != nil {
		d.appendLog("error", "connection", "原代理未重新接管系统网络，已保持系统代理恢复状态")
		return err
	}
	return nil
}

type activationMode struct {
	persistRules  func() error
	preserveProxy bool
	startTUN      bool
}

func (m activationMode) needsSystemProxy(owned, automatic, hadTUN bool) bool {
	// WinINET points to localhost, which Store apps may not be allowed to
	// reach. Respect an explicit request for both, but never add it on a
	// TUN connection, node change or reload just because auto-connect is on.
	return owned || (automatic && !m.preserveProxy && !(runtime.GOOS == "windows" && (m.startTUN || hadTUN)))
}

// activateEmbedded is the profile transition coordinator. Configuration is
// built and checked before disturbing the current session. An owned system
// proxy is restored before replacing its listener; only a verified new session
// may take over the OS. A rejected candidate restores the old runtime before
// attempting to reapply the original system-proxy mode.
//
// Caller owns policyMu; recovery does not inherit the IPC request cancellation.
func (d *Daemon) activateEmbedded(ctx context.Context, profile *storage.Profile, route *storage.RoutingProfile, settings storage.GlobalSettings, mode activationMode, raw []byte, relay *external.Supervisor, finishMembers func(bool)) (int, error) {
	if err := ctx.Err(); err != nil {
		return 409, errors.New("连接请求已取消")
	}

	previousRaw := d.engine.CurrentConfig()
	previousProxy := d.sysproxy.Current()
	hadTUN := d.tunSession != nil
	needProxy := mode.needsSystemProxy(previousProxy.Enabled, settings.AutoSetSystemProxy, hadTUN)
	// The HTTPS check already performs its own SOCKS handshake. Never reuse
	// cached connectivity evidence, even for a repeated selection.
	verify := func() error {
		// A fresh TUN start probes the mixed listener before and after takeover
		// below, once its profile, routing and Xray relays are available.
		if hadTUN || (needProxy && !mode.startTUN) {
			return d.verifyRunningPath(ctx, settings)
		}
		return d.verifyLocalProxy(ctx, settings)
	}
	d.mu.RLock()
	same := d.activeProfile != nil && *d.activeProfile == *profile && d.profileXray == relay &&
		((route == nil && d.activeRouting == nil) || (route != nil && d.activeRouting != nil && *route == *d.activeRouting))
	d.mu.RUnlock()
	if same && !hadTUN && !settings.AllowLAN && len(previousRaw) > 0 && bytes.Equal(previousRaw, raw) &&
		settings.ActiveProfileID == profile.ID && (route == nil || settings.ActiveRoutingID == route.ID) &&
		(!needProxy || (previousProxy.Enabled && previousProxy.Host == settings.MixedListenAddr &&
			previousProxy.Port == settings.MixedPort && slices.Equal(previousProxy.Bypass, settings.SystemProxyBypass))) &&
		(relay == nil || relay.State().Running) && d.policyXrays.running() && verify() == nil {
		// No listener, relay, route or OS proxy mutation. The caller's staged
		// relay cleanup retains all already-owned members.
		return 200, nil
	}
	swapping := false
	var handoffErr error
	begin := func() error {
		if ctx.Err() != nil {
			handoffErr = errors.New("连接请求已取消")
		} else if err := d.sysproxy.Restore(); err != nil {
			handoffErr = fmt.Errorf("切换前无法恢复原系统代理：%w", err)
		}
		if handoffErr != nil {
			return handoffErr
		}
		swapping = true
		d.mu.Lock()
		d.lanVerified = false
		d.mu.Unlock()
		return nil
	}

	var tunRollback func() error
	rollback := func() error {
		var err error
		if hadTUN {
			if tunRollback != nil {
				err = tunRollback()
			} else if !d.tunVerified() {
				err = errors.New("原 TUN 恢复未确认")
			}
		} else if len(previousRaw) > 0 {
			err = d.restoreEmbeddedWithLAN(previousRaw, settings)
		} else {
			err = d.engine.Stop()
		}
		if err != nil {
			return err
		}
		return d.restorePreviousProxy(settings, previousProxy)
	}
	reject := func(cause error) (int, error) {
		if err := rollback(); err != nil {
			d.appendLog("error", "connection", "候选运行失败，原网络状态未完整恢复："+singbox.DiagnosticReason(err.Error()))
			return 500, errors.New("新节点验证失败，原网络状态未完整恢复，请检查日志")
		}
		return 409, fmt.Errorf("新节点验证失败，未接管系统代理：%w", cause)
	}

	var err error
	if hadTUN {
		if _, err := builder.ParseAndValidate(ctx, raw); err != nil {
			return 400, errors.New("节点配置未通过内核校验")
		}
		if err = begin(); err != nil {
			return 409, err
		}
		tunRollback, err = d.applyEmbeddedTUN(ctx, raw, directRouting(route))
	} else {
		err = d.engine.StartWithHandoff(context.Background(), raw, begin)
		if err != nil && !swapping {
			if handoffErr != nil {
				return 409, handoffErr
			}
			return 400, errors.New("新节点准备失败，未切换当前连接：" + singbox.DiagnosticReason(err.Error()))
		}
		if err == nil {
			err = singbox.VerifyLANListener(ctx, settings)
		}
	}
	if err != nil {
		return reject(errors.New(singbox.DiagnosticReason(err.Error())))
	}
	if err = verify(); err != nil {
		return reject(err)
	}

	if relay != nil && !relay.State().Running {
		return reject(errors.New("Xray 传输进程在启动时退出"))
	}
	settings.ActiveProfileID = profile.ID
	if route != nil {
		settings.ActiveRoutingID = route.ID
	}
	// A cold TUN start needs the active relays for its checks. Don't replace
	// the last working profile in storage until those checks have succeeded.
	if mode.persistRules != nil {
		// Keep the previous live session available until OS state and storage agree.
		if needProxy {
			if err = d.sysproxy.Apply(previousProxy); err != nil {
				return reject(errors.New("系统代理重新应用失败"))
			}
			needProxy = false
		}
		if err = mode.persistRules(); err != nil {
			if previousProxy.Enabled {
				if e := d.sysproxy.Restore(); e != nil {
					return 500, fmt.Errorf("规则写入和代理恢复失败：%w", e)
				}
			}
			return reject(err)
		}
	} else if !mode.startTUN && d.repo.SaveSettings(ctx, settings) != nil {
		return reject(errors.New("无法保存当前节点设置"))
	}
	finishMembers(true)
	d.mu.Lock()
	d.activeProfile = profile
	d.activeRouting = route
	d.lanVerified = settings.AllowLAN
	previousRelay := d.profileXray
	d.profileXray = relay
	d.mu.Unlock()
	if previousRelay != nil && previousRelay != relay && !d.policyXrays.owns(previousRelay) {
		if err := previousRelay.Stop(); err != nil {
			d.appendLog("error", "core", "旧 Xray 传输进程未确认停止")
		}
	}
	if relay != nil {
		d.appendLog("info", "core", "当前节点通过 Xray 连接，内置内核负责本地代理和分流")
	}

	if mode.startTUN {
		// Only a cold start can enter here. Never leave a partial connection
		// or apply the automatic system proxy if the requested TUN failed.
		code, err := d.switchTUN(ctx, true, settings)
		if err == nil && runtime.GOOS == "windows" {
			d.tunSession.deferredAutoProxy = settings.AutoSetSystemProxy
		}
		if err == nil && d.repo.SaveSettings(ctx, settings) != nil {
			code, err = 500, errors.New("无法保存当前节点设置")
		}
		if err != nil {
			if cleanupErr := d.stopEmbeddedAndRestoreTUN(); cleanupErr != nil {
				return 500, fmt.Errorf("TUN 连接失败：%w。停止或恢复未确认：%v", err, cleanupErr)
			}
			return code, fmt.Errorf("TUN 连接失败：%w", err)
		}
	}
	if needProxy {
		// The final route has already been verified. If OS application
		// fails, the local core stays available for an explicit retry, and
		// the caller receives the failure, never a connected success.
		if err = d.sysproxy.Apply(sysproxy.Config{
			Enabled: true, Host: settings.MixedListenAddr, Port: settings.MixedPort, Bypass: settings.SystemProxyBypass,
		}); err != nil {
			return 500, fmt.Errorf("核心已启动，但系统代理设置失败：%w", err)
		}
	}
	d.appendLog("info", "connection", fmt.Sprintf("混合端口 %d 已通过本地协议回读；远端连通性以独立检测结果为准", settings.MixedPort))
	return 200, nil
}
