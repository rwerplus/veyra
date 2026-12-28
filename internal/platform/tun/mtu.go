package tun

import "net"

// RecommendedMTU uses only egress interfaces verified in the pre-TUN route
// snapshot. It makes no network requests and never edits the physical NIC.
// This is an interface-based estimate, not a path MTU measurement.
func (s Snapshot) RecommendedMTU() int {
	interfaces, err := net.Interfaces()
	if err != nil {
		return 1400
	}
	return egressMTU(s.Routes, interfaces)
}

func egressMTU(routes []RouteProbe, interfaces []net.Interface) int {
	minMTU := 0
	for _, route := range routes {
		if route.Unreachable {
			continue
		}
		found := false
		for _, iface := range interfaces {
			if iface.Index != route.InterfaceIndex || iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			if iface.MTU < 1280 {
				return 1400
			}
			if minMTU == 0 || iface.MTU < minMTU {
				minMTU = iface.MTU
			}
			found = true
			break
		}
		if !found {
			return 1400
		}
	}
	if minMTU == 0 {
		return 1400
	}
	// Leave encapsulation headroom and honor the IPv6 minimum. Never
	// propagate a jumbo frame setting from a LAN to the virtual interface.
	return max(1280, min(1440, minMTU-80))
}
