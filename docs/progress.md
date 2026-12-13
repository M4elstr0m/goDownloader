# Progress

Last updated: 2026-12-13 (end of first autonomous session).

## Done
- Upstream mapped from the installed binaries at `~/.jd` (`upstream-map.md`), brief stored read-only in `PROMPT.md`, ADRs 0001-0007, docs skeleton.
- `transfer/`: chunked, resumable HTTP download (`.part` plus JSON sidecar, ETag/If-Range validation, retries, SHA-256 check). Offline tests with failure injection, race clean.
- `plugin/` interface and registry, `plugins/directhttp` (redirects, Content-Disposition, size).
- `engine/`: queue, parallel scheduler, pause/resume/remove, persistence, event stream, unique file names. Tested end to end.
- `cmd/godl`: `godl get [-d dir] [-n chunks] [-j parallel] [-sha256 hex] url...`. Verified against a local server.
- `cmd/godownloader` plus `app/`: Wails v3 window with the Downloads view (add links, progress, pause, resume, remove, About with disclaimer). Theme isolated in `app/frontend/theme.css`.
- `justfile` (build, run, dev, test, lint, fmt, clean, release), `scripts/release.sh` (dry run default, `--draft`, `--publish`), `scripts/changelog.sh`, install scripts for Linux/macOS/Windows. Dry run tested, `install.sh` tested in a scratch prefix.

## Not done / skipped (details in `blocked.md`)
- B1 upstream source unavailable (no svn client). Behavior parity tests against upstream not possible yet.
- B2 approval gate of step 9.1 skipped on purpose (ADR 0002).
- B3 transitive license audit, B4 UI not clicked through.
- Windows install script untested. macOS/Windows UI builds untested (need native toolchains).
- Plugins beyond DirectHTTP, LinkGrabber, link crawler, packagizer, accounts and keychain, proxies, settings UI, captcha window, tray, log view.

## Next
1. Maintainer: review `upstream-map.md` port order, answer B1 (install `subversion`, or approve an alternative).
2. Run `just dev` and click through the UI (B4).
3. Engine: crawler and linkgrabber flow, accounts with OS keychain, per-host limits, speed limit, proxies, config store.
4. Plugins by fame (see `plugins.md`), starting with Imgur/Reddit/Dropbox/MediaFire style direct-link hosters, then YouTube (needs HLS/DASH and ffmpeg muxing).
5. In-app captcha window (ADR 0004).

## Resume here
Read `CLAUDE.md`, `blocked.md`, then item 3 above. Branch state is described in `git log`; see "Git state" below.

## Git state
All work is merged into `main` through PRs 1 to 4 (rebase merges, so history is linear). Nothing is tagged or released. The local branches `docs/initial-mapping`, `feat/engine-core`, `feat/release-tooling`, `feat/ui-shell` are stale copies from before the rebase merge and can be deleted by the maintainer.
