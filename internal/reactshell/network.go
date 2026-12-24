package reactshell

import (
	"errors"
	"net"
	"net/netip"
	"strconv"

	"veyra/internal/platform/egress"
)

type NetworkOptions struct {
	Interfaces    []string `json:"interfaces"`
	SuggestedPort int      `json:"suggested_port"`
}

// LocalNetworkOptions is only requested when editing stopped network settings.
// Bind briefly on loopback, never dial a listener or permanently reserve a port.
func (b *Bridge) LocalNetworkOptions(host string, port, lan int) (NetworkOptions, error) {
	var o NetworkOptions
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" || !addr.IsLoopback() || port < 1 || port > 65535 {
		return o, errors.New("请填写本地回环地址和 1–65535 的端口")
	}
	o.Interfaces, err = egress.Names()
	if err != nil {
		return o, err
	}
	for delta := 0; delta < 32; delta++ {
		next := port + delta
		if next > 65535 {
			next = 1024 + next - 65536
		}
		if next == lan && delta != 0 {
			continue
		}
		ln, e := net.Listen("tcp", net.JoinHostPort(addr.String(), strconv.Itoa(next)))
		if e == nil {
			_ = ln.Close()
			o.SuggestedPort = next
			break
		}
	}
	return o, nil
}
