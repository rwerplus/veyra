package daemon

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"time"

	"veyra/internal/core/builder"
	"veyra/internal/core/connection"
	"veyra/internal/core/drivers/xray"
	"veyra/internal/core/external"
	"veyra/internal/storage"
)

// A profile uses Xray only for its transport. Keep the authenticated LAN
// inbound, mixed port, routing rules, accounting and proxy ownership in Veyra.
func (d *Daemon) startXHTTP(ctx context.Context, p storage.Profile, s storage.GlobalSettings, onExit func()) (*external.Supervisor, error) {
	raw, err := xray.BuildXHTTPProfile(p)
	if err != nil {
		return nil, err
	}
	installed, err := d.cores.List("xray")
	if len(installed) == 0 {
		if err != nil {
			return nil, errors.New("无法校验已安装的官方 Xray 内核")
		}
		return nil, errors.New("XHTTP 节点需要安装官方 Xray 内核，请在内核管理中安装")
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("无法为 Xray 分配独立端口")
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if port == s.MixedPort || (s.AllowLAN && port == s.LANPort) {
		return nil, errors.New("Xray 临时端口与本地监听冲突，请重试")
	}
	root := "core-probes"
	if onExit != nil {
		root = "core-sessions"
	}
	supervisor := external.New(filepath.Join(d.opts.Endpoint.DataDir, root), onExit)
	if err = supervisor.Start(ctx, installed[0], raw, port); err != nil {
		_ = supervisor.Stop()
		return nil, errors.New("Xray 原生配置校验或进程启动失败，请检查内核版本和节点参数")
	}
	return supervisor, nil
}

// Probes never start/stop the active core, change TUN or touch the system proxy.
func (d *Daemon) probeXHTTP(ctx context.Context, p storage.Profile, s storage.GlobalSettings) (int, error) {
	select {
	case d.xrayProbeSlots <- struct{}{}:
		defer func() { <-d.xrayProbeSlots }()
	case <-ctx.Done():
		return 0, errors.New("测速请求已取消")
	}
	supervisor, err := d.startXHTTP(ctx, p, s, nil)
	if err != nil {
		return 0, err
	}
	defer supervisor.Stop()
	ep := connection.Endpoint{Host: "127.0.0.1", Port: supervisor.State().Port}
	return connection.ProbePath(ctx, ep, s.TestURL, time.Duration(s.TestTimeoutSec)*time.Second, nil)
}

// Only substitute the primary outbound in the temporary runtime input. Never
// persist the loopback address in the profile or expose it as the active node.
func buildWithTransport(in builder.BuildInput, relay *external.Supervisor) ([]byte, error) {
	if relay != nil {
		state := relay.State()
		if !state.Running {
			return nil, errors.New("Xray 传输进程未运行")
		}
		in.Profile = &storage.Profile{Protocol: "socks", Address: "127.0.0.1", Port: state.Port, ConfigJSON: "{}"}
	}
	return builder.Build(in)
}

// An exit callback may arrive after rollback or after a successful switch.
// Never tear down the replacement session on behalf of a retired process.
func (d *Daemon) profileXrayExited() {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if d.profileXray == nil || d.profileXray.State().Running {
		return
	}
	d.appendLog("error", "core", "Xray 传输进程意外退出，正在断开节点")
	if err := d.sysproxy.Restore(); err != nil {
		d.appendLog("error", "sysproxy", "系统代理恢复失败，请检查系统代理设置")
	}
	if err := d.stopEmbeddedAndRestoreTUN(); err != nil {
		d.appendLog("error", "core", "停止节点失败，请重试断开")
	}
	d.emitStatus(context.Background())
}
