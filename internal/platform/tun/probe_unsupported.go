//go:build !linux && !windows && !darwin

package tun

import (
	"context"
	"errors"
	"net/netip"

	coretun "veyra/internal/core/tun"
)

func platformPrivilege() error                                  { return errors.New("当前系统不支持受控 TUN") }
func platformResources(_ context.Context, _ coretun.Spec) error { return platformPrivilege() }
func platformRoute(_ context.Context, addr netip.Addr) (RouteProbe, error) {
	return RouteProbe{Destination: addr}, platformPrivilege()
}
