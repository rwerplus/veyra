// Package tun performs read-only operating system TUN permission and routing
// checks. It never modifies routing tables, DNS, interfaces or privileges.
package tun

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"time"

	coretun "veyra/internal/core/tun"
)

// RouteProbe is an OS route lookup, not a network request.
type RouteProbe struct {
	Destination    netip.Addr
	InterfaceIndex int
	Unreachable    bool
}
type Snapshot struct {
	Spec   coretun.Spec
	Routes []RouteProbe
}

var defaultProbes = []netip.Addr{
	netip.MustParseAddr("1.1.1.1"),     // lower half of IPv4
	netip.MustParseAddr("203.0.113.1"), // upper half of IPv4
	netip.MustParseAddr("2001:db8::1"), // lower half of IPv6
	netip.MustParseAddr("9000::1"),     // upper half of IPv6 (lookup only)
}

// WindowsAccess reports the token of the daemon that will create the adapter.
// A GUI started as administrator may still be using an older non-elevated daemon.
func WindowsAccess() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if platformPrivilege() != nil {
		return "standard"
	}
	return "admin"
}

// Capture checks privileges, unused interface/address ranges and reserved OS
// routing resources before taking a baseline. No network sockets are opened.
func Capture(ctx context.Context, spec coretun.Spec, extra ...netip.Addr) (Snapshot, error) {
	var baseline Snapshot
	if err := spec.Validate(); err != nil {
		return baseline, err
	}
	if spec.Platform != runtime.GOOS {
		return baseline, errors.New("TUN 平台参数与本机不一致")
	}
	if err := platformPrivilege(); err != nil {
		return baseline, err
	}
	if err := platformResources(ctx, spec); err != nil {
		return baseline, err
	}
	if err := unusedInterface(spec); err != nil {
		return baseline, err
	}
	baseline.Spec = spec
	seen := map[netip.Addr]bool{}
	for _, addr := range append(append([]netip.Addr{}, defaultProbes...), extra...) {
		if !addr.IsValid() || addr.Zone() != "" {
			return Snapshot{}, errors.New("TUN 路由探针地址无效")
		}
		addr = addr.Unmap()
		if seen[addr] {
			continue
		}
		seen[addr] = true
		route, err := platformRoute(ctx, addr)
		if err != nil {
			return Snapshot{}, err
		}
		baseline.Routes = append(baseline.Routes, route)
	}
	return baseline, nil
}

func interfacePrefixes(i net.Interface) ([]netip.Prefix, error) {
	addr, err := i.Addrs()
	if err != nil {
		return nil, errors.New("无法检查当前网卡地址")
	}
	out := []netip.Prefix{}
	for _, a := range addr {
		switch ip := a.(type) {
		case *net.IPNet:
			n, bits := ip.Mask.Size()
			addr, ok := netip.AddrFromSlice(ip.IP)
			if !ok || bits == 0 {
				continue
			}
			if bits == 32 {
				addr = addr.Unmap()
			}
			if addr.BitLen() != bits {
				continue
			}
			out = append(out, netip.PrefixFrom(addr, n))
		default:
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out = append(out, p)
			}
		}
	}
	return out, nil
}
func sameName(platform, name, other string) bool {
	return name == other || (platform == "windows" && strings.EqualFold(name, other))
}

// CheckNameAvailable is an early, read-only check for the settings editor.
// Capture checks again before enabling TUN in case an adapter appeared later.
func CheckNameAvailable(name string) error {
	if runtime.GOOS == "darwin" {
		return nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return errors.New("无法读取本机网卡")
	}
	return checkName(ifaces, runtime.GOOS, name)
}

func checkName(ifaces []net.Interface, platform, name string) error {
	for _, i := range ifaces {
		if name != "" && sameName(platform, name, i.Name) {
			return errors.New("TUN 网卡名称已被占用，请换一个名称")
		}
	}
	return nil
}

