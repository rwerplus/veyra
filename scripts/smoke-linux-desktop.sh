#!/usr/bin/env bash
# CI only: requires a fresh Xvfb session and an extracted, packaged executable.
# Never starts a proxy or connects to a remote endpoint.
set -euo pipefail
binary="$(realpath "${1:?missing packaged binary}")"
report="$(realpath -m "${2:?missing report directory}")"
mkdir -p "$report"
[[ -x "$binary" ]]
tmp="$(mktemp -d /tmp/veyra-native-smoke.XXXXXX)"
# Fresh config/SQLite/IPC paths; no personal or previously persisted settings.
export HOME="$tmp/home"
export XDG_CONFIG_HOME="$HOME/.config"
export XDG_DATA_HOME="$HOME/.local/share"
export XDG_RUNTIME_DIR="$tmp/runtime"
export VEYRA_DATA_DIR="$tmp/data"
mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_DATA_HOME" "$XDG_RUNTIME_DIR" "$VEYRA_DATA_DIR"
chmod 700 "$XDG_RUNTIME_DIR" "$VEYRA_DATA_DIR"
unset DBUS_SESSION_BUS_ADDRESS
gui_pid=
wm_pid=
cleanup() {
  # The isolated process group belongs only to the smoke-test client and its daemon.
  if [[ -n "$gui_pid" ]]; then
    kill -TERM -- "-$gui_pid" 2>/dev/null || true
    sleep 1
    kill -KILL -- "-$gui_pid" 2>/dev/null || true
    wait "$gui_pid" 2>/dev/null || true
  fi
  if [[ -n "$wm_pid" ]]; then kill "$wm_pid" 2>/dev/null || true; wait "$wm_pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
openbox --sm-disable > "$report/window-manager.log" 2>&1 &
wm_pid=$!
sleep 1
kill -0 "$wm_pid"
setsid "$binary" > "$report/desktop.log" 2>&1 &
gui_pid=$!
window=
for _ in $(seq 1 45); do
  kill -0 "$gui_pid" || { echo "Desktop process exited before opening a window"; exit 1; }
  window="$(xdotool search --onlyvisible --name '^Veyra$' 2>/dev/null | head -n 1 || true)"
  [[ -z "$window" ]] || break
  sleep 1
done
[[ -n "$window" ]] || { echo "No visible Veyra window on X11"; exit 1; }
timeout 10 "$binary" ctl status > "$report/daemon-status.json"
jq -e 'type == "object" and (.running == false) and (.system_proxy == false)' "$report/daemon-status.json" >/dev/null
# Capture the actual native window, not the empty Xvfb root or web preview.
# A blank/solid window is not a successful smoke.
capture() {
  local name="$1" file="$report/$1.png"
  sleep 2
  kill -0 "$gui_pid"
  xdotool getwindowgeometry "$window" > "$report/$name.geometry.txt"
  timeout 15 import -window "$window" "$file"
  colors="$(identify -format '%k' "$file")"
  [[ "$colors" =~ ^[0-9]+$ ]] && (( colors >= 16 ))
}
capture default-window
timeout 15 xdotool windowsize --sync "$window" 960 640
capture resized-window
grep -Eq 'Geometry: 960x640' "$report/resized-window.geometry.txt"
printf 'Native X11 window and daemon handshake passed; screenshots require human visual review.\n' > "$report/result.txt"
