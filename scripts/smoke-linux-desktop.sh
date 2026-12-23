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
# The framework starts drawing before the X11 WM reports the window visible.
# Keep its native frame timings and events to distinguish an unpainted window
# from a renderer/presentation failure. These logs contain only fresh QA data.
export VIVA_TRACE=1 VIVA_PROFILE_STARTUP=1
setsid "$binary" > "$report/desktop.log" 2>&1 &
gui_pid=$!
window=
for _ in $(seq 1 45); do
  kill -0 "$gui_pid" || { echo "Desktop process exited before opening a window"; exit 1; }
  window="$(xdotool search --onlyvisible --name '^Velora$' 2>/dev/null | head -n 1 || true)"
  [[ -z "$window" ]] || break
  sleep 1
done
[[ -n "$window" ]] || { echo "No visible Velora window on X11"; exit 1; }
timeout 10 "$binary" ctl status > "$report/daemon-status.json"
jq -e 'type == "object" and (.running == false) and (.system_proxy == false)' "$report/daemon-status.json" >/dev/null
# Capture the actual native window, not the empty Xvfb root or web preview.
# A blank/solid window is not a successful smoke.
capture() {
  local name="$1" file="$report/$1.png"
  local colors=0 i
  # A mapped window can still be a solid clear color while the native renderer
  # prepares its first frame. The smoke must see real content without a click
  # or any other user input; allow a bounded paint period and log its timing.
  for i in $(seq 1 12); do
    kill -0 "$gui_pid" || { echo "Desktop exited while capturing $name"; return 1; }
    xdotool getwindowgeometry "$window" > "$report/$name.geometry.txt"
    if timeout 3 import -window "$window" "$file"; then
      colors="$(identify -format '%k' "$file")"
      printf '%s capture=%s colors=%s\n' "$name" "$i" "$colors" | tee -a "$report/capture-results.txt"
      if [[ "$colors" =~ ^[0-9]+$ ]] && (( colors >= 16 )); then
        return 0
      fi
    fi
    sleep 1
  done
  echo "::error::Native $name remained blank or could not be captured ($colors colors)"
  # Diagnostic evidence only: a root screenshot never substitutes for the
  # window capture. SIGQUIT targets this isolated GUI process and collects a Go
  # stack if the initial native frame is stuck; the smoke still fails.
  timeout 3 import -window root "$report/$name-root-diagnostic.png" || true
  kill -QUIT "$gui_pid" 2>/dev/null || true
  sleep 1
  tail -n 100 "$report/desktop.log" || true
  return 1
}
capture default-window
timeout 15 xdotool windowsize --sync "$window" 960 640
sleep 1
capture resized-window
grep -Eq 'Geometry: 960x640' "$report/resized-window.geometry.txt"

# Exercise only the isolated app's harmless sidebar navigation. The coordinates
# are within the native sidebar at the fresh profile's default 120% scale.
# Compare the central content, excluding sidebar selection and pointer changes,
# so merely hovering the tab cannot pass; screenshots also get visual review.
previous=resized-window
capture_page() {
  local name="$1" y="$2" pixels rc=0
  xdotool mousemove --window "$window" 80 "$y" click 1
  xdotool mousemove --window "$window" 500 60
  sleep 1
  capture "$name"
  convert "$report/$previous.png" -crop 700x510+230+75 +repage "$tmp/previous.png"
  convert "$report/$name.png" -crop 700x510+230+75 +repage "$tmp/current.png"
  pixels="$(compare -metric AE "$tmp/previous.png" "$tmp/current.png" null: 2>&1)" || rc=$?
  [[ "$rc" == 0 || "$rc" == 1 ]] && [[ "$pixels" =~ ^[0-9]+$ ]] && (( pixels > 1000 )) || {
    echo "::error::Navigation did not visibly change the main content of $name (pixels=$pixels)"
    return 1
  }
  printf '%s changed_content_pixels=%s\n' "$name" "$pixels" >> "$report/capture-results.txt"
  previous="$name"
}
capture_page policy-window 123
capture_page connections-window 257
capture_page settings-window 390
capture_page cores-window 435
printf 'Native X11 window, sidebar navigation and daemon handshake passed; screenshots require human visual review.\n' > "$report/result.txt"
