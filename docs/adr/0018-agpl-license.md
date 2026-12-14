# 0018. License: AGPLv3

- Status: accepted (2026-12-14), changes the project license from GPLv3 stated in ADR 0008
- Context: The maintainer wants every reuse of the code to stay open source and free, and a license that is recognised as FOSS (OSI approved), which rules out source-available licenses such as PolyForm.
- Decision: License the project under the GNU Affero General Public License v3 (`LICENSE`), with the supplement in `DISCLAIMER.md`. Anyone who distributes a modified version, or lets users interact with one over a network (the web mode makes that realistic), must offer the complete source under the same license. Dependencies are MIT, BSD, Apache-2.0 or MPL-2.0, which are compatible.
- Alternatives: GPLv3 (same copyleft for distributed binaries, but a hosted modified version would not have to share its source), PolyForm (not FOSS).
- Consequences: no license can both be FOSS and forbid selling copies, so "always free" means the code can never be closed, and every buyer can pass it on for free. Contributions are accepted under the same license (see `CONTRIBUTING.md`).
