package rulesets

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"io"
	"time"
)

// Generated from the fixed HTTPS providers with scripts/pack-rules.go.
// Store just the source payloads. Recompile them with the running sing-box
// version using the same validation and atomic publication as an update.
//
//go:embed snapshot.zip
var snapshot []byte

// Bootstrap never goes online or replaces a usable local generation.
func Bootstrap(ctx context.Context, dir string) (*Collection, error) {
	if cached, err := Load(dir); err == nil {
		return cached, nil
	}
	z, err := zip.NewReader(bytes.NewReader(snapshot), int64(len(snapshot)))
	if err != nil || len(z.File) != len(providers) {
		return nil, errors.New("内置规则库不完整")
	}
	// Keep the snapshot age so a first launch can refresh it in the background.
	updated := min(z.File[0].Modified.Unix(), time.Now().Unix())
	return publish(ctx, dir, updated, func(_ context.Context, tag string) ([]byte, error) {
		f, err := z.Open(tag + ".yaml")
		if err != nil {
			return nil, err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		if err != nil || len(data) > maxBytes {
			return nil, errors.New("内置规则文件无效")
		}
		return data, nil
	})
}
