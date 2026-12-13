# Architecture

```
cmd/godl  ---->  engine  <----  app (Wails, later)
                   |
                   +--> plugin (interface, registry) <-- plugins/*
                   +--> transfer (HTTP, ranges, resume)
```

- `engine`: `Engine` owns a `Queue` of `Package`s holding `Link`s. `Engine.Add(url)` resolves the URL through the plugin registry to a `Resolved` (name, size, direct URL, headers), the scheduler runs up to N downloads, the transfer layer writes the file and emits `Event`s on a channel. State changes are published only through events, so a UI or CLI can render them.
- `plugin`: `Hoster` interface (match, resolve, optional account login), registry keyed by compiled URL regex. See `plugins.md`.
- `transfer`: resumable chunked HTTP, see ADR 0005.
- Data flow: URL -> `plugin.Registry.Find` -> `Hoster.Resolve` -> `transfer.Download` -> `.part` -> verify -> rename -> `EventFinished`.
- Persistence: queue snapshot as JSON in the user config dir (`os.UserConfigDir()/godownloader`). Credentials will go to the OS keychain, never to this file.
