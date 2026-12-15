#!/bin/sh
# Installs goDownloader for the current user on any Linux (and macOS). No root needed.
#   ./install.sh               install into ~/.local (PREFIX=/some/dir to change)
#   ./install.sh --uninstall   remove what this script installed
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
prefix="${PREFIX:-$HOME/.local}"
bindir="$prefix/bin"
data="${XDG_DATA_HOME:-$HOME/.local/share}"
icondir="$data/icons/hicolor/scalable/apps"
appdir="$data/applications"
appid="io.github.m4elstr0m.godownloader"

if [ "${1:-}" = "--uninstall" ]; then
  rm -f "$bindir/godownloader" "$icondir/godownloader.svg" "$icondir/$appid.svg" "$appdir/godownloader.desktop" "$appdir/$appid.desktop" "$data/icons/hicolor/256x256/apps/$appid.png"
  command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$appdir" 2>/dev/null || true
  echo "removed goDownloader from $bindir (settings and downloads in your home folder are kept)"
  exit 0
fi

[ -f "$here/godownloader" ] || { echo "godownloader binary not found next to this script" >&2; exit 1; }
mkdir -p "$bindir"
install -m 0755 "$here/godownloader" "$bindir/godownloader"

os="$(uname -s)"
if [ "$os" = Linux ]; then
  mkdir -p "$icondir" "$appdir"
  rm -f "$appdir/godownloader.desktop" "$icondir/godownloader.svg"
  install -m 0644 "$here/godownloader.svg" "$icondir/$appid.svg"
  cat > "$appdir/$appid.desktop" <<DESK
[Desktop Entry]
Type=Application
Name=goDownloader
Comment=Downloads at Go's speed!
Exec=$bindir/godownloader
Icon=$appid
Terminal=false
Categories=Network;FileTransfer;
StartupWMClass=$appid
X-GoDownloader=1
DESK
  command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$appdir" 2>/dev/null || true
  command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q "$data/icons/hicolor" 2>/dev/null || true

  if ldd --version 2>&1 | grep -qi musl; then
    echo "warning: this system uses musl libc; the goDownloader binary needs glibc (Debian, Ubuntu, Fedora, Arch, openSUSE and similar)."
  fi
  missing=""
  have_lib() { ldconfig -p 2>/dev/null | grep -q "$1" || ls /usr/lib*/"$1"* /usr/lib/*/"$1"* /lib*/"$1"* 2>/dev/null | grep -q .; }
  have_lib libgtk-4.so || missing="$missing GTK4"
  have_lib libwebkitgtk-6.0.so || missing="$missing WebKitGTK6"
  if [ -n "$missing" ]; then
    echo "The window needs:$missing. Install them with your package manager, for example:"
    echo "  Debian/Ubuntu: sudo apt install libgtk-4-1 libwebkitgtk-6.0-4"
    echo "  Fedora:        sudo dnf install gtk4 webkitgtk6.0"
    echo "  Arch:          sudo pacman -S gtk4 webkitgtk-6.0"
    echo "  openSUSE:      sudo zypper install libgtk-4-1 libwebkitgtk-6_0-4"
    echo "  Alpine:        sudo apk add gtk4.0 webkit2gtk-6.0"
    echo "Without them 'godownloader get <url>' and 'godownloader -web 127.0.0.1:8080' still work."
  fi
fi
if [ "$os" = Darwin ]; then
  xattr -d com.apple.quarantine "$bindir/godownloader" 2>/dev/null || true
fi

case ":$PATH:" in
  *":$bindir:"*) ;;
  *) echo "note: add $bindir to your PATH, e.g. export PATH=\"$bindir:\$PATH\" in your shell profile" ;;
esac
echo "installed godownloader to $bindir"
