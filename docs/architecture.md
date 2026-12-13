# Architecture

```
cmd/godl  ---->  engine  <----  app.Service  <----  cmd/godownloader (Wails window)
                   |
                   +--> plugin (interface, registry) <-- plugins/*
                   +--> transfer (HTTP, ranges, resume)
```

- `engine`: `Engine` owns a `Queue` of `Package`s holding `Link`s. `Engine.Add(url)` resolves the URL through the plugin registry to a `Resolved` (name, size, direct URL, headers), the scheduler runs up to N downloads, the transfer layer writes the file and emits `Event`s on a channel. State changes are published only through events, so a UI or CLI can render them.
- `plugin`: `Hoster` interface (match, resolve, optional account login), registry keyed by compiled URL regex. See `plugins.md`.
- `transfer`: resumable chunked HTTP, see ADR 0005.
- Data flow: URL -> `plugin.Registry.Find` -> `Hoster.Resolve` -> `transfer.Download` -> `.part` -> verify -> rename -> `EventFinished`.
- Persistence: queue snapshot as JSON in the user config dir (`os.UserConfigDir()/godownloader`). Credentials will go to the OS keychain, never to this file.

## UI shell (done: first slice)
- `app/service.go`: `Service` is the only object bound to the frontend. It owns the engine, forwards engine events as the Wails event `link` (payload `{Kind, Link}`), and exposes `Add(text)`, `Links()`, `Pause`, `Resume`, `Remove`, `About()`. State file: `<user config dir>/godownloader/queue.json`. Download dir: `~/Downloads`, override with env `GODL_DIR`.
- `app/frontend/`: see ADR 0007. Tabs mirror upstream (Downloads, LinkGrabber, Captchas, Settings, Log), only Downloads works. Theme: replace `theme.css` only.
- Root package `godownloader` (`about.go`) embeds `DISCLAIMER.md` for the About dialog.
- `cmd/godownloader` needs CGO, GTK and WebKitGTK on Linux. `cmd/godl` is pure Go and cross-compiles.
