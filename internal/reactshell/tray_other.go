//go:build reactui && !windows

package reactshell

import (
	"context"

	"veyra/internal/store"
)

// These platforms keep the original native GUI for release until an equivalent
// Wails tray lifecycle is independently verified. Never hide a window that
// has no actual native recovery affordance.
func startDesktopTray(_ context.Context, _ string, c trayCallbacks, _ store.Snapshot) desktopTray {
	c.Changed(false)
	return nil
}
