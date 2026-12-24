//go:build windows

package tun

import (
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	coretun "veyra/internal/core/tun"
)

func platformPrivilege() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请先从托盘退出 Velora，再右键以管理员身份运行。Windows 版已内置 Wintun，无需另装服务")
	}
	return nil
}
func platformResources(ctx context.Context, _ coretun.Spec) error {
	// An existing VPN taking a probe route can keep winning the same split defaults.
	// Do not stack adapters, even when the proposed TUN has a different name.
	const propVirtual = 53 // IF_TYPE_PROP_VIRTUAL (including Wintun)
	for _, ip := range defaultProbes {
		route, err := platformRoute(ctx, ip)
		if err != nil {
			return err
		}
		if route.Unreachable {
			continue
		}
		row := windows.MibIfRow2{InterfaceIndex: uint32(route.InterfaceIndex)}
		if windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &row) != nil {
			return errors.New("无法核实当前路由使用的网卡")
		}
		if row.Type == propVirtual || row.Type == windows.IF_TYPE_TUNNEL {
			return errors.New("其他虚拟网卡正在接管路由，请先关闭其他软件的 TUN 或 VPN")
		}
	}
	return nil
}

var bestInterfaceEx = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetBestInterfaceEx")

func platformRoute(ctx context.Context, addr netip.Addr) (RouteProbe, error) {
	result := RouteProbe{Destination: addr}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	// SOCKADDR_IN/IN6 ABI layout for GetBestInterfaceEx; this is a pure
	// local routing table lookup, not a sent packet.
	var raw [28]byte
	if addr.Is4() {
		binary.LittleEndian.PutUint16(raw[:2], 2) // AF_INET
		a := addr.As4()
		copy(raw[4:8], a[:])
	} else {
		binary.LittleEndian.PutUint16(raw[:2], 23) // AF_INET6
		a := addr.As16()
		copy(raw[8:24], a[:])
	}
	if err := bestInterfaceEx.Find(); err != nil {
		return result, errors.New("Windows 路由查询 API 不可用")
	}
	var index uint32
	code, _, _ := bestInterfaceEx.Call(uintptr(unsafe.Pointer(&raw[0])), uintptr(unsafe.Pointer(&index)))
	runtime.KeepAlive(raw)
	runtime.KeepAlive(&index)
	if code != 0 {
		// ERROR_NOT_FOUND, ERROR_NETWORK_UNREACHABLE, WSAENETUNREACH.
		if code == 1168 || code == 1231 || code == 10051 {
			result.Unreachable = true
			return result, nil
		}
		return result, syscall.Errno(code)
	}
	if index == 0 {
		return result, errors.New("Windows 路由查询未返回有效网卡")
	}
	result.InterfaceIndex = int(index)
	return result, nil
}
