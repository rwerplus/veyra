// Package egress lists adapters eligible for an explicit Windows node connection.
// It never changes a system route or chooses an interface on the user's behalf.
package egress

import (
	"errors"
	"net"
	"sort"
)

// Names deliberately omits VPNs, loopback, virtual switches and disconnected NICs.
func Names() ([]string, error) {
	adapters, err := net.Interfaces()
	if err != nil {
		return nil, errors.New("无法读取系统网卡")
	}
	names := []string{}
	for _, i := range adapters {
		if i.Flags&net.FlagUp != 0 && i.Flags&net.FlagLoopback == 0 && physical(i) {
			names = append(names, i.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

func Check(name string) error {
	if name == "" {
		return nil
	}
	i, err := net.InterfaceByName(name)
	if err != nil || i.Name != name || i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || !physical(*i) {
		return errors.New("所选出口网卡不可用，请在「网络与代理」中重新选择，或恢复跟随系统")
	}
	return nil
}
