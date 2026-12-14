# What is left compared to the original

Measured 2026-12-13 against `upstream/trunk`. Numbers come from `scripts/plugin-coverage.py`.

## 1. Plugins: 598 of 1,796 upstream classes covered (33%)

| Group | Count | What it would take |
|---|---|---|
| Single-site hosters not covered | 676 | One recipe or one Go plugin each, after reading the Java class. 303 of the uncovered classes (hosters and decrypters) also have a premium login, which needs an account on that site to test. |
| Single-site decrypters not covered | 522 | Same. About 570 of the uncovered classes use a captcha somewhere in the flow, usually only for the free download. |
| Not written on purpose | 59 | GoFile, Twitter/X, Twitch, TikTok, YouTube, Reddit, Instagram, Facebook, SoundCloud: they need token lifting or signature unscrambling. yt-dlp covers most of them when installed, see `blocked.md` and `media.md`. |
| Captcha solving service classes | 10 | Replaced by `captcha/services` (ADR 0017): 2Captcha, RuCaptcha, Anti-Captcha, CapMonster, Tesseract. Fake-server tested only. |
| Premium engines with account-only flows | about 30 | EvilAngel family (17), K2S API (3), Tb7/Xt7, Rapideo, Turbobit, Zevera, HighWay. Need a paying account to test. |
| Link protectors needing a captcha or wait | about 12 | MightyScript AdLinkFly family and similar. A human would solve the captcha in the app window; the engine for it is not written. |

Recipes (`plugins/recipe`) and the engines already in place (XFileSharing, YetiShare, Kernel Video Sharing, Usenet, debrid services) are verified only against fake pages. Real-site tests exist for HTTP, archive.org, HLS, FTP and a media page (`just test-live`).

## 2. Application features not in goDownloader yet

Already present: link grabber, downloads table, packages, resume and chunks, speed limit, proxies, accounts in the keychain, reconnect (UPnP, command), extraction (zip, tar, rar, 7z), packagizer, filters, themes, notifications, tray, updater, captcha window, Usenet, Click'n'Load, folder watch (`.crawljob`), clipboard monitor, scheduler, debrid services.

| Feature of the original | Status |
|---|---|
| Containers: DLC, CCF, RSDF | DLC excluded (ADR 0016). CCF and RSDF not written; the format is documented in the upstream classes and can be ported. |
| Event scripter (JavaScript hooks) | Not started. Needs a JS engine decision. |
| After downloads: shutdown, standby | Done (General settings: close the app, sleep, shut down). Hibernate not separate. |
| Anti-standby (keep the computer awake while downloading) | Linux (`systemd-inhibit`), macOS (`caffeinate`) and Windows (`SetThreadExecutionState`, compiled but not run), off by default. |
| PAR2 | Verification done (menu "Verify PAR2", checks whole-file and per-block MD5). Repair with recovery blocks not written. |
| Link context menu | Done: add, start, stop, reset, remove, delete from disk, extract, open folder and file, priority, enable or disable, download password, rename, copy URLs. Also move to package (renames or merges) and set download folder. Check online status is in the menu. Properties dialog and Backup export are done. |
| Link crawler rules, deep decrypt | The web plugin follows links of known hosters; user-defined crawler rules are not written. |
| Translations | English only. The upstream translation files exist under `upstream/trunk/translations`. |
| Account Manager details | No traffic, expiry or premium status columns (needs per-site account checks). |
| Several simultaneous download folders per package, per-link chunk setting, per-link download password | Not written. |
| Streaming and media extensions (neembuu, cvidplay), chat, infobar, omnibox | Left out. They are not part of the downloader core. |
| My.JDownloader remote control | Closed server, excluded. A local API could replace it. |
| macOS UI build | Needs a Mac. The Windows UI is cross-built but never run. |
| Encrypted HLS, DASH | Not implemented (HLS with keys is excluded as copy protection; DASH not written). |

## 3. How to continue
1. Port more plugins by fame, one recipe or plugin per class with a fixture: `docs/plugins.md` explains the steps, `python3 scripts/plugin-coverage.py` lists what is left.
2. Fill the link context menu (UI tests in `ui_test`).
3. Write CCF and RSDF import, the after-download close action, anti-standby and PAR2.
4. When accounts are available, run `just test-live` style checks for the hosters in section 1.
