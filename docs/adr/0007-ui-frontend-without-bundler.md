# 0007. Plain HTML/CSS/JS frontend, no bundler for now

- Status: accepted (2026-12-13)
- Context: Wails v3 serves its runtime at `/wails/runtime.js`, and bound Go methods can be called with `Call.ByName("<go pkg path>.<Type>.<Method>")`. The brief wants a web frontend and one replaceable theme file.
- Decision: `app/frontend/` holds `index.html`, `theme.css` (only CSS variables: color, space, radius, font, sizes), `style.css` (layout, uses only variables) and `app.js` (ES module). Go state changes reach the UI as `link` events, commands go through the `app.Service` bindings. No npm, no Vite, no generated bindings.
- Alternatives: Vite and TypeScript with generated bindings (adds Node toolchain and a lockfile to audit, can be adopted later when the UI grows), a framework such as Svelte.
- Consequences: zero JS dependencies and licenses to track. Bindings are called by string name, so a rename in Go breaks the UI silently; `app/service_test.go` covers the Go side only. Revisit when the UI outgrows one file.
