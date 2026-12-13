# Testing

`just test` runs `go test -race ./...`. Everything is offline and automated:

- `transfer`, `engine`, `plugin`, `plugins/*`, `captcha`, `accounts`, `app`, `cmd/godl`: unit and integration tests with `httptest` servers that support `Range`, `ETag`, failure injection, rate limits, basic auth, fake hoster APIs.
- `ui_test` (`just test-ui`): headless Chromium (chromedp) drives the real frontend served by the real Go service, with a fake file server. It asserts layout against the reference (menus, toolbar, columns, overview labels), the whole flow (paste text, LinkGrabber, start, progress, finished files on disk), selection, move, sorting, search, filters, context menus, keyboard shortcuts, settings (engine and persisted file), Account Manager, About, and the in-app captcha dialog with a fake locked hoster. Skipped automatically when no Chromium is installed.
- `scripts/smoke-desktop.sh` (`just test-desktop`): starts the real Wails window under Xvfb, opens the Add Links dialog with Ctrl+L, types a URL, and checks that the link reached the engine through the Wails bridge. Linux only; needs xvfb-run, xdotool, ImageMagick, python3.
- Screenshots: `just shots` writes PNGs of the main screens to `build/shots` for visual comparison with the reference screenshots in `upstream/refs/` (not committed).

Rules: a UI element is only added together with a test that exercises it (ADR 0009). Controls without a backend are rendered disabled with an explanatory tooltip and a test checks that they are disabled.

Reference for parity: a clean copy of the installed upstream app was run in an isolated virtual display without network and without user data, and screenshotted. Reproducing that is described in ADR 0010.

`just ref-shots` (`scripts/ref-screenshots.sh`) re-captures the real upstream window from an installed copy (`JD_HOME`, default `~/.jd`) in a throwaway directory, without user config and without network access (user namespace), inside a virtual display. The window is 1024 by 728 at offset 188,86 of the 1400 by 900 screen. Compare with `just shots`.
