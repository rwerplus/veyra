//go:build darwin

package tun

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"

	coretun "veyra/internal/core/tun"
)

func platformPrivilege() error {
	if os.Geteuid() != 0 {
		return errors.New("macOS TUN 系统路由接管需要已获授权的 root 进程；不会自动提权")
	}
	return nil
}
func platformResources(_ context.Context, _ coretun.Spec) error { return nil }
func platformRoute(ctx context.Context, addr netip.Addr) (RouteProbe, error) {
	result := RouteProbe{Destination: addr}
	family := "-inet"
	if addr.Is6() {
		family = "-inet6"
	}
	cmd := exec.CommandContext(ctx, "/sbin/route", "-n", "get", family, addr.String())
	cmd.Env = []string{"LC_ALL=C", "LANG=C", "PATH=/sbin:/usr/sbin:/bin:/usr/bin"}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(raw)
		if strings.Contains(msg, "not in table") || strings.Contains(msg, "Network is unreachable") || strings.Contains(msg, "No route to host") {
			result.Unreachable = true
			return result, nil
		}
		return result, errors.New("macOS 无法查询实际路由")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "interface:") {
			i, err := net.InterfaceByName(strings.TrimSpace(strings.TrimPrefix(line, "interface:")))
			if err != nil {
				return result, errors.New("macOS 路由网卡不可用")
			}
			result.InterfaceIndex = i.Index
			return result, nil
		}
	}
	return result, errors.New("macOS 路由缺少出站网卡")
}
