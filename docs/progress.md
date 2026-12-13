# Progress

Last updated: 2026-12-13, end of the second autonomous session (about one hour of work).

## Session summary (end of session 2, 2026-12-13)
- Done: everything under "Done" below. Roughly 100 commits-worth of work in ~1 hour: UI rebuilt to match the original, grabber flow, 7 plugins, captcha, accounts, hardening, 100+ automated tests including a headless browser suite and a desktop smoke test.
- Skipped on purpose: Imgur and other plugins that need keys (B8), encrypted HLS, reCAPTCHA, tray, My.JDownloader, updater, ad banner and Contribute tab.
- Needed from the maintainer: review of ADRs 0008 to 0012; decision on B7 (GoFile via official API with a user token?); a macOS and a Windows machine or runner for UI builds (B6); say which plugins matter most next; supply the theme file when ready (`app/frontend/theme.css` or a file in `<config>/themes/`).

## Session 5 additions
- Proxies, reCAPTCHA/hCaptcha window, tray and notifications, Windows UI package, upstream pattern comparison, archive extraction (zip, tar, rar, 7z), plugins: Mega, Dailymotion, Vimeo, SoundCloud, XFileSharing (484 domains), YetiShare (66), paste sites, Imgur albums. Sites that need a login or web-client token scraping are in `blocked.md` B7 and B9.

- Reconnect: UPnP IGD (SSDP discovery, SOAP ForceTermination) and custom command, IP change detection, automatic reconnect when a plugin reports an IP block (`plugin.ErrIPBlocked`), tested against a fake router.

