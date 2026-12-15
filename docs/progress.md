# Progress

## After v0.1.0 (2026-12-15), prepared for v0.1.1, not released
State: v0.1.0 is published; everything below is merged to `main` but no release was made (`docs/release-notes/v0.1.1.md` is the draft, `just release v0.1.1` needs the maintainer's go-ahead).
- Glass is a light, see-through theme (the GTK window is made transparent, verified in the real WebKit window under a compositor), every theme was modernised, Inter and the themed fonts are bundled (`app/frontend/fonts`).
- Column headers can be resized (double click a divider to reset), YouTube playlists with a Media format menu (audio only, video only, merged with ffmpeg).
- Password encryption with the age format (`vault`, menu, `godownloader encrypt` and `decrypt`), cookies per host and a clear message for browser checks.
- Performance work measured with `go test ./engine -bench 5000` (see `docs/architecture.md`): background queue saving, id index, row patching in the tables, throttled progress repaints.
- **Browser impersonation** (ADR 0019): `browser` package with utls Chrome TLS fingerprint spoofing (active for all HTTPS) and a chromedp headless-render fallback for 403/503 blocked pages; web plugin now sends Chrome navigation headers (`Sec-Fetch-*`, etc.). Unlocks sites that block by JA3 fingerprint or missing headers; falls back to real Chrome for JS-rendered pages when Chromium is installed.
- Next: see `docs/roadmap.md` (requested ideas) and `docs/gap-analysis.md`.

## Before v0.1.0 (2026-12-14)
First hands-on feedback fixed: Pinterest media size from a HEAD request, header text colours in themes (found with the new all-theme contrast test and real WebKitGTK screenshots), opaque Glass base, Priority submenu and state-aware context menus, removal cleans every trace, stderr noise filter, desktop entry and application id for the Wayland icon.

## Session 6 (2026-12-13, autonomous two hours)
- Plugins: recipe engine (`plugins/recipe`, ADR 0016, format in `docs/recipes.md`) with 165 recipes, 1fichier, Mega folders, debrid services (Real-Debrid, AllDebrid, Premiumize); media.ccc.de, PeerTube (2,029 instances), Wallhaven and Streamable verified against the live sites. Coverage 598 of 1,796 classes.
- Application: Click'n'Load (off by default), `.crawljob` folder watch, clipboard monitor, scheduler, link menu (open, priority, enable, rename, password, copy URLs, move to package, download folder), close after downloads, keep awake, all with automated tests.
- DLC containers and system shutdown actions recorded in `excluded.md`.
- Full comparison with the original: `docs/gap-analysis.md`. Resume there.


Last updated: 2026-12-13, end of the second autonomous session (about one hour of work).

## Session summary (end of session 2, 2026-12-13)
- Done: everything under "Done" below. Roughly 100 commits-worth of work in ~1 hour: UI rebuilt to match the original, grabber flow, 7 plugins, captcha, accounts, hardening, 100+ automated tests including a headless browser suite and a desktop smoke test.
- Skipped on purpose: Imgur and other plugins that need keys (B8), encrypted HLS, reCAPTCHA, tray, My.JDownloader, updater, ad banner and Contribute tab.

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

## Plugin coverage (measured, see `docs/plugin-coverage.md`)
Of 1,796 upstream plugin classes 598 are covered (see `docs/plugin-coverage.md` and `docs/gap-analysis.md`): XFileSharing, YetiShare, Kernel Video Sharing, Usenet, debrid services, recipes and about 25 individual hosters. Regenerate the list with `python3 scripts/plugin-coverage.py`.

## Known gaps (only things that cannot be done from here)
- macOS UI binary: needs a Mac (CGO and Xcode). The Windows UI is cross-built, Linux builds natively.
- GoFile (client identity check), Twitter/X, Twitch, TikTok, SoundCloud and Reddit live use: blocked.md B7 and B9. SoundCloud, Mega, XFileSharing, YetiShare, paste sites and Bandcamp are only verified against fake sites.
- Mega MAC integrity check (cannot be verified without a real file). Mega folders are implemented and tested against a fake API only.
- reCAPTCHA keys bound to a site's domain only work where the vendor allows our origin.
- Instagram and Facebook need a login.
- Contribute tab and ad banner are omitted on purpose.

- Round 2 UX: animations in every theme (disabled by `prefers-reduced-motion`), Netwatch and Arasaka redesigned (distinct shapes, fonts, motion) and checked for WCAG AA contrast by `TestBuiltInThemesMeetWCAGContrast`, sort arrows as icons, size units setting (bytes or octets), tray left click toggles the window and a tray speed limit window, Network graph panel (`graph.js`), translations (`docs/i18n.md`).
- Network tab shows system bandwidth (ours, other apps, free). Privacy page: interface binding with VPN guard, DoH, proxy and user agent rules, reconnect presets (`privacy.md`).
- Metalink plugin, generic checksums (`Link.Hash`), RSS and Atom feed watcher (Settings, Feeds).
- Automation page (hooks with strict rules, webhook, Discord, ntfy and Telegram notifications), remote access with token and REST API, phone layout (`automation.md`, `remote.md`).
- Network tab: 30 day history of downloaded data per day and host (`history.json`), periodic recheck of offline and failed links (General settings).
- Media streams: choose video, audio, thumbnails, subtitles (`plugin/media.go`, Vimeo, optional yt-dlp plugin), `media.md`.
- Hosters: Rapidgator and Nitroflare API plugins, upload.ee recipe (`plugins.md`).
- Torrent plugin (magnet and .torrent) with VPN interface binding tested against a local seeder.
- Keep2Share free download (picture captcha + wait), filebin and directupload recipes, `blocked.md` rewritten.
- YouTube natively (`plugins/youtube`, port of the original helper, player script in goja), Cloudflare Turnstile in the captcha window (`captcha.md`), liveness check of the uncovered hosters (`hoster-status.md`), recipes for sendvid, ti1ca, dropmefiles, filebig, dosya.tc and Yandex Disk.
- New version popup (Upgrade or Later, back at the next start) and 6-hourly update check; license changed to AGPLv3 (ADR 0018).
- Dependencies upgraded to latest (Wails 3.1.0, all modules); no npm packages exist, the frontend is plain JS.
- Security pass (see `security.md`): web mode access token, API deny list, cross-site and header checks, UPnP address limits, updater host and key rules, program files not opened, dependency CVEs fixed, two data races fixed.

## Next
1. Engine: packagizer and link filters, proxies, log view, tray, autostart on launch, folder picker.
2. More plugins by fame (list above). Each one: read `upstream/trunk/src/jd/plugins/hoster/<Name>.java`, port the URL patterns and API flow, offline `httptest` test, row in `plugins.md`.
3. Browser window captcha (Turnstile, reCAPTCHA, hCaptcha on the real page), YouTube playlists and DASH muxing with ffmpeg.

## Resume here
Read `CLAUDE.md`, `blocked.md`, then item 1 or 2 above. Everything is merged to `main` except what `git status` and `gh pr list` show. Before UI work run `just test-ui` to see that the harness works on this machine (needs chromium).

## Git state
Work is done on feature branches and merged by PR (rebase merge keeps Conventional Commit history). Old local branches from session 1 are stale and can be deleted.
