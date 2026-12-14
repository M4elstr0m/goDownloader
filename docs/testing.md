# Testing

`just test` runs `go test -race ./...`. Everything is offline and automated:

- `transfer`, `engine`, `plugin`, `plugins/*`, `captcha`, `accounts`, `app`, `cli`: unit and integration tests with `httptest` servers that support `Range`, `ETag`, failure injection, rate limits, basic auth, fake hoster APIs.
- `ui_test` (`just test-ui`): headless Chromium (chromedp) drives the real frontend served by the real Go service, with a fake file server. It asserts layout against the reference (menus, toolbar, columns, overview labels), the whole flow (paste text, LinkGrabber, start, progress, finished files on disk), selection, move, sorting, search, filters, context menus, keyboard shortcuts, settings (engine and persisted file), Account Manager, About, and the in-app captcha dialog with a fake locked hoster. Skipped automatically when no Chromium is installed.
- `scripts/smoke-desktop.sh` (`just test-desktop`): starts the real Wails window under Xvfb, opens the Add Links dialog with Ctrl+L, types a URL, and checks that the link reached the engine through the Wails bridge. Linux only; needs xvfb-run, xdotool, ImageMagick, python3.
- Screenshots: `just shots` writes PNGs of the main screens to `build/shots` for visual comparison with the reference screenshots in `upstream/refs/` (not committed).

Rules: a UI element is only added together with a test that exercises it (ADR 0009). Controls without a backend are rendered disabled with an explanatory tooltip and a test checks that they are disabled.

Reference for parity: a clean copy of the installed upstream app was run in an isolated virtual display without network and without user data, and screenshotted. Reproducing that is described in ADR 0010.

`just ref-shots` (`scripts/ref-screenshots.sh`) re-captures the real upstream window from an installed copy (`JD_HOME`, default `~/.jd`) in a throwaway directory, without user config and without network access (user namespace), inside a virtual display. The window is 1024 by 728 at offset 188,86 of the 1400 by 900 screen. Compare with `just shots`.

## Live tests (`just test-live`)
`live/` has tests behind the build tag `live` that use the real internet, so they never run in `just test`. Only legal, harmless files are used: OVH proof files and a GitHub README (plain HTTP), a NASA public-domain image on archive.org (plugin `archive.org`), Apple's public HLS test stream, the GNU FTP mirror (plugin `ftp`), and a 40 KB random text file that the maintainer's test run uploaded anonymously to GoFile (it will expire, the test then skips). Each download is compared with an independent fetch. Stop and restart tests prove resume on real servers: HTTP (Range, 4 connections) and FTP (REST), the second run uses a brand new engine loaded from the saved queue.

Results on 2026-12-13: HTTP, resume over HTTP, archive.org, HLS and FTP (including stop and resume) pass. GoFile: the real service answered `error-notPremium` to our client, so the plugin is not working against the live site (see `blocked.md` B7). Pixeldrain, Dropbox, MediaFire and Google Drive have no live test: Pixeldrain needs an API key even to upload a test file, the others need accounts or a public sample whose legality and safety I can vouch for.

## Fuzzing
Parsers that read untrusted input have fuzz targets that also run as normal tests on their seed corpus: `ExtractLinks`, `Sanitize`, `FileName`, `web.Extract`, the HLS playlist parser, `Content-Range` parsing and theme CSS validation. Run one with `go test -run '^$' -fuzz '^FuzzName$' -fuzztime 30s ./pkg`. Crashes found so far (all fixed, kept as regression inputs in `testdata/fuzz`): file names with leading dots after spaces, an empty-host `http:` link from a page, a slice panic in theme metadata parsing.

Later live results (2026-12-13): Dailymotion (Blender "Big Buck Bunny") and Vimeo public player metadata resolve to HLS streams; an unknown Imgur album answers with a clean error; Google's official reCAPTCHA test key renders inside the app captcha window. YouTube (Blender "Big Buck Bunny": stream list from the native plugin and a ranged fetch of an audio file, `live/youtube_live_test.go`) works. SoundCloud, Twitter, Twitch, Reddit and GoFile were not exercised live (docs/blocked.md B7 and B9).

## Other operating systems (2026-12-14)
`scripts/test-matrix.sh` runs the engine and plugin packages in rootless podman containers with memory, cpu and pid limits, no display and no devices: Debian (glibc), Alpine (musl) and Windows (Go test binaries under wine 10 on Debian trixie). Results: Debian and Alpine all pass; Windows passes except the torrent and reconnect tests, which fail only because wine's socket layer rejects the UDP ioctl Go uses (the tests cannot run there, they are not known defects). A real download with the Windows `godownloader.exe get` under wine matched the source byte for byte. macOS has no container: `go vet` and builds for darwin amd64 and arm64 pass, nothing is executed. Wine and Xvfb must never run on the host (a desktop froze once).

The CGO-free Linux binary (`-tags purego`) also ran the desktop smoke test (`scripts/smoke-desktop.sh`, window, Ctrl+L, link grabbed through the Wails bridge) inside an Ubuntu 24.04 container (GTK 4.14, WebKitGTK 2.52) with a virtual display, no network and no host display: `podman run --memory=3g --cpus=3 --network=none -v scripts/smoke-desktop.sh:/smoke.sh:ro -v bin/godownloader:/g:ro -e GODL_BIN=/g <image with libgtk-4-1 libwebkitgtk-6.0-4 xvfb xdotool imagemagick python3> bash /smoke.sh`. `install.sh` was run, uninstalled and run with `PREFIX` on Ubuntu; on Alpine the binary cannot start (glibc is required).

## Real Windows and macOS
`scripts/smoke-windows.ps1 -Package <zip>` (PowerShell inside a Windows machine or VM) and `scripts/smoke-unix.sh <tar.gz>` (macOS or Linux) unpack a release package and check: `version`, a command line download compared with its source, the web UI behind its token, and that the window opens and stays up for ten seconds (with a screenshot). The unix script was run on Ubuntu; the PowerShell script has only been parse-checked. The Windows console attach keeps redirected output (stdout and stderr are replaced by the console only when they are not already valid handles).
