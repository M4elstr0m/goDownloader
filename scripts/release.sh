#!/usr/bin/env bash
# usage: scripts/release.sh <version> [--dry-run|--draft|--publish]
# Default is --dry-run: builds and packages into dist/, touches nothing remote.
# --draft creates a draft GitHub release. --publish is only for an explicit user go-ahead.
set -euo pipefail

version="${1:?version required, e.g. v0.1.0}"
mode="${2:---dry-run}"
case "$mode" in --dry-run|--draft|--publish) ;; *) echo "unknown mode $mode" >&2; exit 2 ;; esac
[[ "$version" == v* ]] || { echo "version must start with v" >&2; exit 2; }

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
repo="$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null || true)"
pubkey=""
if [ -n "${GODL_SIGNING_KEY:-}" ]; then
  pubkey="$(go run ./tools/sign pub "$GODL_SIGNING_KEY")"
fi
dist="dist/$version"
rm -rf "$dist"
mkdir -p "$dist"

targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64)

for t in "${targets[@]}"; do
  os="${t%/*}"; arch="${t#*/}"
  name="godownloader_${version}_${os}_${arch}"
  stage="$dist/stage/$name"
  mkdir -p "$stage"
  bin=godl; [ "$os" = windows ] && bin=godl.exe
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version -X godownloader/updater.Repo=$repo -X godownloader/updater.PublicKey=$pubkey" -o "$stage/$bin" ./cmd/godl
  if [ "$os" = linux ] && [ "$arch" = "$(go env GOHOSTARCH)" ] && [ "$(go env GOHOSTOS)" = linux ]; then
    if CGO_ENABLED=1 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$version -X godownloader/updater.Repo=$repo -X godownloader/updater.PublicKey=$pubkey" -o "$stage/godownloader" ./cmd/godownloader 2>/dev/null; then
      echo "  with desktop UI ($name)"
    else
      echo "  desktop UI not built for $name (needs GTK and WebKitGTK dev packages)"
    fi
  fi
  if [ "$os" = windows ]; then
    if CGO_ENABLED=0 GOOS=windows GOARCH="$arch" go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version -X godownloader/updater.Repo=$repo -X godownloader/updater.PublicKey=$pubkey" -o "$stage/godownloader.exe" ./cmd/godownloader 2>/dev/null; then
      echo "  with desktop UI ($name)"
    else
      echo "  desktop UI not built for $name"
    fi
  fi
  if [ "$os" = darwin ] && [ "$(go env GOHOSTOS)" = darwin ] && [ "$arch" = "$(go env GOHOSTARCH)" ]; then
    if CGO_ENABLED=1 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$version -X godownloader/updater.Repo=$repo -X godownloader/updater.PublicKey=$pubkey" -o "$stage/godownloader" ./cmd/godownloader 2>/dev/null; then
      echo "  with desktop UI ($name)"
    fi
  fi
  cp README.md DISCLAIMER.md LICENSE "$stage/"
  cp assets/godownloader.svg "$stage/"
  if [ "$os" = windows ]; then
    cp scripts/install/install.ps1 "$stage/"
    (cd "$dist/stage" && zip -qr "../$name.zip" "$name")
  else
    cp scripts/install/install.sh "$stage/"
    chmod +x "$stage/install.sh"
    tar -C "$dist/stage" -czf "$dist/$name.tar.gz" "$name"
  fi
  echo "built $name"
done
rm -rf "$dist/stage"

(cd "$dist" && sha256sum -- *.tar.gz *.zip > checksums.txt)
signed=0
if [ -n "${GODL_SIGNING_KEY:-}" ]; then
  go run ./tools/sign sign "$GODL_SIGNING_KEY" "$dist/checksums.txt"
  signed=1
else
  echo "warning: GODL_SIGNING_KEY not set, this release is unsigned, updates rely on HTTPS to GitHub and the checksums file"
fi

{
  echo "# goDownloader $version"
  echo
  echo "Unofficial, not affiliated with AppWork or JDownloader. The Linux amd64 package includes the desktop UI; other platforms ship the command line tool until native UI builds are set up."
  echo
  echo "## Highlights"
  echo
  echo "<!-- fill in before publishing -->"
  echo
  echo "## Changes"
  echo
  scripts/changelog.sh
  echo "## Install"
  echo
  echo "Unpack the archive for your platform and run \`install.sh\` (Linux, macOS) or \`install.ps1\` (Windows). Verify downloads against \`checksums.txt\`."
  echo
  echo "## Disclaimer"
  echo
  cat DISCLAIMER.md
} > "$dist/RELEASE_NOTES.md"

echo "artifacts in $dist"
[ "$mode" = "--dry-run" ] && { echo "dry run, nothing tagged or uploaded"; exit 0; }

command -v gh >/dev/null || { echo "gh required" >&2; exit 1; }
git diff --quiet || { echo "working tree is dirty" >&2; exit 1; }
git rev-parse "$version" >/dev/null 2>&1 || git tag -a "$version" -m "$version"
flags=(--title "goDownloader $version" --notes-file "$dist/RELEASE_NOTES.md")
[ "$mode" = "--draft" ] && flags+=(--draft)
gh release create "$version" "${flags[@]}" "$dist"/*.tar.gz "$dist"/*.zip "$dist/checksums.txt" $([ "$signed" = 1 ] && echo "$dist/checksums.txt.sig")
