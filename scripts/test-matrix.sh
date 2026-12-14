#!/usr/bin/env bash
# Runs the engine and plugin tests on Debian, Alpine (musl) and Windows (Go test binaries under wine 10)
# inside rootless podman containers. Containers are limited (memory, cpus, pids), get no display, GPU or host
# devices, and run at low priority. Never run wine or Xvfb on the host: it froze a desktop once.
# Known wine-only failures: UDP listen (torrent and reconnect tests), the wine socket layer lacks an ioctl.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="${TMPDIR:-/tmp}/godl-matrix"
limits=(--memory=4g --cpus=4 --pids-limit=2048 --network=pasta)
rm -rf "$work/src"; mkdir -p "$work/src" "$work/gomod" "$work/gocache"
(cd "$root" && git archive HEAD) | tar -x -C "$work/src"
(cd "$root" && go list ./... | grep -v 'ui_test\|/e2e\|/live\|cmd/godownloader\|/app$\|^godownloader$' | sed 's|^godownloader/|./|') > "$work/pkgs.txt"
cat > "$work/linux.sh" <<'IN'
cp -r /src /work && cd /work && go version && go test -count=1 $(cat /pkgs.txt)
IN
cat > "$work/windows.sh" <<'IN'
cp -r /src /work && cd /work
xvfb-run -a wineboot -u >/dev/null 2>&1
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 xvfb-run -a go test -count=1 -exec wine $(cat /pkgs.txt)
IN
run() { # image script
  nice -n 15 podman run --rm "${limits[@]}" -v "$work/src:/src:ro,Z" -v "$work/pkgs.txt:/pkgs.txt:ro,Z" -v "$work/$2:/run.sh:ro,Z" \
    -v "$work/gomod:/go/pkg/mod:Z" -v "$work/gocache:/root/.cache/go-build:Z" -e CGO_ENABLED=0 "$1" sh /run.sh
}
run docker.io/library/golang:1.27-bookworm linux.sh
run docker.io/library/golang:1.27-alpine linux.sh
if podman image exists localhost/godl-wine; then
  run localhost/godl-wine windows.sh || echo "windows run reported failures (see the known wine-only ones)"
else
  echo "skip windows: build localhost/godl-wine from golang:1.27-trixie plus apt wine xvfb xauth"
fi
