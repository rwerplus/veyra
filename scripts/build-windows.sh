#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist

if [[ "${1:-}" == "--legacy" ]]; then
  BUILD_TAGS="with_quic,with_utls,with_wireguard,with_gvisor,with_clash_api"
  echo "[Velora] Building legacy Windows .exe (${BUILD_TAGS})..."
else
  echo "[Velora] Building React frontend (frontend/dist)..."
  (cd frontend && ([ -d node_modules ] || npm ci --ignore-scripts --no-fund --no-audit) && npm run build)
  BUILD_TAGS="with_quic,with_utls,with_wireguard,with_gvisor,with_clash_api,reactui,desktop,production"
  echo "[Velora] Building React Windows .exe (${BUILD_TAGS})..."
fi

GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
  -tags "$BUILD_TAGS" \
  -trimpath -ldflags "-s -w -H=windowsgui" \
  -o dist/velora.exe ./cmd/veyra

ls -lh dist/velora.exe