## Session 4 summary (autonomous hour, 2026-12-13)
- Brief reread and compliance gaps closed: NOTICE.md credits the original authors (also in About), license rows for new dependencies, ADR 0015 for features requested after the brief.
- Dark default theme, built-in Classic Light, user CSS themes with editor, import from file, custom CSS, validation and CSP (`docs/themes.md`).
- Plugins added: FTP (resume with REST), generic web page media crawler (og:video, JSON-LD, video/audio/source tags, script URLs; recursion through the matching plugin). GoFile implemented but REJECTED by the live service (blocked.md B7, needs the maintainer's decision).
- Real-site tests (`just test-live`): HTTP, archive.org, HLS, FTP, a web page with an HTML5 video, and UI-driven stop/start all pass against real servers with legal files; resume proven over HTTP Range and FTP REST. `just test-e2e` kills the real app with SIGKILL mid-download and resumes after restart.
- Hardening: stall timeouts, HTTP client timeouts, duplicate links ignored, bounded grab concurrency, corrupt queue or accounts file no longer blocks startup, permanent file errors not retried, Ed25519 signed updates (`tools/sign`), fuzz targets that found and fixed 3 bugs, hostile-name rendering test.
- Not done: porting every upstream plugin (about 1,800 classes; see below), reCAPTCHA, tray, notifications, proxies, macOS and Windows UI builds, automated comparison against upstream behavior (only read from source). Live tests for Pixeldrain, Dropbox, MediaFire and Google Drive were not possible without accounts or a sample file I can vouch for.

## Done (session 3 additions)
- Resume verified end to end: stop mid-download, restart a fresh engine from the saved queue, transfer continues at a non-zero offset, hash matches (`engine` test, 1 and 4 connections).
- GoFile plugin (upstream flow). Self-updater from GitHub releases (ADR 0014) with Help, Find Updates dialog. Attribution trailers re-enabled (ADR 0013).

## Done
- Docs, ADRs 0001-0011, frozen brief, upstream map with measured line counts. Upstream source checked out in `upstream/trunk`, reference screenshots in `upstream/refs` (both gitignored).
- Engine (`engine`, `transfer`): autostart policy, skip/rename/overwrite for existing files, link filter rules, Packagizer rules (package name and folder by regex), delete from list and disk, chunked resumable HTTP, rate limiter (speed limit, "pause" = 10 KiB/s like upstream), packages, LinkGrabber stage (grab, offline entries, commit), start/stop/pause, per-host limit, settings with revisions and persistence, retries with backoff for temporary errors, queue persistence, event stream, link extraction from text.
- Plugins: DirectHTTP (+ directory index crawler, basic auth, HTML rejection), Pixeldrain, Dropbox, archive.org, MediaFire, Google Drive (files). See `plugins.md`.
- Captcha broker and in-app dialog (image and text challenges), accounts in the OS keychain with Account Manager page, basic auth from stored accounts.
- UI (Wails window and `-web` mode share `app/frontend`): menu bar, toolbar, tabs, Downloads and LinkGrabber tables with packages, selection (ctrl, shift, Ctrl+A), Delete key, sorting, search, filters, context menus, overview panels, Add New Links dialog, Settings tab (General, Account Manager, Linkgrabber Filter, Packagizer, User Interface), runtime themes from `<config>/themes/*.css` (variables only, see `app/frontend/theme.css`), activity log dialog, About with disclaimer, captcha dialog. Theme only in `theme.css`.
- Tests: see `testing.md`. All pass with `go test -race ./...`, plus `scripts/smoke-desktop.sh`.
- Release tooling: `just release <tag>` dry run default, `--draft`, `--publish`; Linux package includes the UI; installers for Linux/macOS/Windows.

## Known gaps (deliberate, see ADR 0010)
- Clipboard observer works through `navigator.clipboard` (tested with a stubbed clipboard); it is unverified in the Wails window, where WebKitGTK may require a permission or secure context. A native clipboard read through Wails is the fallback to try.
- Controls without backend are rendered disabled with a tooltip: auto reconnect, premium toggle, update check, Load Linkcontainer, Backup, Restart, Exit, Extract Files, online help, and the Settings categories other than General and Account Manager.
- Browse buttons exist only in the Wails window (native folder dialog); web mode hides them. The native dialog itself is not automated (blocked.md B5).
- Web mode is loopback-only with host, origin and content-type guards (ADR 0012).
- Not implemented: Contribute tab and ad banner (omitted on purpose), My.JDownloader, tray icon, notifications, log view, packagizer, advanced filters and packagizer conditions (only regex rules exist), proxies, extraction, reconnect, scripter, HLS/DASH, ffmpeg muxing.
- reCAPTCHA/hCaptcha challenge types (image and text work).
- Plugins still to port, by fame (no honest way to do all ~1,800 upstream classes; many are variants of a few site engines, XFileSharing first): YouTube, Mega, Imgur, Reddit, Twitter/X, Vimeo, Twitch, SoundCloud, TikTok, Instagram, Facebook, GoFile, 1fichier, Rapidgator, Turbobit, Nitroflare, Katfile, WeTransfer, OneDrive, Box, FTP.
- Windows and macOS: only the CLI is packaged, UI builds untested. Windows install script untested.
- Upstream comparison tests: behavior was read from source (`upstream/trunk`), no automated diff against the Java app yet.

## Next
1. Maintainer: review `upstream-map.md` port order and ADRs 0008 to 0011.
2. Engine: packagizer and link filters, proxies, log view, tray, autostart on launch, folder picker.
3. More plugins by fame (list above). Each one: read `upstream/trunk/src/jd/plugins/hoster/<Name>.java`, port the URL patterns and API flow, offline `httptest` test, row in `plugins.md`.
4. reCAPTCHA in the captcha window (embedded page), then YouTube with HLS/DASH and ffmpeg.

## Resume here
Read `CLAUDE.md`, `blocked.md`, then item 2 or 3 above. Everything is merged to `main` except what `git status` and `gh pr list` show. Before UI work run `just test-ui` to see that the harness works on this machine (needs chromium).

## Git state
Work is done on feature branches and merged by PR (rebase merge keeps Conventional Commit history). Old local branches from session 1 are stale and can be deleted.
