//go:build reactui

package main

import (
	"context"
	"veyra/internal/api"
	"veyra/internal/reactshell"
)

func awaitTUNRestart(args []string) (<-chan struct{}, error) {
	return reactshell.AwaitTUNRestart(args)
}

func runGUI(ctx context.Context, client *api.Client, version, dataDir string, owned bool) error {
	return reactshell.RunGUI(ctx, client, version, dataDir, owned)
}

const guiDescription = "React + shadcn/ui via Wails"
