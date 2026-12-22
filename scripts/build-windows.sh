#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist

BUILD_TAGS="with_clash_api"
if [[ "${1:-}" == "--full" ]]; then
  BUILD_TAGS="with_quic,with_utls,with_wireguard,with_gvisor,with_clash_api"
  echo "[Veyra] Building Windows .exe with full protocol tags (${BUILD_TAGS})..."
else
  echo "[Veyra] Building standard pure-Go Windows .exe (no console window)..."
fi

if [[ -n "$BUILD_TAGS" ]]; then
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
    -tags "$BUILD_TAGS" \
    -trimpath -ldflags "-s -w -H=windowsgui" \
    -o dist/veyra.exe ./cmd/veyra
else
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
    -trimpath -ldflags "-s -w -H=windowsgui" \
    -o dist/veyra.exe ./cmd/veyra
fi

ls -lh dist/veyra.exe
