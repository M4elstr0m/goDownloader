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
  echo "# **goDownloader by M4elstr0m - $version**"
  echo
  echo "**Downloads at Go's speed!**"
  echo
  echo "_Unofficial, free and open source (AGPLv3) download manager written in Go, inspired by JDownloader 2. Not affiliated with AppWork or JDownloader._"
  echo
  if [[ "$version" == *-test* ]]; then
    echo "## TEST RELEASE"
    echo
    echo "This release only exists to test the in-app updater. It will be deleted within minutes. Do not use it."
  elif [ -f "docs/release-notes/$version.md" ]; then
    cat "docs/release-notes/$version.md"
  else
    echo "Unofficial download manager, not affiliated with AppWork or JDownloader."
    echo
    echo "## Changelog"
    echo
    scripts/changelog.sh
  fi
  prev="$(git describe --tags --abbrev=0 "$version^" 2>/dev/null || git describe --tags --abbrev=0 2>/dev/null || true)"
  if [ -n "$prev" ] && [ "$prev" != "$version" ] && [ -n "$repo" ]; then
    echo
    echo "##"
    echo
    echo "**Full Changelog**: https://github.com/$repo/compare/$prev...$version"
  fi
  echo
  echo "##"
  echo
  echo "Please check README.md and DISCLAIMER.md for further information."
  echo
  echo "Do not hesitate to reach me, using the links on [my profile](https://github.com/M4elstr0m/)"
} > "$dist/RELEASE_NOTES.md"

echo "artifacts in $dist"
[ "$mode" = "--dry-run" ] && { echo "dry run, nothing tagged or uploaded"; exit 0; }

command -v gh >/dev/null || { echo "gh required" >&2; exit 1; }
git diff --quiet || { echo "working tree is dirty" >&2; exit 1; }
git rev-parse "$version" >/dev/null 2>&1 || git tag -a "$version" -m "$version"
git push origin "refs/tags/$version"
title="goDownloader $version"
[[ "$version" == *-test* ]] && title="TEST RELEASE (will be deleted) goDownloader $version"
flags=(--title "$title" --notes-file "$dist/RELEASE_NOTES.md")
[ "$mode" = "--draft" ] && flags+=(--draft)
gh release create "$version" "${flags[@]}" "$dist"/*.tar.gz "$dist"/*.zip "$dist/checksums.txt" $([ "$signed" = 1 ] && echo "$dist/checksums.txt.sig")
