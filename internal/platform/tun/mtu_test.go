package tun

import (
	"net"
	"testing"
)

func TestMTUFromPreflightInterfaces(t *testing.T) {
	routes := []RouteProbe{{InterfaceIndex: 1}, {InterfaceIndex: 2}, {Unreachable: true}}
	ifaces := []net.Interface{{Index: 1, MTU: 1500, Flags: net.FlagUp}, {Index: 2, MTU: 1380, Flags: net.FlagUp}, {Index: 3, MTU: 1290, Flags: net.FlagUp}}
	for _, tc := range []struct{ mtu, want int }{{1380, 1300}, {1500, 1420}, {1290, 1280}, {9000, 1420}, {0, 1400}} {
		ifaces[1].MTU = tc.mtu
		if got := egressMTU(routes, ifaces); got != tc.want {
			t.Errorf("egress %d, got %d", tc.mtu, got)
		}
	}
	if egressMTU(routes, ifaces[:1]) != 1400 || egressMTU(nil, ifaces) != 1400 {
		t.Fatal("missing route must keep original MTU")
	}
}
