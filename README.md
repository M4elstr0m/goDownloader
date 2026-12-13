# goDownloader

A Go and Wails v3 download manager inspired by JDownloader2. Work in progress.

Today: a desktop UI laid out like the original (menus, toolbar, Downloads and LinkGrabber tabs, packages, Settings tab), resumable multi-connection downloads, an in-app captcha window, keychain-backed accounts, a CLI, and plugins for direct links, directory indexes, Pixeldrain, Dropbox, archive.org, MediaFire and Google Drive. Dark by default, with CSS themes you can add yourself (`docs/themes.md`). Everything user-visible is covered by automated tests, including a headless browser driving the real UI (`just test`).

**Unofficial.** goDownloader is not affiliated with, endorsed by or connected to AppWork GmbH or JDownloader. "JDownloader" is a trademark of its owners and is not used as our branding.

License: GPLv3 (see `LICENSE` when added), plus the supplement in [DISCLAIMER.md](DISCLAIMER.md). A lawyer should review the disclaimer before a wide release.

Status and next steps: [docs/progress.md](docs/progress.md). Design: [docs/architecture.md](docs/architecture.md).

```
just build            # bin/godl (CLI) and bin/godownloader (desktop UI)
just test             # unit, integration and browser-driven UI tests
just dev              # run the desktop UI
./bin/godownloader -web 127.0.0.1:8080   # same UI in a browser, no window needed
./bin/godl get <url>
```
