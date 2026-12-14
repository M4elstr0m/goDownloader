# Roadmap

## Before 0.1.0
Real runs of the Windows and macOS packages (`scripts/smoke-windows.ps1`, `scripts/smoke-unix.sh`), release notes check, decision on translation review. See `docs/release.md`.

## Ideas for 0.2.0 (not started)
Theme: be easy to find, install and extend.

**Showcase site on GitHub Pages** (static files only, published from a branch or the `docs/` folder with `.nojekyll`; the maintainer's Actions are blocked, so no workflow may be needed, to be verified when set up)
- Landing page with the tagline, feature list, download buttons that read the latest release through the public GitHub API in the browser.
- Screenshots from `just shots` for every theme, and a live theme picker that applies the real theme CSS files.
- In-browser demo: the real frontend (`app/frontend`) against a mock `bridge.js` with fake downloads, no server.
- Searchable list of supported sites generated from `docs/plugin-coverage.md`, and the language list with a how-to-translate page.

**Distribution without CI**: winget, Scoop, Homebrew cask and AUR manifests pointing at the release assets; checksum lines come from `checksums.txt`.

**Community extensions**: user-installed recipe packs (JSON, no Go needed) loaded from the config folder, with a validator and a docs page, so new sites can arrive as pull requests or as files.

**Downloads**: optional ffmpeg muxing of video plus audio, YouTube playlists and channels, Pinterest boards, more popular hosters from `docs/hoster-status.md`.

**Quality**: verified Windows and macOS builds, signing decision (SmartScreen, Gatekeeper), native review of the translations, plural forms for Russian, accessibility pass with a screen reader.
