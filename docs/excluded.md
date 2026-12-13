# Excluded or blocked parts

| Part | Why | Decision |
|---|---|---|
| MyJDownloader remote service | Server side is closed and run by AppWork. | Not ported. A compatible local API may come after parity. |
| JDClosed / JDBrowser (closed revisions in `build.json`) | Not open source. | Not ported. |
| JxBrowser (embedded Chromium for captchas) | Proprietary license. | Replaced by the in-app captcha window, see ADR 0004. |
| Synthetica look and feel, Icons8 icons (paid license) | Commercial licenses, not redistributable. | Not used. We use our own CSS theme and open-licensed icons. |
| Router-specific reconnect scripts (`jd/controlling/reconnect` live-header, router models) | Hundreds of router model scripts, most obsolete. | Replaced by two generic methods: UPnP (standard IGD) and a custom command (`reconnect` package). |
| Premium account "multihoster" integrations that require partner keys | Need AppWork keys or contracts. | Case by case, recorded here when hit. |
| Anything that defeats DRM or copy protection | Out of scope per project brief. | Never implemented. |
| Advertising banner, Contribute tab, donation and sponsor items | Promotion of third-party services and the upstream project, no function for users of this app. | Omitted from the UI on purpose (ADR 0010). |
| Updater (`org/appwork/updatesys`, `JDUpdater`) | Talks to AppWork's update servers and ships their binaries. | Not ported. Updates come from our own releases. |
| Encrypted HLS (`#EXT-X-KEY`) | Treated as a copy-protection boundary, not implemented. | HLS plugin reports a clear error. |
| Captcha solving services and bypasses | Out of scope. | Only a human answering in the app window. |
| DLC containers (`org/jdownloader/container/D.java`) | The key comes from the vendor service with the application identity and a key derived from a signature file of the original program, a copy-protection scheme. | Not implemented (ADR 0016). Plain text, NZB, `.crawljob` and Click'n'Load cover the same use. |
| Shutdown, standby and hibernate after downloads | System-wide action. | Needs the maintainer's go-ahead; the scheduler offers app-level actions only. |
