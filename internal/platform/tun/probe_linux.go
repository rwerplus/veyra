//go:build linux

package tun

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"

	coretun "veyra/internal/core/tun"
)

func hasNetAdmin(status string) bool {
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "CapEff:") {
			value, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "CapEff:")), 16, 64)
			return err == nil && value&(1<<12) != 0 // CAP_NET_ADMIN
		}
	}
	return false
}
func platformPrivilege() error {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil || !hasNetAdmin(string(status)) {
		return errors.New("Linux TUN 需要当前进程具备 CAP_NET_ADMIN；不会自动提权")
	}
	info, err := os.Stat("/dev/net/tun")
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return errors.New("Linux /dev/net/tun 不存在或不是字符设备")
	}
	return nil
}
func ipCommand(ctx context.Context, args ...string) ([]byte, error) {
	for _, path := range []string{"/usr/sbin/ip", "/sbin/ip", "/usr/bin/ip", "/bin/ip"} {
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Env = []string{"LC_ALL=C", "LANG=C", "PATH=/usr/sbin:/sbin:/usr/bin:/bin"}
			return cmd.CombinedOutput()
		}
	}
	return nil, errors.New("Linux 缺少 iproute2 路由查询命令")
}
func platformResources(ctx context.Context, spec coretun.Spec) error {
	// Check both families. Never replace existing policy rules/routes.
	for _, family := range []string{"-4", "-6"} {
		raw, err := ipCommand(ctx, "-j", family, "rule", "show")
		if err != nil {
			return errors.New("Linux 无法确认原有策略路由规则")
		}
		var rules []struct {
			Priority int `json:"priority"`
			Table    any `json:"table"`
		}
		if json.Unmarshal(raw, &rules) != nil {
			return errors.New("Linux 策略路由数据无效")
		}
		for _, r := range rules {
			tableMatches := false
			switch v := r.Table.(type) {
			case float64:
				tableMatches = int(v) == spec.TableIndex
			case string:
				tableMatches = v == strconv.Itoa(spec.TableIndex)
			}
			if tableMatches || (r.Priority >= spec.RuleIndex && r.Priority <= spec.RuleIndex+32) {
				return errors.New("TUN 预留 Linux 策略索引已被其他程序占用")
			}
		}
		raw, err = ipCommand(ctx, "-j", family, "route", "show", "table", strconv.Itoa(spec.TableIndex))
		if err != nil {
			if strings.Contains(string(raw), "FIB table does not exist") {
				continue
			}
			return errors.New("Linux 无法确认预留 TUN 路由表")
		}
		var routes []json.RawMessage
		if json.Unmarshal(raw, &routes) != nil {
			return errors.New("Linux 路由表数据无效")
		}
		if len(routes) != 0 {
			return errors.New("TUN 预留 Linux 路由表已被其他程序占用")
		}
	}
	return nil
}
func platformRoute(ctx context.Context, addr netip.Addr) (RouteProbe, error) {
	result := RouteProbe{Destination: addr}
	family := "-4"
	if addr.Is6() {
		family = "-6"
	}
	raw, err := ipCommand(ctx, "-j", family, "route", "get", addr.String())
	if err != nil {
		msg := string(raw)
		if strings.Contains(msg, "Network is unreachable") || strings.Contains(msg, "No route to host") {
			result.Unreachable = true
			return result, nil
		}
		return result, errors.New("Linux 无法查询实际路由")
	}
	var routes []struct {
		Dev  string `json:"dev"`
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &routes) != nil || len(routes) != 1 {
		return result, errors.New("Linux 实际路由查询结果无效")
	}
	if routes[0].Type == "unreachable" || routes[0].Type == "blackhole" || routes[0].Type == "prohibit" {
		result.Unreachable = true
		return result, nil
	}
	if routes[0].Dev == "" {
		return result, errors.New("Linux 路由缺少出站网卡")
	}
	i, err := net.InterfaceByName(routes[0].Dev)
	if err != nil {
		return result, errors.New("Linux 路由网卡不可用")
	}
	result.InterfaceIndex = i.Index
	return result, nil
}
