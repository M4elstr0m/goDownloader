# Security review

Last full pass: three iterations (surface mapping, fixes, re-audit). Run `govulncheck ./...` before every release; it was clean at the end of this pass.

## Network surfaces
| Surface | Exposure | Protection |
|---|---|---|
| Desktop window | none (no TCP listener) | Wails bindings only, page CSP `default-src 'self'` |
| Web mode (`-web`) | loopback only unless `GODL_ALLOW_REMOTE=1` | per-run access token (cookie or bearer), Host check, Origin and `Sec-Fetch-Site` check, JSON content type, 16 MiB body cap, security headers |
| Remote access (optional) | loopback by default, LAN if enabled | access token (only its hash is stored), cannot change hooks or notification targets |
| Click'n'Load | `127.0.0.1:9666`, off by default | loopback Host check, 4 MiB body cap, links are only queued, never started |
| UPnP reconnect | LAN | router and control address must be private or loopback IPs on the same host |
| Updater | GitHub over https | host allow-list, https-only redirects, SHA-256 plus Ed25519 signature, signatures are checked whenever the build embeds a signing key |

## Web mode token
`-web` prints `http://host:port/?token=...`. Opening it sets an HttpOnly, SameSite=Strict cookie and redirects to a clean URL. Scripts use `Authorization: Bearer <token>`. `GODL_WEB_TOKEN` pins the value (tests, services). A tokenless request gets 401, so other local users and browser tabs cannot call the API.

## Privilege and command execution
- No `sudo` or setuid use. External programs: `xdg-open`/`open`/`explorer` (user clicks), `systemctl`/`shutdown` (after-download setting), `systemd-inhibit`/`caffeinate`, `tesseract` (optional), and the reconnect command the user configured.
- `OpenFile` refuses program-like files (.exe, .sh, .desktop, .jar, .lnk and similar); the user opens the folder instead.
- Internal methods (`Run`, `Engine`, test hooks, `SetPromoConfig`) are not reachable through the web API.
- Archive extraction rejects absolute paths, `..`, symlinks, encrypted-without-password, and caps file count and bytes.
- File names from servers are sanitised; the frontend escapes every remote string (covered by `TestHostileFileNamesAreShownAsText`).

## Dependencies
`govulncheck` found brotli (GO-2026-6888), klauspost/compress (GO-2026-6865) and x/text (GO-2026-6629); all upgraded.

## Known and accepted
- Click'n'Load must accept cross-origin posts from web pages (that is the protocol); it can only queue links.
- Anyone who can run code as the same user can already do everything the app can.
- The folder watch (`*.crawljob`) and `SetFolder` accept any folder the user can write to.

## Encrypting downloads with a password
`vault` writes the age format (https://age-encryption.org) with a passphrase: the key comes from scrypt, the data is encrypted and authenticated in 64 KiB chunks with ChaCha20-Poly1305, so a `.age` file opens with the standard `age` tool too. VeraCrypt volumes are not used because they need the VeraCrypt program and administrator rights to mount.
- Right click a link or package, Encrypt: each file with a password (`name.ext.age`), or everything as one archive (`Package.tar.age`, which also hides the file names). It can be chosen before the download starts; the encryption runs as soon as the file (or, for an archive, every file of the package) is finished. On a finished download it runs at once.
- The password needs 8 characters, is typed twice, is held in memory only and is forgotten when the program closes. If the program was closed before a pending encryption ran, the link says it is waiting for the password and the choice has to be made again.
- The encrypted file is written next to a temporary name, flushed, decrypted again and compared with the original by SHA-256, and only then is the plain file deleted. A wrong or short password writes nothing.
- Decrypt (right click an `.age` download, or `godownloader decrypt file.age`) keeps the encrypted file and writes the result next to it. Archives are unpacked into a folder; any path that would leave that folder is refused.
- Command line: `godownloader encrypt [-o out] [-password-file f] <file|folder>` and `godownloader decrypt [-o out] [-password-file f] <file.age>`. Without `-password-file` the password is asked on the terminal, or read from the first line of standard input when it is piped.
- There is no way to recover a lost password. Encryption protects the files at rest; it does not hide what you downloaded from your network or the site.