func unusedInterface(spec coretun.Spec) error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return errors.New("无法读取本机网卡")
	}
	if err := checkName(ifaces, spec.Platform, spec.InterfaceName); err != nil {
		return err
	}
	for _, i := range ifaces {
		prefixes, err := interfacePrefixes(i)
		if err != nil {
			return err
		}
		for _, p := range prefixes {
			if p.Overlaps(spec.IPv4) || p.Overlaps(spec.IPv6) {
				return errors.New("TUN 网段与已有网卡重叠；不能接管其他 VPN 或网络")
			}
		}
	}
	return nil
}
func activeInterface(spec coretun.Spec) (int, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return 0, errors.New("无法读取实际 TUN 网卡")
	}
	index := 0
	for _, i := range ifaces {
		prefixes, err := interfacePrefixes(i)
		if err != nil {
			return 0, err
		}
		has4, has6 := false, false
		for _, p := range prefixes {
			if p == spec.IPv4 {
				has4 = true
			}
			if p == spec.IPv6 {
				has6 = true
			}
		}
		if !has4 && !has6 {
			continue
		}
		if !has4 || !has6 || i.Flags&net.FlagUp == 0 || (spec.InterfaceName != "" && !sameName(spec.Platform, spec.InterfaceName, i.Name)) || index != 0 {
			return 0, errors.New("TUN 网卡双栈地址、名称或状态未通过检查")
		}
		index = i.Index
	}
	if index == 0 {
		return 0, errors.New("未发现已启动的双栈 TUN 网卡")
	}
	return index, nil
}
func (s Snapshot) active(ctx context.Context) error {
	index, err := activeInterface(s.Spec)
	if err != nil {
		return err
	}
	if len(s.Routes) < 4 {
		return errors.New("TUN 缺少完整的启动前路由快照")
	}
	for _, prior := range s.Routes {
		got, err := platformRoute(ctx, prior.Destination)
		if err != nil {
			return err
		}
		if got.Unreachable || got.InterfaceIndex != index {
			return fmt.Errorf("TUN 系统路由未覆盖 %s", prior.Destination)
		}
	}
	return nil
}
func (s Snapshot) restored(ctx context.Context) error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return errors.New("无法检查已停止的 TUN 网卡")
	}
	for _, i := range ifaces {
		prefixes, err := interfacePrefixes(i)
		if err != nil {
			return err
		}
		for _, p := range prefixes {
			if p == s.Spec.IPv4 || p == s.Spec.IPv6 {
				return errors.New("TUN 网卡地址仍未清理")
			}
		}
	}
	if len(s.Routes) < 4 {
		return errors.New("TUN 缺少原始系统路由快照")
	}
	for _, prior := range s.Routes {
		got, err := platformRoute(ctx, prior.Destination)
		if err != nil {
			return err
		}
		if got.Unreachable != prior.Unreachable || got.InterfaceIndex != prior.InterfaceIndex {
			return fmt.Errorf("系统路由 %s 未恢复到启动前网卡；请检查其他 VPN/网络变更", prior.Destination)
		}
	}
	return platformResources(ctx, s.Spec)
}
func wait(ctx context.Context, check func(context.Context) error) error {
	timer := time.NewTicker(100 * time.Millisecond)
	defer timer.Stop()
	var last error
	for {
		if err := ctx.Err(); err != nil {
			if last != nil {
				return last
			}
			return err
		}
		last = check(ctx)
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return last
		case <-timer.C:
		}
	}
}

// WaitActive must pass after actual core startup. This verifies route ownership,
// not end-to-end packet transport or firewall kill-switch behavior.
func (s Snapshot) WaitActive(ctx context.Context) error { return wait(ctx, s.active) }

// WaitRestored verifies restoration, never edits another application's routes.
func (s Snapshot) WaitRestored(ctx context.Context) error { return wait(ctx, s.restored) }
