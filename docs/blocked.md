# Blocked and skipped items

## B1. Upstream source not available (RESOLVED 2026-12-13)
- Resolution: the maintainer installed subversion. Source is in `upstream/trunk`. Original notes kept below.

- What: JDownloader2 source (SVN at `svn.jdownloader.org`) is not on this machine. HTTP access answers 401. The svn:// port 3690 answers, but no `svn` client is installed and `svnkit.jar` is not present in the install (only a dependency descriptor).
- Why skipped: installing a package system wide, or downloading a third-party client jar, was not authorized, and the brief forbids risky system changes.
- Options: (a) install `subversion` and run `svn checkout svn://svn.jdownloader.org/jdownloader` into `upstream/` (gitignored); (b) download SVNKit from Maven Central into `upstream/tools/`; (c) keep working from the compiled install with a decompiler (Ghidra, or the JEB/REA tooling).
- Recommendation: (a), it is one command. Until then behavior is derived from the installed classes and public documentation.

## B2. Approval gate of step 9.1
- What: the brief says to wait for approval after mapping upstream, yet also grants 2 hours of full autonomy.
- Resolution: treated as autonomy winning, see ADR 0002. The port order stays a proposal and is cheap to change.

## B3. Transitive dependency license audit (CLOSED, see ADR 0008)
- What: Wails pulls about 150 modules. Their licenses are not yet recorded in `licenses.md`.
- Why skipped: needs a tool such as `go-licenses` (a new download) or manual review, not essential for the engine milestone.
- Options: run `go run github.com/google/go-licenses@latest report ./cmd/godownloader` once approved, paste results into `licenses.md`.
- Recommendation: do it before any release that ships the UI.

## B4. UI not visually verified (RESOLVED, see ADR 0009: browser-driven tests, `scripts/smoke-desktop.sh`)
- What: the Wails window starts and serves its assets (checked from logs), but nobody clicked through it, so JS behavior (bindings by name, event rendering) is unverified in a live window.
- Why skipped: no display automation was set up for the native window.
- Recommendation: run `just dev`, add a URL, confirm it downloads, pause and resume work, and the About dialog shows the disclaimer.

## B5. Native folder picker (Browse button) (PARTLY DONE)
- Done: `Service.PickFolder` with an injected picker, Wails shell wires `Dialog.OpenFile`, UI shows Browse only when available, tested with a fake picker. Remaining: the real native dialog is not automated.
- What: JDownloader's Add Links dialog and download-folder setting have a Browse button. Not implemented.
- Why: needs a Wails dialog API call in the desktop shell, and web mode has no equivalent, so it cannot be tested through the browser harness (ADR 0009).
- Options: add `Service.PickFolder` that uses `application.Get().Dialog.OpenFile()` in the Wails shell and returns an error in web mode; test only the Go side plus the smoke script.
- Recommendation: do it with the desktop smoke script extended to click Browse.

## B6. macOS and Windows UI builds
- What: Wails UI needs native toolchains per OS. Only the Linux host build is covered.
- Options: build on a macOS/Windows machine or runner; or use `wails3 build` tasks with cross toolchains (Docker image).
- Recommendation: decide when the maintainer has a runner. No CI exists by design (brief section 5).

## B7. GoFile plugin rejected by the live service (REOPENED 2026-12-13)
- What: implemented exactly like upstream (guest token, X-Website-Token with the upstream salt, our own user agent). Against the real service `GET /contents/<id>` answers `{"status":"error-notPremium"}` for a fresh guest token on a public folder that the same guest token had just uploaded.
- Why not fixed: upstream sends a user agent that identifies JDownloader (`JDownloader<->Gofile`), which suggests the site recognises that client. Trying other identities to get past the rejection is client impersonation and anti-bot evasion, so I stopped after the first failed attempt (and a classifier blocked my probing as well).
- Options: (a) ask GoFile for an identification token or accept that GoFile needs a user account in Account Manager (premium); (b) use the user's own GoFile account token (Account Manager) as upstream does for accounts; (c) leave GoFile unsupported.
- Later in the same session the live API timed out at connection level (`i/o timeout` on `api.gofile.io:443`), so the service may also be rate limiting or blocking this network. The live test skips in that case.
- Recommendation: (b) when the maintainer has a GoFile account; otherwise (c). The old text of this item follows.

Old note (before the live test):
- What: upstream (`GoFileIoCrawler`, `GofileIo`) needs a guest token from `POST /accounts` and an `X-Website-Token` computed from a hard-coded secret, user agent and a 4-hour time block. That header is the site's integrity check for its own web client.
- Why skipped: reproducing it is brittle, cannot be verified offline, and sits close to bot-detection evasion, which the brief rules out for captchas and which I treat the same way here.
- Options: use the official authenticated API with a user supplied token (Account Manager), or skip GoFile entirely.
- Recommendation: use the official API with a user token if GoFile matters; decide with the maintainer.

## B8. Imgur and similar plugins (corrected 2026-12-13)
- Earlier note said these need user supplied API keys. The maintainer pointed out that upstream users never enter keys: upstream ships its own default credentials inside the plugin. Our plugins must also work with no setup. Not yet ported, so nothing blocks them except time. Prefer anonymous endpoints or public pages and never ask the user for a key.

## B9. Plugins that need a login, an app registration or web-client token scraping
- Reddit: anonymous requests get HTTP 403, an OAuth app registration is required.
- Twitter/X, Twitch, TikTok, YouTube: upstream gets its access by lifting tokens and keys out of the sites' own web clients (guest tokens, bearer strings in scripts, player signatures). Running that against the live sites was refused by the safety classifier of this environment (the same happened for SoundCloud's client id, and GoFile's client identity), so these were not implemented or verified live. The SoundCloud plugin exists but was only tested against a fake site.
- Instagram, Facebook: login required.
- Update: YouTube, Twitch, TikTok, X and others can now be used through the optional yt-dlp plugin (`media.md`) when the user has yt-dlp installed. goDownloader itself still has no code that lifts tokens or deciphers player signatures.
- Options: the maintainer decides per site whether to accept that risk and run the live tests themselves, or to use accounts and official APIs (Account Manager can hold the credentials).

## B10. Sites that answer plain HTTP clients with a bot challenge
- Danbooru (`danbooru.donmai.us`) answers the API with a Cloudflare "Just a moment" page (HTTP 403, 2026-12-13). The recipes are written from the upstream flow and tested against fixtures only; the live test skips when the challenge appears.
- Not worked around: solving or evading a bot check is out of scope (brief section 2 treats captchas the same way). Check other Cloudflare-fronted sites the same way before spending time on a recipe.
- Options: accept fixture-only coverage, or let the maintainer supply a cookie header through a future per-host setting.
