#!/usr/bin/env bash
# CI only. Mount actual package and verify daemon/IPC without pretending the
# hosted runner is an interactive physical Mac.
set -euo pipefail
package="${1:?missing DMG}"
report="${2:?missing report directory}"
mkdir -p "$report"
report="$(cd "$report" && pwd)"
stage="$(mktemp -d /tmp/veyra-macos-smoke.XXXXXX)"
mount="$stage/mount"
mkdir "$mount"
daemon_pid=
mounted=false
cleanup() {
  if [[ -n "$daemon_pid" ]]; then
    kill -TERM "$daemon_pid" 2>/dev/null || true
    for _ in 1 2 3 4 5; do kill -0 "$daemon_pid" 2>/dev/null || break; sleep 1; done
    kill -KILL "$daemon_pid" 2>/dev/null || true
    wait "$daemon_pid" 2>/dev/null || true
  fi
  if [[ "$mounted" == true ]]; then
    hdiutil detach "$mount" >/dev/null 2>&1 || hdiutil detach -force "$mount" >/dev/null 2>&1 || true
  fi
  rm -rf "$stage"
}
trap cleanup EXIT
hdiutil attach -readonly -nobrowse -mountpoint "$mount" "$package" > "$report/dmg-mount.txt"
mounted=true
binary="$mount/Velora.app/Contents/MacOS/velora"
test -x "$binary"
test -s "$mount/Velora.app/Contents/Resources/LICENSES.txt"
grep -Fx 'Velora-LICENSE' "$mount/Velora.app/Contents/Resources/LICENSES.txt" >/dev/null
export VEYRA_DATA_DIR="$stage/data"
"$binary" --version > "$report/version.txt"
grep -E '^velora ' "$report/version.txt"
"$binary" daemon > "$report/daemon.stdout.txt" 2> "$report/daemon.stderr.txt" &
daemon_pid=$!
ready=false
for _ in $(seq 1 15); do
  kill -0 "$daemon_pid"
  if "$binary" ctl status > "$report/status.json" 2> "$report/status.stderr.txt"; then
    jq -e 'type=="object" and .running==false and .system_proxy==false' "$report/status.json" >/dev/null
    ready=true
    break
  fi
  sleep 1
done
[[ "$ready" == true ]]
printf 'Packaged macOS application/version/daemon IPC passed. Interactive UI NOT verified.\n' > "$report/package-smoke-result.txt"
