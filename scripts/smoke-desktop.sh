#!/usr/bin/env bash
# End to end smoke test of the real Wails window under a virtual display.
# Needs: xvfb-run, xdotool, ImageMagick (import, compare), python3. Linux only.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
display=":${SMOKE_DISPLAY:-79}"
pids=()
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  [ -f "/tmp/.X${display#:}-lock" ] && kill "$(cat "/tmp/.X${display#:}-lock")" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

for tool in xvfb-run xdotool import compare python3; do
  command -v "$tool" >/dev/null || { echo "skip: $tool not installed"; exit 0; }
done

mkdir -p "$work/srv" "$work/cfg" "$work/dl"
head -c 400000 /dev/urandom > "$work/srv/smoke.bin"
(cd "$work/srv" && exec python3 -m http.server 18991 --bind 127.0.0.1 >/dev/null 2>&1) &
pids+=($!)

if [ -n "${GODL_BIN:-}" ]; then
  cp "$GODL_BIN" "$work/godownloader"
else
  (cd "$root" && CGO_ENABLED=0 go build -tags purego -o "$work/godownloader" ./cmd/godownloader)
fi
GDK_BACKEND=x11 WEBKIT_DISABLE_COMPOSITING_MODE=1 WEBKIT_DISABLE_DMABUF_RENDERER=1 \
  GODL_CONFIG="$work/cfg" GODL_DIR="$work/dl" \
  xvfb-run -f "$work/xauth" -n "${display#:}" -s "-screen 0 1100x800x24" "$work/godownloader" >"$work/app.log" 2>&1 &
pids+=($!)

export DISPLAY="$display" XAUTHORITY="$work/xauth"
for _ in $(seq 1 40); do
  xdotool search --name goDownloader >/dev/null 2>&1 && break
  sleep 0.5
done
xdotool search --name goDownloader >/dev/null || { echo "FAIL: window never appeared"; cat "$work/app.log"; exit 1; }
sleep 3

import -window root "$work/before.png"
xdotool key ctrl+l
sleep 1
import -window root "$work/dialog.png"
if compare -metric AE -fuzz 5% "$work/before.png" "$work/dialog.png" null: 2>"$work/diff.txt"; then :; fi
changed="$(cut -d' ' -f1 "$work/diff.txt" | awk '{printf "%d", $1}')"
[ "${changed:-0}" -gt 20000 ] || { echo "FAIL: Ctrl+L did not open the Add Links dialog ($changed px changed)"; exit 1; }

xdotool type --delay 20 "http://127.0.0.1:18991/smoke.bin"
xdotool key Tab Tab Tab Tab Tab Return
for _ in $(seq 1 30); do
  grep -q '"state": "grabbed"' "$work/cfg/queue.json" 2>/dev/null && break
  sleep 0.5
done
grep -q '"name": "smoke.bin"' "$work/cfg/queue.json" || { echo "FAIL: link was not grabbed through the Wails bridge"; cat "$work/app.log" | tail -20; exit 1; }
grep -q '"online": true' "$work/cfg/queue.json" || { echo "FAIL: link not resolved online"; exit 1; }
echo "desktop smoke test passed"
