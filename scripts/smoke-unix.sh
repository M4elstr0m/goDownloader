#!/bin/sh
# Smoke test for a goDownloader package on macOS or Linux (plain sh). No window needed for the first three steps.
#   sh smoke-unix.sh path/to/godownloader_v0.1.0_darwin_arm64.tar.gz
# The last step opens the window for 10 seconds and checks that it stays up (macOS: also saves a screenshot).
set -u
pkg="${1:?package .tar.gz required}"
work="$(mktemp -d)"; trap 'kill $srv $app 2>/dev/null; rm -rf "$work"' EXIT
tar -xzf "$pkg" -C "$work"
exe="$(find "$work" -name godownloader -type f | head -1)"; chmod +x "$exe"
fail=0; step() { if [ "$2" = 0 ]; then echo "PASS $1"; else echo "FAIL $1"; fail=$((fail+1)); fi; }
export GODL_CONFIG="$work/cfg" GODL_DIR="$work/dl"
[ "$(uname -s)" = Darwin ] && xattr -dr com.apple.quarantine "$exe" 2>/dev/null

"$exe" version | grep -q '^godownloader '; step "version" $?

mkdir "$work/srv"; head -c 2000000 /dev/urandom > "$work/srv/f.bin"
(cd "$work/srv" && exec python3 -m http.server 18994 --bind 127.0.0.1 >/dev/null 2>&1) & srv=$!
sleep 1
"$exe" get -d "$work/out" http://127.0.0.1:18994/f.bin >/dev/null 2>&1; cmp -s "$work/srv/f.bin" "$work/out/f.bin"; step "command line download is identical" $?

GODL_WEB_TOKEN=smoketoken "$exe" -web 127.0.0.1:18995 >/dev/null 2>&1 & app=$!
sleep 3
curl -fs "http://127.0.0.1:18995/?token=smoketoken" | grep -q goDownloader; step "web UI answers with the token" $?
kill $app 2>/dev/null; wait $app 2>/dev/null

if [ -n "${DISPLAY:-}${SMOKE_WINDOW:-}" ] || [ "$(uname -s)" = Darwin ]; then
  "$exe" >/dev/null 2>&1 & app=$!
  sleep 10
  kill -0 $app 2>/dev/null; step "window stays up for 10 seconds" $?
  [ "$(uname -s)" = Darwin ] && screencapture -x "$(pwd)/godownloader-window.png" && echo "     screenshot: $(pwd)/godownloader-window.png"
fi
[ $fail = 0 ] && echo "ALL PASSED" || { echo "$fail step(s) failed"; exit 1; }
