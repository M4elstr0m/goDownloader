# Licenses

Project license: GPLv3 (upstream JDownloader2 is GPLv3, see its `license.txt`). Upstream copyright notices are kept in any ported file, changes are marked with dates.

| Component | License | Use | Notes |
|---|---|---|---|
| Go standard library | BSD-3-Clause | yes | |
| JDownloader2 source and binaries | GPLv3 | behavioral reference, possible code port | Unofficial project, not affiliated with AppWork. |
| Wails v3 (v3.0.0-beta.29) | MIT | UI shell, in `go.mod` | Transitive modules (about 150 in `go.sum`) are NOT audited yet, see blocked.md B3. |
| `LICENSE` (GPLv3 text) | GPLv3 text, verbatim from the FSF | yes | Fetched from gnu.org. |
| `assets/godownloader.svg` | original work, GPLv3 | yes | Placeholder icon drawn for this project. |
| Icons8, Synthetica, JxBrowser | commercial | not used | See `excluded.md`. |

Rule: every new dependency, icon, font or asset gets a row here in the same commit that adds it. Current direct dependencies: Wails v3 only.
