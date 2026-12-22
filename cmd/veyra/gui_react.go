//go:build reactui

package main

import (
	"context"
	"veyra/internal/api"
	"veyra/internal/reactshell"
)

func runGUI(ctx context.Context, client *api.Client, version, dataDir string) error {
	return reactshell.RunGUI(ctx, client, version, dataDir)
}

const guiDescription = "React + shadcn/ui via Wails"
