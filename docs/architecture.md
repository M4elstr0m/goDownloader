# Architecture

```
cli  ---->  engine  <----  app.Service  <----  cmd/godownloader (Wails window)
   \_____________________________________/ both live in the one `godownloader` program
                   |
                   +--> plugin (interface, registry) <-- plugins/*
                   +--> transfer (HTTP, ranges, resume)
```

- `engine`: `Engine` owns a `Queue` of `Package`s holding `Link`s. `Engine.Add(url)` resolves the URL through the plugin registry to a `Resolved` (name, size, direct URL, headers), the scheduler runs up to N downloads, the transfer layer writes the file and emits `Event`s on a channel. State changes are published only through events, so a UI or CLI can render them.
- `plugin`: `Hoster` interface (match, resolve, optional account login), registry keyed by compiled URL regex. See `plugins.md`.
- `transfer`: resumable chunked HTTP, see ADR 0005.
- Data flow: URL -> `plugin.Registry.Find` -> `Hoster.Resolve` -> `transfer.Download` -> `.part` -> verify -> rename -> `EventFinished`.
- Persistence: queue snapshot as JSON in the user config dir (`os.UserConfigDir()/godownloader`). Credentials will go to the OS keychain, never to this file.

## Packages

| Package | Role |
|---|---|
| `transfer` | Resumable chunked HTTP download, rate limiter. No knowledge of plugins or UI. |
| `plugin` | `Hoster`, optional `Expander` and `Linker`, registry, credential and filename helpers. |
| `plugins/*` | One package per hoster, `plugins/all` builds the default registry. |
| `captcha` | Broker that turns plugin captcha requests into UI challenges. |
| `accounts` | Account metadata plus keychain-backed secrets. |
| `engine` | Link model (packages), grab stage, queue, scheduler, settings, persistence, event stream. |
| `app` | `Service`: the only API the frontend sees. Also an HTTP/SSE adapter (`Handler`) used by web mode and tests. |
| `cli` | `godownloader get` and `godownloader version`. |
| `cmd/godownloader` | Wails window, or `-web <addr>` to serve the same UI over HTTP. |
| `ui_test` | Headless Chromium tests of the real frontend against the real Go service. |

## Data flow

```
paste text -> engine.ExtractLinks -> Grab (resolve or expand per URL, in parallel)
  -> LinkGrabber list (state grabbed; offline entries keep the error)
  -> Commit (to download list) / Start all
  -> worker: Linker.Link (fresh URL, may ask a captcha) -> transfer.Download
  -> events (added, state, progress, order, settings, captcha, removed) -> UI
```

State lives in the engine; the UI is a pure view fed by `reload()` plus events. Settings carry a revision number so late events never overwrite newer state.

## UI shell
- `app/service.go`: `Service` is the only object bound to the frontend. It owns the engine, forwards engine events as the Wails event `link` (payload `{Kind, Link}`), and exposes `Add(text)`, `Links()`, `Pause`, `Resume`, `Remove`, `About()`. State file: `<user config dir>/godownloader/queue.json`. Download dir: `~/Downloads`, override with env `GODL_DIR`.
- `app/frontend/`: see ADR 0007. Tabs: Downloads, Links (the LinkGrabber of the original) and a closable Settings tab (General, Account Manager). The layout was matched to screenshots of the real app (ADR 0010). Theme: replace `theme.css` only.
- Root package `godownloader` (`about.go`) embeds `DISCLAIMER.md` for the About dialog.
- Everything is built with `CGO_ENABLED=0 -tags purego`: Wails 3.1 loads GTK 4 and WebKitGTK 6 at run time on Linux (and uses purego on macOS, plain Windows APIs on Windows), so no C compiler or development packages are needed and every OS and architecture cross-compiles from one machine. The Linux binary needs glibc and the two libraries installed; `get` and `-web` work without them.

