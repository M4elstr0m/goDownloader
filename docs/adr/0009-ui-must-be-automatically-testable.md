# 0009. Every UI feature must be testable by automation

- Status: accepted (2026-12-13)
- Context: The maintainer requires that nothing in the UI depends on manual checking. The native Wails window cannot be driven from a test.
- Decision: (1) The frontend talks to Go only through `bridge.js`, which uses the Wails runtime inside the desktop window and plain HTTP (`POST /api/<Method>`, SSE at `/api/events`) otherwise. (2) `godownloader -web <addr>` serves the same frontend and API without Wails. (3) UI tests in `ui_test/` drive headless Chromium over the DevTools protocol (chromedp, test-only dependency) against that server with a local fake file server, and run in `just test-ui`. A UI element is only added when a test exercises it. (4) The Go `app.Service` stays the only API surface, covered by its own tests.
- Alternatives: Playwright/Node (extra toolchain), screenshots only (not assertive), driving the native window with xdotool (flaky, display dependent).
- Consequences: the desktop window and the browser share 100% of the frontend code. Only the thin Wails shell is untested automatically.
