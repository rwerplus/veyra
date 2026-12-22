//go:build !windows

package api

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

func Listen(address string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(address), 0o700); err != nil {
		return nil, fmt.Errorf("create socket dir: %w", err)
	}
	_ = os.Remove(address)
	ln, err := net.Listen("unix", address)
	if err != nil {
		return nil, fmt.Errorf("listen unix %q: %w", address, err)
	}
	_ = os.Chmod(address, 0o600)
	return ln, nil
}

func DialContext(ctx context.Context, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", address)
}
