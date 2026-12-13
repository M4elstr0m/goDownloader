# Upstream map (JDownloader2)

Source of data: the compiled install found at `~/.jd` (build revision 50639, built 2026-08-27). The upstream source tree (SVN) was not available locally and could not be fetched, see `blocked.md`. Sizes below are compiled class bytes (uncompressed), a rough proxy for source size, not line counts. Rule of thumb: 1 KB of class bytes is about 20 to 30 lines of Java.

## Core modules (Core.jar, 6388 classes, about 19 MB)

| Upstream package | Classes | Size | Role | Port status | Target |
|---|---|---|---|---|---|
| `org/jdownloader/plugins` (components) | 1753 | 3.9 MB | Shared plugin base classes (XFileShare, YetiShare, etc.) | not started | `internal/plugin/...` helpers |
| `org/jdownloader/gui` | 1268 | 3.8 MB | Swing UI (views, menus, tray, toolbar) | not started | Wails frontend |
| `org/jdownloader/api` | 407 | 1.3 MB | Local JSON API, MyJDownloader, JD Anywhere | not started | later, after parity |
| `org/jdownloader/captcha` | 336 | 1.1 MB | Captcha challenges, solvers, solver chain | not started | `internal/captcha`, in-app solver window |
| `org/jdownloader/controlling` | 420 | 1.1 MB | Packagizer, link filter, hoster rules, ffmpeg, context menus | not started | `engine/packagizer`, `engine/filter` |
| `jd/controlling/downloadcontroller` | 226 | 0.7 MB | Download queue, scheduling, per-host limits, account selection | in progress (minimal) | `engine/queue` |
| `jd/controlling/reconnect` | 206 | 0.7 MB | Router reconnect plugins | excluded for now | see `excluded.md` |
| `jd/controlling/linkcollector` | 101 | 0.35 MB | Linkgrabber | not started | `engine/grabber` |
| `jd/controlling/linkcrawler` | 90 | 0.33 MB | Recursive link resolution (decrypters) | not started | `engine/crawler` |
| `jd/plugins/download` + `org/jdownloader/downloader` | 97 | 0.5 MB | HTTP downloader, chunk handling, HLS, DASH, RAF writer | in progress (HTTP, resume) | `engine/transfer` |
| `org/jdownloader/settings` | 138 | 0.3 MB | Config storage (JSON files in `cfg/`) | not started | `engine/config` |
| `jd/controlling/proxy` | 45 | 0.15 MB | Proxy selection and rotation | not started | `engine/proxy` |
| `org/jdownloader/myjdownloader` | 178 | 0.3 MB | Remote service (closed server side) | excluded | see `excluded.md` |
| `jd/controlling/packagecontroller` | 34 | 0.1 MB | Package and link model | in progress (minimal) | `engine/model` |
| `org/jdownloader/extensions` | 30 | 0.1 MB | Extension system (Extraction.jar is the only one shipped) | not started | later |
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
