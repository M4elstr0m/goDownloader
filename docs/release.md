# Release

```
just release v0.1.0              # dry run (default): builds into dist/v0.1.0, nothing tagged or uploaded
just release v0.1.0 --draft      # tags locally, creates a DRAFT GitHub release with assets
just release v0.1.0 --publish    # public release; only run with the maintainer's explicit go-ahead
```

`scripts/release.sh` cross-compiles `godl` (pure Go, `CGO_ENABLED=0`) for linux, darwin, windows on amd64 and arm64, packages `.tar.gz` (unix) or `.zip` (windows) with README, DISCLAIMER, LICENSE, icon and an install script, writes `checksums.txt` (sha256), and `RELEASE_NOTES.md` (header, highlights placeholder to fill by hand, changes grouped by Conventional Commit type via `scripts/changelog.sh` since the last tag, install notes, disclaimer). It refuses to tag with a dirty tree. The tag push is left to `gh release create`, which needs commits already pushed.

Install scripts: `install.sh` (Linux and macOS: binary into `~/.local/bin`, Linux desktop entry and icon, PATH hint, honors `PREFIX` and `XDG_DATA_HOME`), `install.ps1` (Windows: `%LOCALAPPDATA%\goDownloader`, user PATH, Start menu shortcut). The desktop entry currently launches the CLI in a terminal; it switches to the Wails app when the UI ships. The Windows script has not been run on Windows yet.

GUI builds with Wails need native toolchains per OS, so they will need a per-OS build step added here once the UI exists.
