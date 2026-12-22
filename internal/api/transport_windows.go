//go:build windows

package api

import (
	"context"
	"fmt"
	"net"

	"github.com/Microsoft/go-winio"
)

func Listen(address string) (net.Listener, error) {
	ln, err := winio.ListenPipe(address, &winio.PipeConfig{
		MessageMode:      false,
		InputBufferSize:  65536,
		OutputBufferSize: 65536,
	})
	if err != nil {
		return nil, fmt.Errorf("listen named pipe %q: %w", address, err)
	}
	return ln, nil
}

func DialContext(ctx context.Context, address string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, address)
}
