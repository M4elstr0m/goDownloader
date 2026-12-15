# Roadmap

## Released
0.1.0 and 0.2.0 are published (`docs/release-notes/v0.2.0.md`). The showcase site below moves to the next release.

## Still open from 0.1.0
Real runs of the Windows and macOS packages (`scripts/smoke-windows.ps1`, `scripts/smoke-unix.sh`), decision on translation review. See `docs/release.md`.

## Ideas for the next release (not started)
Theme: be easy to find, install and extend.

**Showcase site on GitHub Pages** (static files only, published from a branch or the `docs/` folder with `.nojekyll`; the maintainer's Actions are blocked, so no workflow may be needed, to be verified when set up)
- Landing page with the tagline, feature list, download buttons that read the latest release through the public GitHub API in the browser.
- Screenshots from `just shots` for every theme, and a live theme picker that applies the real theme CSS files.
- In-browser demo: the real frontend (`app/frontend`) against a mock `bridge.js` with fake downloads, no server.
- Searchable list of supported sites generated from `docs/plugin-coverage.md`, and the language list with a how-to-translate page.

**Distribution without CI**: winget, Scoop, Homebrew cask and AUR manifests pointing at the release assets; checksum lines come from `checksums.txt`.

**Community extensions**: user-installed recipe packs (JSON, no Go needed) loaded from the config folder, with a validator and a docs page, so new sites can arrive as pull requests or as files.

**Downloads**: YouTube channels and playlists longer than 100 videos, Pinterest boards, more popular hosters from `docs/hoster-status.md` (ffmpeg merging and playlists are done, see `docs/media.md`).

**Quality**: verified Windows and macOS builds, signing decision (SmartScreen, Gatekeeper), native review of the translations, plural forms for Russian, accessibility pass with a screen reader.

## Requested ideas (not started, for a new session to pick up)
These were asked for by the maintainer. Each needs a design decision before work starts.
- **Reaching sites behind a browser check.** Goal: open pages of sites that answer with a bot check page, so downloads work like for a normal visitor, with something much lighter than a full browser project (for example a small TLS client). Today the engine only reports the check (`ErrBrowserCheck`) and offers cookies and user agents per host (`docs/privacy.md`).
- **Instagram**: download a whole public profile (pictures and videos) without signing in. Today Instagram links go through the user's own yt-dlp (`docs/media.md`).
- **More encryption options**: VeraCrypt or other container formats next to the age based `vault` package, and encrypting several packages with one password prompt (`docs/security.md`).
