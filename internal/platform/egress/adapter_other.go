//go:build !windows

package egress

import "net"

func physical(net.Interface) bool { return false }
