package daemon

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"runtime"
	"time"

	"veyra/internal/core/builder"
	"veyra/internal/core/connection"
	"veyra/internal/core/drivers/xray"
	"veyra/internal/core/external"
	"veyra/internal/platform/egress"
	"veyra/internal/storage"
)

// The managed Windows relay must have a fixed, independently routed upstream.
// With a hostname, Xray could resolve its own endpoint through the TUN DNS relay.
// Never open TUN for generic native cores or an unbound Xray process.
func xrayTUNBlock(p *storage.Profile, iface string) string {
	if runtime.GOOS != "windows" {
		return "此平台的 Xray 节点暂不支持 TUN"
	}
	if iface == "" {
		return "请先在「网络与代理」为节点选择出口网卡"
	}
	if p == nil {
		return "请重新连接节点"
	}
	addr, err := netip.ParseAddr(p.Address)
	if err != nil || addr.Zone() != "" || !addr.Unmap().IsGlobalUnicast() {
		return "Xray 开启 TUN 需要使用固定 IP 的节点"
	}
	return ""
}

// A profile uses Xray only for its transport. Keep the authenticated LAN
// inbound, mixed port, routing rules, accounting and proxy ownership in Velora.
func (d *Daemon) startXrayRelay(ctx context.Context, p storage.Profile, s storage.GlobalSettings, onExit func()) (*external.Supervisor, error) {
	if err := egress.Check(s.XrayInterface); err != nil {
		return nil, err
	}
	raw, err := xray.BuildProfile(p)
	if err != nil {
		return nil, err
	}
	installed, err := d.cores.List("xray")
	if len(installed) == 0 {
		if err != nil {
			return nil, errors.New("无法校验已安装的官方 Xray 内核")
		}
		return nil, errors.New("请在「系统设置 → 内核管理」安装官方 Xray 内核后重试")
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
	supervisor := external.NewProfile(filepath.Join(d.opts.Endpoint.DataDir, root), onExit, s.XrayInterface)
	if err = supervisor.Start(ctx, installed[0], raw, port); err != nil {
		_ = supervisor.Stop()
		reason := "Xray " + installed[0].Version + " " + external.RelayStartReason(err)
		d.appendLog("error", "core", reason)
		return nil, errors.New(reason)
	}
	return supervisor, nil
}

// Probes never start/stop the active core, change TUN or touch the system proxy.
func (d *Daemon) probeXrayRelay(ctx context.Context, p storage.Profile, s storage.GlobalSettings) (int, error) {
	select {
	case d.xrayProbeSlots <- struct{}{}:
		defer func() { <-d.xrayProbeSlots }()
	case <-ctx.Done():
		return 0, errors.New("测速请求已取消")
	}
	if d.tunVerified() {
		if reason := xrayTUNBlock(&p, s.XrayInterface); reason != "" {
			return 0, errors.New(reason)
		}
	}
	supervisor, err := d.startXrayRelay(ctx, p, s, nil)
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
	if (d.profileXray == nil || d.profileXray.State().Running) && d.policyXrays.running() {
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
