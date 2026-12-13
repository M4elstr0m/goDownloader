#!/usr/bin/env bash
# Captures the main window of an installed JDownloader2 for UI parity checks (ADR 0010).
# Runs a throwaway copy without user config, without network (user namespace) and in a virtual display.
# usage: JD_HOME=~/.jd scripts/ref-screenshots.sh <output dir>
set -euo pipefail

out="${1:?output directory required}"
jd_home="${JD_HOME:-$HOME/.jd}"
display="${REF_DISPLAY:-97}"
for tool in unshare xvfb-run xdotool import java; do
  command -v "$tool" >/dev/null || { echo "missing tool: $tool" >&2; exit 1; }
done
[ -f "$jd_home/JDownloader.jar" ] || { echo "no JDownloader.jar in $jd_home" >&2; exit 1; }

work="$(mktemp -d)"
pids=()
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  [ -f "/tmp/.X${display}-lock" ] && kill "$(cat "/tmp/.X${display}-lock")" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

mkdir -p "$out"
for item in JDownloader.jar Core.jar libs jd extensions themes translations build.json; do
  cp -r "$jd_home/$item" "$work/" 2>/dev/null || true
done

(cd "$work" && exec unshare -rn xvfb-run -n "$display" -s "-screen 0 1400x900x24" java -jar JDownloader.jar >"$work/jd.log" 2>&1) &
pids+=($!)

export DISPLAY=":$display"
for _ in $(seq 1 60); do
  xdotool search --name . >/dev/null 2>&1 && break
  sleep 1
done
sleep 20
xdotool mousemove 1253 883 click 1 || true
for _ in $(seq 1 60); do
  xdotool search --onlyvisible --name "JDownloader 2" >/dev/null 2>&1 && break
  sleep 1
done
sleep 4
import -window root "$out/downloads.png"
echo "wrote $out/downloads.png"
