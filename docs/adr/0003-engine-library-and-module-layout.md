# 0003. Headless engine library, CLI and UI separation

- Status: accepted (2026-12-13)
- Context: Brief requires a headless engine with a CLI, separate from the Wails UI.
- Decision: Go module named `godownloader` (rename to the hosting path when publishing). Layout: `engine/` (public library: model, queue, transfer, events), `plugin/` (hoster interface and registry), `plugins/<name>/` (one package per hoster), `cmd/godl` (CLI), `app/` (Wails shell, added later). The UI only talks to the engine through its Go API and event stream, never the reverse.
- Alternatives: everything under `internal/` (blocks reuse as a library), a single package (hard to test).
- Consequences: engine has zero UI dependencies, standard library only to start.
