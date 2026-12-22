//go:build !reactui

package main

import (
	"context"
	"veyra/internal/api"
	vapp "veyra/internal/app"
)

// Keep the last validated native GUI as a fallback while React reaches parity.
func runGUI(ctx context.Context, client *api.Client, version, dataDir string) error {
	return vapp.RunGUI(ctx, client, version, dataDir)
}

const guiDescription = "Viva native UI"
