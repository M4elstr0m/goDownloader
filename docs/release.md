# Release

```
just release v0.1.0              # dry run (default): builds into dist/v0.1.0, nothing tagged or uploaded
just release v0.1.0 --draft      # tags locally, creates a DRAFT GitHub release with assets
just release v0.1.0 --publish    # public release; only run with the maintainer's explicit go-ahead
```

The GitHub release description is `RELEASE_NOTES.md`, written in the format of the maintainer's other repositories: a title line, a short description, a curated list under "New features" taken from `docs/release-notes/<tag>.md` (without that file the commit subjects are listed instead), a "Full Changelog" compare link, and the closing lines. The title is `goDownloader <tag>`.

`scripts/release.sh` cross-compiles `godownloader` (`CGO_ENABLED=0 -tags purego`, one program: window, `get`, `-web`) for linux, darwin, windows on amd64 and arm64, packages `.tar.gz` (unix) or `.zip` (windows) with README, DISCLAIMER, LICENSE, icon and an install script, writes `checksums.txt` (sha256), and `RELEASE_NOTES.md` (header, highlights placeholder to fill by hand, changes grouped by Conventional Commit type via `scripts/changelog.sh` since the last tag, install notes, disclaimer). It refuses to tag with a dirty tree. The tag push is left to `gh release create`, which needs commits already pushed.

Install scripts: `install.sh` (Linux and macOS: binary into `~/.local/bin`, Linux desktop entry and icon, PATH hint, honors `PREFIX` and `XDG_DATA_HOME`), `install.ps1` (Windows: `%LOCALAPPDATA%\goDownloader`, user PATH, Start menu shortcut). The desktop entry currently launches the CLI in a terminal; it switches to the Wails app when the UI ships. The Windows script has not been run on Windows yet.

Every package holds the same single program, so every OS gets the window. Requirements on the user side: Linux needs glibc, GTK 4 and WebKitGTK 6 (`install.sh` checks for them and prints the package names for Debian/Ubuntu, Fedora, Arch and openSUSE; musl systems such as Alpine are not supported); Windows needs the WebView2 runtime (part of Windows 11, `godownloader.exe` is built with `-H windowsgui` and attaches to the parent console for `get` and `version`); macOS needs nothing extra. `install.sh` is plain POSIX sh, installs into `~/.local` (or `PREFIX`) without root and has `--uninstall`. macOS and Windows packages are cross-built on Linux and have never been run on those systems; the unsigned binaries trigger SmartScreen and Gatekeeper warnings.

## Self-update
`Help, Find Updates` (and the toolbar button) asks GitHub for the latest release, and if it is newer offers to install it (ADR 0014). It needs: a semver tag (`vX.Y.Z`), a package per platform named as produced by the script, and `checksums.txt` in the same release. The script injects the repository into the binaries; builds made with plain `just build` are development builds and cannot update. Draft releases are invisible to the updater until published.

### Signing (optional)
Updates are fetched over HTTPS from the project's own GitHub releases and checked against `checksums.txt` of the same release. That is enough when the repository is the only source. Signing adds a second check that survives a compromised GitHub account or release, at the price of having to keep a private key.
```
go run ./tools/sign keygen ~/godl-signing.key
GODL_SIGNING_KEY=~/godl-signing.key just release v0.1.0 --draft
```
With a key, the script embeds the public key (`-X godownloader/updater.PublicKey`), signs `checksums.txt` with Ed25519 and uploads `checksums.txt.sig`; such builds refuse updates without a valid signature. Without a key, builds accept releases from the repository on checksums alone. Losing a private key that was once used means existing installs cannot be updated by a new release.

## Desktop integration (Linux)
The window application id is `io.github.m4elstr0m.godownloader`. Wayland shells (KDE Plasma, GNOME) take the window icon from a desktop file with that exact name, so `install.sh` writes `~/.local/share/applications/io.github.m4elstr0m.godownloader.desktop` and the icon, and the program does the same on start when the file is missing or was written by goDownloader (a desktop file you wrote yourself, without the `X-GoDownloader=1` line, is never replaced). Set `GODL_NO_DESKTOP_ENTRY=1` to turn that off. `install.sh --uninstall` removes both.

## Console noise
The window process filters known harmless lines from stderr (GTK accessibility bus, `Gtk-WARNING`, `libEGL warning`, the Wails asset request log). Errors and panics pass through. `GODL_VERBOSE=1` shows everything.

When the program writes a new icon or desktop file it also touches the icon folders and runs `kbuildsycoca6`, `kbuildsycoca5` and `update-desktop-database` when they exist, because Plasma and GTK keep their own caches and otherwise show the old taskbar icon until the next login.

## Updating from the window
Help, Find Updates (or the popup) downloads and verifies the release and replaces the program files. When that works the dialog keeps one button, Restart app, which starts the new program a second after this one has closed (`Service.Restart`, desktop window only; in `-web` mode the dialog asks for a manual restart) and a green toast says so; a failure shows a red toast and keeps Update now and Later. Toasts are shown inside the open dialog so they are never hidden behind it.

The scalable `.svg` that an older `install.sh` put in `hicolor/scalable/apps` is preferred by Plasma over the PNG the program writes, so the program also replaces that file when it differs from the logo it carries (`godownloader.IconSVG`).

Besides the cache tools, the program sends the two D-Bus signals KDE programs listen to for icon changes (`KIconLoader.iconChanged` and `KGlobalSettings.notifyChange` with the icon type), so the panel and the start menu reload an icon that changed.

## Icon sizes and the window title
The logo is stored pre-scaled (`assets/icons/16.png` to `256.png`, embedded as `godownloader.IconSizes`); the program writes every size to `hicolor/<size>x<size>/apps` so a desktop picks the nearest one instead of scaling a 256 pixel picture down. The picture is a square crop of the full logo around the face (`docs` keep no full body copy; the original is the maintainer's artwork). Wails does not set a window title on frameless GTK windows, so on Wayland shells the taskbar showed the application id; `setWindowTitles` sets "goDownloader" on every GTK toplevel when the window is shown.
