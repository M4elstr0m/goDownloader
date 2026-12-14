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
  bin=godownloader; flags="-s -w"
  if [ "$os" = windows ]; then bin=godownloader.exe; flags="-s -w -H windowsgui"; fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -tags purego \
    -ldflags "$flags -X main.version=$version -X godownloader/updater.Repo=$repo -X godownloader/updater.PublicKey=$pubkey" -o "$stage/$bin" ./cmd/godownloader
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
  echo "Unofficial, not affiliated with AppWork or JDownloader. One program, \`godownloader\`: the window, \`godownloader get <url>\` on the command line and \`godownloader -web <addr>\` for the browser UI. Linux needs GTK 4 and WebKitGTK 6 installed, Windows needs the WebView2 runtime (included in Windows 11), macOS needs nothing extra."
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
