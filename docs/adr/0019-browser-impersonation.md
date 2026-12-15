# 0019. Browser impersonation: utls TLS fingerprint + chromedp page render

- Status: accepted (2026-12-15)
- Context: Many video-hosting sites block Go's default HTTP client because its TLS ClientHello is distinguishable from a browser (JA3/JA4 fingerprinting). Sites may also serve video URLs only after JavaScript execution. Existing workaround: users manually paste cookies per host in Settings, Privacy.
- Decision: Add a `browser` package with two layers:
  1. **TLS fingerprint spoofing** (`browser/tls.go`): `WrapTransport` replaces `http.Transport.DialTLSContext` with a utls dialer that sends Chrome 120's TLS ClientHello. Active for all HTTPS requests on the engine's default client. Proxy-tunnelled connections fall through to the standard TLS path (Go does not expose the tunnel to `DialTLSContext`).
  2. **Headless Chromium render** (`browser/render.go`): `RenderPage` launches a local Chromium, navigates to a URL, waits up to 20 s for JS and any Cloudflare challenge to settle, and returns the rendered HTML plus all cookies (including HttpOnly ones like `cf_clearance`). The web plugin falls back to this when a standard fetch returns 403 or 503.
- New dependency: `github.com/refraction-networking/utls` v1.8.2 (MIT licence, pure Go, removed the `cloudflare/circl` dependency in v1.8.0). chromedp was already a dependency used by the UI test harness.
- The web plugin now sends Chrome navigation headers (`Sec-Fetch-*`, `Accept-Language`, `Upgrade-Insecure-Requests`, etc.) on HTML page fetches.
- Alternatives: `bogdanfinn/tls-client` (wraps utls with H2 fingerprinting but adds a large dependency tree), Playwright-Go (requires Node.js), yt-dlp delegation (already available for specific sites, see `media.md`).
- Consequences: Cloudflare JS challenges inside headless Chrome may still be detected; for those sites the existing manual cookie flow in Settings, Privacy remains the fallback. H2 SETTINGS fingerprint is Go's default, not Chrome's; H2 SETTINGS spoofing can be added later if needed. The utls dialer does not use the per-host proxy rules for the TLS layer (acceptable because most users do not proxy + utls simultaneously).
