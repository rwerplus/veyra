//go:build windows

package api

import (
	"context"
	"fmt"
	"net"

	"github.com/Microsoft/go-winio"
)

func Listen(address string) (net.Listener, error) {
	sddl, err := privateSDDL(false)
	if err != nil {
		return nil, fmt.Errorf("create named pipe security descriptor: %w", err)
	}
	// Allow the same user’s medium-integrity desktop to reach a UAC worker.
	// The private user SID DACL and per-process bearer token still apply.
	sddl += "S:(ML;;NW;;;ME)"
	ln, err := winio.ListenPipe(address, &winio.PipeConfig{
		SecurityDescriptor: sddl,
		MessageMode:        false,
		InputBufferSize:    65536,
		OutputBufferSize:   65536,
	})
	if err != nil {
		return nil, fmt.Errorf("listen named pipe %q: %w", address, err)
	}
	return ln, nil
}

func DialContext(ctx context.Context, address string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, address)
}
