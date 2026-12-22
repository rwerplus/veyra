//go:build reactui

// Package frontend embeds only the CI-built, local React distribution. No
// native binary serves the repository's older mock preview.
package frontend

import (
	"embed"
	"io/fs"
)

// Vite's distribution must first be created by remote Windows CI.
//
//go:embed all:dist
var distribution embed.FS

// Assets is the root of the real production frontend, not the dist directory.
var Assets fs.FS = mustSub()

func mustSub() fs.FS {
	a, err := fs.Sub(distribution, "dist")
	if err != nil {
		panic("React frontend distribution missing")
	}
	return a
}
