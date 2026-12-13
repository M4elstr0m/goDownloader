# 0010. UI parity reference and deliberate omissions

- Status: accepted (2026-12-13)
- Context: The first UI must be very close to JDownloader2. A clean copy of the installed app was run in an isolated virtual display with no network and no user config, and screenshotted (kept in `upstream/refs/`, gitignored). Source was checked out with svn into `upstream/trunk` (gitignored).
- Decision: Reproduce: menu bar (File, Settings, Tools, Help with the same entries), toolbar (start, pause, stop, move to top/up/down/bottom, toggles, clear), tabs Downloads, LinkGrabber, and Settings (opens as a closable tab with the left category list), the Downloads table (Name, Size, Hoster, Connection, Status, Speed, ETA, Bytes Loaded, Progress, Save to, Comment) with collapsible packages, the Overview panel, the bottom bar (Add New Links, search with column selector, filter combo, Start all Downloads in the LinkGrabber), and the Add New Links dialog and status bar.
- Deliberate omissions: the Rapidgator advertisement banner, the Contribute tab and donation items, My.JDownloader, update checker. Controls whose backend does not exist yet are not rendered (ADR 0009), and are listed in `docs/progress.md`.
- Consequences: visual parity is judged by side by side screenshots; the original look of the Windows/Linux Swing theme is approximated with our own CSS variables.
