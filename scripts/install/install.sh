#!/usr/bin/env bash
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
prefix="${PREFIX:-$HOME/.local}"
bindir="$prefix/bin"
mkdir -p "$bindir"
install -m 0755 "$here/godl" "$bindir/godl"
has_ui=0
if [ -f "$here/godownloader" ]; then
  install -m 0755 "$here/godownloader" "$bindir/godownloader"
  has_ui=1
fi

if [ "$(uname -s)" = Linux ]; then
  icondir="${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/scalable/apps"
  appdir="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
  mkdir -p "$icondir" "$appdir"
  install -m 0644 "$here/godownloader.svg" "$icondir/godownloader.svg"
  cat > "$appdir/godownloader.desktop" <<DESK
[Desktop Entry]
Type=Application
Name=goDownloader
Comment=Download manager
Exec=$([ "$has_ui" = 1 ] && echo "$bindir/godownloader" || echo "$bindir/godl")
Icon=godownloader
Terminal=$([ "$has_ui" = 1 ] && echo false || echo true)
Categories=Network;FileTransfer;
StartupWMClass=godownloader
DESK
  command -v update-desktop-database >/dev/null && update-desktop-database "$appdir" || true
  command -v gtk-update-icon-cache >/dev/null && gtk-update-icon-cache -q "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor" 2>/dev/null || true
fi

case ":$PATH:" in
  *":$bindir:"*) ;;
  *) echo "note: add $bindir to your PATH, e.g. export PATH=\"$bindir:\$PATH\" in your shell profile" ;;
esac
echo "installed godl to $bindir"
