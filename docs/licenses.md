# Licenses

Project license: AGPLv3 (see ADR 0018; upstream JDownloader2 is GPLv3, see its `license.txt`). Upstream copyright notices are kept in any ported file, changes are marked with dates.

| Component | License | Use | Notes |
|---|---|---|---|
| Go standard library | BSD-3-Clause | yes | |
| JDownloader2 source and binaries | GPLv3 | behavioral reference, possible code port | Unofficial project, not affiliated with AppWork. |
| Wails v3 (v3.0.0-beta.29) | MIT | UI shell, in `go.mod` | Transitive modules are not individually audited (ADR 0008 closed B3). |
| github.com/chromedp/chromedp | MIT | tests only (`ui_test`) | Headless browser driver. |
| git.sr.ht/~jackmordaunt/go-toast | MIT (via Wails notifications, Windows only) | desktop notifications | Transitive. |
| Inter, JetBrains Mono, Oxanium, Rajdhani, Barlow Condensed (WOFF2 subsets in `app/frontend/fonts`) | SIL OFL 1.1 | bundled interface fonts | License text in `app/frontend/fonts/OFL.txt`. |
| filippo.io/age and filippo.io/hpke | BSD-3-Clause | password encryption (`vault`) | The reference Go implementation of the age format. |
| github.com/nwaples/rardecode/v2 | BSD-2-Clause | RAR extraction (`extract`) | |
| github.com/bodgit/sevenzip | BSD-3-Clause | 7z extraction (`extract`) | Pulls ulikunitz/xz, ppmd, others (BSD/MIT). |
| github.com/zalando/go-keyring | MIT | OS keychain access (`accounts`) | |
| `LICENSE` (AGPLv3 text) | AGPLv3 text, verbatim from the FSF | yes | From the SPDX license list. |
| `assets/godownloader.svg` | original work, AGPLv3 | yes | Placeholder icon drawn for this project. |

Rule: every new dependency, icon, font or asset gets a row here in the same commit that adds it. Current direct dependencies: Wails v3, chromedp (tests), go-keyring. Fonts: system fonts only, none bundled.

| Lucide icons (`app/frontend/icons.js`, copied from lucide-static) | ISC license | Toolbar, menu and tab icons. |

| Application logo (`assets/godownloader.*`, `app/frontend/logo.png`, `favicon.png`) | Maintainer artwork based on the Go gopher, CC BY 3.0, by Renee French | Credit required (also shown in Credits). The background of the original picture was removed with a script, see the commit that added it. |

| Host icons (`app/frontend/hosts/*.png`) | Trademarks of their owners, fetched as favicons | Used only to label links by hoster, no claim of ownership or affiliation. |