## Theming
`app/frontend/theme.css` defines every colour, spacing, radius, font and size as CSS variables (default look matches the upstream light theme). `style.css` only uses those variables. A user theme is any `<config dir>/themes/<name>.css` that overrides some variables; Settings, User Interface selects it (stored as `theme` in `settings.json`) and the UI injects it as `<style id="userTheme">`. To replace the whole look, replace `theme.css` or ship a theme file.

## Concurrency
Goroutines are used where work is independent and waits on the network or disk, always with a bound:
- download chunks (one goroutine per chunk, `transfer`)
- link checks in Grab and Recheck (`forEachLimited`, 8 workers)
- archive extraction (3 workers; archives in one folder stay in order because they may be parts of one set)
- background loops (scheduler, folder watch, clipboard, keep-awake, auto update)
Everything else stays sequential on purpose: captcha service fallback (to avoid paying twice), reconnect, settings writes.

## System bandwidth
`netstats` reads the byte counters of the interface that carries the default route (Linux `/proc/net/dev`, macOS `netstat -ib`, Windows `GetIfTable`, 32 bit counters handled as wrapping). The Network tab polls `Service.NetStats` once a second, turns the counters into rates, and shows goDownloader, other applications (system traffic minus ours) and the free part of the line (`lineSpeedMbit` setting, or the fastest speed seen). Per-application numbers would need elevated privileges, so they are not attempted.

## Removing a download
`Engine.Remove` and `RemoveWithFiles` share one path. The link leaves the list, its per-link state (retries, back-off, pause flag) is dropped, log lines that name its URL or file are removed, any running transfer is cancelled and waited for, then the `.part` file and its `.json` resume data are deleted when the download was not finished (or always, with files), and empty folders are removed up to but never including the download folder. A finished file stays on disk for `Remove` and goes with `RemoveWithFiles`. Aggregate byte counters in the history are kept because they hold no file names.

## Performance notes
Measured with `go test ./engine -bench 5000` (5,000 queued links) and the headless browser tests:
- The queue file is written at most every 250 ms, encoded outside the engine lock, in compact JSON. A state change used to cost 7 ms and 5.7 MB of allocations with the lock held; it now costs about 1.5 microseconds. `Engine.Flush` (called on exit) writes anything pending. The daily history file is coalesced the same way (2 s).
- `find` by id is a map lookup, rebuilt only when links are added or removed (a bulk edit of 5,000 links went from 12 ms to 0.1 ms).
- Progress events skip the notification, automation and keep-awake checks (they only matter when a state changes), and the window repaints progress at most four times a second.
- Tables patch only the rows whose markup changed and are rebuilt only when rows are added, removed, reordered or the header changes.

## Session only statistics
The Network panel keeps its records (peak, record per host, drops, averages), its samples, the per day history and the speed test results in memory only. Nothing is written to disk and everything is gone when the program closes; "Reset records" clears all of it, including the host list, the history and the speed test results (`Service.ResetHistory`, `SpeedtestClear`).

## Keyboard and clipboard
Enter confirms a dialog from any one line field (Ctrl+Enter in the big Add New Links text box, Shift+Enter or a multi line box keeps the new line); the default button of a dialog carries `data-default`. Up, Down, Home and End move the selection in the Downloads and Links tables, with Shift to extend it. Shift or Ctrl with the mouse selects ranges or single rows without starting a text selection. In the Links table the New package button (Ctrl+G) puts the selected links into one package, and rows can be dragged onto a package row. Add New Links fills itself with the links found in the clipboard (read by the program in the desktop window, by the browser in web mode).

## Feedback
`feedback.js` has `toast(message, kind)` (green `ok`, red `err`, shown inside the open dialog so it is never hidden) and `showResult(element, message, kind)` (the `ok-text` class is big, bold, green and starts with a check mark; `error` is red). Every action that finishes with something the user should see uses them. A global `[hidden] { display: none !important }` makes the `hidden` attribute work on every element, including flex rows.
