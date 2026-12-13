# Upstream map (JDownloader2)

Source of data: the compiled install found at `~/.jd` (build revision 50639, built 2026-08-27). The upstream source tree (SVN) was not available locally and could not be fetched, see `blocked.md`. Sizes below are compiled class bytes (uncompressed), a rough proxy for source size, not line counts. Rule of thumb: 1 KB of class bytes is about 20 to 30 lines of Java.

## Core modules (Core.jar, 6388 classes, about 19 MB)

| Upstream package | Classes | Size | Role | Port status | Target |
|---|---|---|---|---|---|
| `org/jdownloader/plugins` (components) | 1753 | 3.9 MB | Shared plugin base classes (XFileShare, YetiShare, etc.) | not started | `internal/plugin/...` helpers |
| `org/jdownloader/gui` | 1268 | 3.8 MB | Swing UI (views, menus, tray, toolbar) | partly done: main window, menus, toolbar, Downloads, LinkGrabber, Settings (4 pages), dialogs | `app/frontend` |
| `org/jdownloader/api` | 407 | 1.3 MB | Local JSON API, MyJDownloader, JD Anywhere | not started | later, after parity |
| `org/jdownloader/captcha` | 336 | 1.1 MB | Captcha challenges, solvers, solver chain | partly done: broker and in-app dialog for image and text challenges | `captcha` |
| `org/jdownloader/controlling` | 420 | 1.1 MB | Packagizer, link filter, hoster rules, ffmpeg, context menus | partly done: simple packagizer and filter rules | `engine` |
| `jd/controlling/downloadcontroller` | 226 | 0.7 MB | Download queue, scheduling, per-host limits, account selection | partly done: queue, parallel and per-host limits, retries, speed limit, pause, autostart; missing: priorities, scheduler, account selection | `engine` |
| `jd/controlling/reconnect` | 206 | 0.7 MB | Router reconnect plugins | UPnP and custom command done, auto reconnect on IP blocks, Reconnect page and toolbar toggle; router model scripts excluded | `reconnect`, `engine` |
| `jd/controlling/linkcollector` | 101 | 0.35 MB | Linkgrabber | partly done: grab stage, packages, offline entries, views, filters | `engine` |
| `jd/controlling/linkcrawler` | 90 | 0.33 MB | Recursive link resolution (decrypters) | partly done: one level of expansion through `Expander`; no recursion yet | `engine`, `plugin` |
| `jd/plugins/download` + `org/jdownloader/downloader` | 97 | 0.5 MB | HTTP downloader, chunk handling, HLS, DASH, RAF writer | in progress (HTTP, resume) | `engine/transfer` |
| `org/jdownloader/settings` | 138 | 0.3 MB | Config storage (JSON files in `cfg/`) | partly done: `settings.json` with revisions | `app`, `engine` |
| `jd/controlling/proxy` | 45 | 0.15 MB | Proxy selection and rotation | not started | `engine/proxy` |
| `org/jdownloader/myjdownloader` | 178 | 0.3 MB | Remote service (closed server side) | excluded | see `excluded.md` |
| `jd/controlling/packagecontroller` | 34 | 0.1 MB | Package and link model | in progress (minimal) | `engine/model` |
| `org/jdownloader/extensions` | 30 | 0.1 MB | Extension system (Extraction.jar is the only one shipped) | the Extraction extension is done: zip, tar, tar.gz, tar.bz2, rar, 7z, passwords, auto extract, multi-part rar waits for all parts (`extract`); no extension system | `extract`, `engine` |
| `org/jdownloader/scripting` | 20 | 0.08 MB | Event scripter (JS via Rhino) | not started | later, needs a JS engine decision |

## Plugins (`jd/plugins`)

- 1547 hoster class files (about 15 MB incl. inner classes) and 776 decrypter class files (about 7.7 MB).
- About 40 to 60 "famous" plugins matter for parity, see the port order below.
- Plugins are stateful Java classes (`PluginForHost`, `PluginForDecrypt`) with regex-based URL matching. Our Go interface is documented in `plugins.md`.

## Libraries shipped upstream (`libs/`)

BouncyCastle, brotli, jna, Rhino JS, zip4j, 7zip bindings, sqljet, svnkit, UPnP (cling), JxBrowser (proprietary), Synthetica look and feel (commercial), Icons8 icons (paid license). See `licenses.md` and `excluded.md`.

## Proposed port order

1. Engine core: model, queue, HTTP transfer with resume and chunks, checksums, CLI. (current)
2. `DirectHTTP` hoster (plain links), generic redirectors, HTTP directory index.
3. Link crawler and linkgrabber flow, packagizer, filters.
4. Config storage, proxies, accounts and OS keychain.
5. Wails v3 UI parity (download list, linkgrabber, settings, log, captcha window).
6. Plugins by fame: YouTube (YoutubeDashV2, needs HLS/DASH and ffmpeg muxing), Google Drive, Mega, Dropbox, MediaFire, Imgur, Reddit, Twitter/X, Vimeo, Twitch, SoundCloud, TikTok, Instagram, Facebook, Pixeldrain, GoFile, 1fichier, Rapidgator, Turbobit, Nitroflare, Katfile, Archive.org, WeTransfer, OneDrive, Box, FTP.
7. Captcha: in-app solver window, then reCAPTCHA, hCaptcha, image captchas.
8. Extensions (archive extraction), scripter, MyJDownloader-like API (only if wanted).

Status: this order is a proposal. It was not approved before work continued, see ADR 0002.

## Measured source sizes (svn checkout, 2026-12-13)

Source: `svn://svn.jdownloader.org/jdownloader/trunk`, checked out into `upstream/trunk` (gitignored, about 3 GB). Lines are Java lines, files in parentheses.

| Package | Lines | Files |
|---|---|---|
| `jd/plugins/hoster` | 323,423 | 1,136 |
| `jd/plugins/decrypter` | 159,542 | 660 |
| `org/jdownloader/gui` | 67,916 | 439 |
| `org/jdownloader/plugins` (shared components) | 61,404 | 374 |
| `org/jdownloader/extensions` | 45,720 | 297 |
| `org/jdownloader/api` | 27,869 | 243 |
| `org/jdownloader/captcha` | 20,155 | 127 |
| `org/jdownloader/controlling` | 19,714 | 154 |
| `jd/controlling/downloadcontroller` | 13,897 | 43 |
| `jd/controlling/reconnect` | 13,418 | 91 |
| `jd/controlling/linkcrawler` | 7,810 | 35 |
| `jd/plugins/download` | 7,412 | 24 |
| `jd/controlling/linkcollector` | 5,966 | 25 |
| `org/jdownloader/settings` | 5,856 | 41 |
| `org/jdownloader/downloader` | 5,605 | 13 |
| `jd/controlling/proxy` | 2,937 | 17 |
| `jd/controlling/packagecontroller` | 2,019 | 12 |
| `org/jdownloader/scripting` | 1,892 | 4 |
| `jd/controlling/captcha` | 827 | 11 |

Observation: plugins are 483k of roughly 750k lines, so parity is mostly a plugin effort. A single hoster is typically 300 to 1,500 lines of Java, most of it error handling and account code that collapses in Go.
