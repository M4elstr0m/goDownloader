# 0014. Self-update from GitHub releases

- Status: accepted (2026-12-13)
- Context: The maintainer wants the app to upgrade itself from GitHub.
- Decision: `updater` reads `releases/latest` of the repository, compares semver tags, picks the package named `*_<os>_<arch>.tar.gz|zip`, downloads `checksums.txt` and the package, verifies SHA-256, then replaces only the program files (`godl`, `godownloader`, `.exe` on Windows) that already exist next to the running executable. The old file is kept as `<name>.old` (Windows can rename a running exe) and removed on the next start. Nothing is touched if any check fails. The repository slug is injected at build time by the release script (`-X godownloader/updater.Repo=...`, taken from `gh repo view`), so no account name is stored in the source. Development builds (non-semver version) report that updates are unavailable. The update is user triggered from Help, Find Updates, there is no background check, and a restart is needed afterwards.
- Alternatives: replacing the binary in place (breaks on Windows), signature verification (planned: today trust rests on HTTPS to GitHub plus the checksum file from the same release, which does not protect against a compromised release), background auto update (privacy and surprise).
- Consequences: only releases made with `just release` are installable. Because checksums and package come from the same release, a compromised GitHub account could ship malicious updates; adding signatures (for example minisign) is the next hardening step.

Update 2026-12-13: Ed25519 signatures were added (`tools/sign`, `checksums.txt.sig`, public key embedded at build time); with a key present, unsigned or mismatching releases are refused.
