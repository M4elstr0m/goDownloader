<!-- markdownlint-disable MD033 -->
<!-- markdownlint-disable MD041 -->

## <h1 align="center">⬇️ goDownloader</h1>

<p align="center">A fast, scriptable download manager in Go, laid out like the one you already know 🐹</p>

<div align="center">

![Stars Badge](https://img.shields.io/github/stars/M4elstr0m/goDownloader?style=flat&color=yellow&label=Stars)
![License Badge](https://img.shields.io/badge/License-AGPLv3-lightgrey)
![Go Badge](https://img.shields.io/badge/Go-1.27-blue)
![Platform Badge](https://img.shields.io/badge/Platform-Linux_first-red)

<img width="100%" alt="Downloads tab" src="docs/img/downloads.png" />

</div>

---

## <p align="center">Please [star](https://github.com/M4elstr0m/goDownloader/stargazers) this repository if you find it useful ⭐</p>

<h6>

**goDownloader** is a Go and [Wails v3](https://wails.io/) download manager inspired by JDownloader2: same layout, same flow (paste links, check them in the LinkGrabber, start them from Downloads), with a small engine you can also drive from the command line.

</h6>

> [!warning]
> This project is for educational purposes only and is **unofficial**. It is not affiliated with, endorsed by or connected to AppWork GmbH or JDownloader. "JDownloader" is a trademark of its owners and is not used as our branding.
>
> You are responsible for following the laws that apply to you and the terms of every site you use it with. Read the [DISCLAIMER](DISCLAIMER.md). It is provided as is, use it at your own risk.

## 📦 Installation

Download the [latest release](https://github.com/M4elstr0m/goDownloader/releases/latest) for your system from the [releases tab](https://github.com/M4elstr0m/goDownloader/releases), and check the changelog to see what is new.

Unpack it, then either run `godownloader` directly or run `./install.sh` (Linux, macOS) to put it in `~/.local/bin` with a launcher entry. Windows has `install.ps1`.

Linux needs GTK 4 and WebKitGTK 6 installed (Windows 11 and macOS need nothing extra; Windows 10 needs the WebView2 runtime). To build it yourself you only need Go and `just`, no C compiler and no development packages:

```
just build            # bin/godownloader (window, command line and web UI in one program)
just dev              # run the desktop UI
```

## 📚 Usage

1. Press `Ctrl+L` (or the **Add New Links** button) and paste your links. Pages, NZB files and `.crawljob` files work too.
2. Check them in the **Links** tab, then **Start all Downloads**.
3. Follow them in **Downloads**. Right-click anything for the full menu (priority, rename, open folder, auto shutdown after downloads, and more).

The same UI is available in a browser, no window needed:

```
./bin/godownloader -web 127.0.0.1:8080     # prints a link with an access token
./bin/godownloader get <url>               # command line
```

<div align="center">

| | |
| :---: | :---: |
| <img width="100%" alt="Downloads" src="docs/img/downloads.png" /> | <img width="100%" alt="Links" src="docs/img/links.png" /> |
| <img width="100%" alt="Add links dialog" src="docs/img/add-links.png" /> | <img width="100%" alt="Settings" src="docs/img/settings.png" /> |

<img width="60%" alt="Network dashboard" src="docs/img/network.png" />

</div>

## 🎨 Themes

Eight built-in themes, each with its own animation and a WCAG AA contrast test. Switch them live in Settings, User Interface, or write your own in plain CSS ([docs/themes.md](docs/themes.md)).

<div align="center">

| | |
| :---: | :---: |
| **Dark** <br> <img width="100%" alt="Dark theme" src="docs/img/themes/theme-dark.png" /> | **Classic Light** <br> <img width="100%" alt="Classic Light theme" src="docs/img/themes/theme-light.png" /> |
| **Netwatch** <br> <img width="100%" alt="Netwatch theme" src="docs/img/themes/theme-netwatch.png" /> | **Arasaka** <br> <img width="100%" alt="Arasaka theme" src="docs/img/themes/theme-arasaka.png" /> |
| **ctOS** <br> <img width="100%" alt="ctOS theme" src="docs/img/themes/theme-ctos.png" /> | **Cyberpunk** <br> <img width="100%" alt="Cyberpunk theme" src="docs/img/themes/theme-cyberpunk.png" /> |
| **Obsidian** <br> <img width="100%" alt="Obsidian theme" src="docs/img/themes/theme-obsidian.png" /> | **Glass** (see-through window) <br> <img width="100%" alt="Glass theme" src="docs/img/themes/theme-glass.png" /> |

</div>

## 🧩 Features

- Resumable downloads with several connections per file, speed limit, per-host limits, queue priorities and schedules
- Packages, filters and a packagizer to sort links into folders
- Pinterest pins (image or video) with a text file of the author, board, counts and more
- Many hosters through plugins and data-driven recipes, media pages with a choice of video, audio, thumbnail and subtitle files (YouTube natively, other video sites through your own yt-dlp, [docs/media.md](docs/media.md)), direct links, directory listings, NZB (Usenet), FTP, magnet links and torrents
- Accounts kept in your system keychain, never in a file
- In-app captcha window, plus optional solving services (2Captcha, RuCaptcha, Anti-Captcha, CapMonster, Tesseract)
- Click'n'Load, clipboard monitor, watch folder, RSS and Atom feed watcher, Metalink files, md5, sha1, sha256 and sha512 verification
- Archive extraction (zip, tar, 7z, rar) with a password list, PAR2 verification
- Router reconnect (UPnP or your own command), proxy support with per-host rules
- Privacy: bind all downloads to your VPN interface with a kill switch, DNS over HTTPS, user agent per host ([docs/privacy.md](docs/privacy.md))
- Password encryption of single files or a whole package (age format, opens with the standard `age` tool), before or after the download, plus `godownloader encrypt` and `decrypt` on the command line ([docs/security.md](docs/security.md))
- Close to tray, keep the machine awake while downloading, auto shutdown or sleep when the queue is done
- Self-update from this repository's releases, with a popup that offers the upgrade whenever a newer version exists
- Eight themes (Dark, Classic Light, Netwatch, Arasaka, ctOS, Cyberpunk, Obsidian and a frosted-glass Glass), all animated and WCAG AA contrast checked by a test, plus your own CSS themes ([docs/themes.md](docs/themes.md)). The window uses its own title bar on every theme
- Network dashboard: live tiles with sparklines, speed per download and per host, open connections, queue breakdown, running downloads with ETA, bandwidth left on your line, 7 to 90 day history per host, hover tooltips and a speed test with the official Speedtest CLI by Ookla when you have it installed ([docs/network.md](docs/network.md))
- Translations in simple JSON files, English, French, Spanish, Portuguese, Chinese, Russian and German included ([docs/i18n.md](docs/i18n.md)), sizes shown in bytes or octets
- Automation: run a program or send a Discord, Telegram, ntfy or webhook message when downloads finish ([docs/automation.md](docs/automation.md), desktop only, no shell, pinned binary), remote access with a token and a phone-friendly UI plus a small REST API ([docs/remote.md](docs/remote.md))
- Tray: click to show or hide the window, right-click for a speed limit field
- Every UI feature is covered by an automated test, including a headless browser that drives the real interface

## 🛠️ Settings

<details>
<summary><h3>Downloads</h3></summary>

Download folder, parallel downloads, connections per file, speed limit, what to do when a file exists, and when finished links are removed.

</details>

<details>
<summary><h3>Accounts</h3></summary>

Add a premium account or an API token per host in the Account Manager. Secrets go to the system keychain.

</details>

<details>
<summary><h3>Updates and tray</h3></summary>

Check for updates on start, install them automatically (off by default), and choose if closing the window hides the app in the tray.

</details>

<details>
<summary><h3>Reconnect and proxy</h3></summary>

Reconnect through UPnP or a command of your own, and use the system proxy, none, or a custom one with a bypass list.

</details>

## 🖥️ Platforms

Linux is the first-class target and the only one tested end to end. Windows builds are produced but have not been run yet, macOS ships the command line tool only for now.

## 🗺️ Roadmap

See [docs/progress.md](docs/progress.md) for the current state and [docs/gap-analysis.md](docs/gap-analysis.md) for what is left compared to the original.

- [x] Engine, CLI and desktop UI laid out like the original
- [x] Plugins, recipes, accounts, captcha, Click'n'Load, scheduler
- [x] Self-update, tray, themes, custom title bar
- [ ] More hosters
- [ ] Windows and macOS desktop builds tested on real machines
- [ ] DLC, CCF and RSDF containers, event scripter, translations

## 🤝 Contributing

Contributions are welcome, read [CONTRIBUTING.md](CONTRIBUTING.md) first. Security issues: see [docs/security.md](docs/security.md).

## 🗒️ Credits

[JDownloader2](https://jdownloader.org/): the app this project learns from, rewritten from scratch in Go<br>
[The Wails Project](https://wails.io/): the most cool way to build cool UIs in Go<br>
[Lucide](https://lucide.dev/): the icons<br>
Go gopher artwork by Renee French, CC BY 3.0<br>
<br>
Third-party details are in [docs/licenses.md](docs/licenses.md) and [NOTICE.md](NOTICE.md).

License: AGPLv3 (see [LICENSE](LICENSE)). Anyone who reuses or modifies this code, including as a network service, must publish their version under the same license, plus the supplement in [DISCLAIMER.md](DISCLAIMER.md).

<div align="center"><b>By the power of Go.</b></div>
