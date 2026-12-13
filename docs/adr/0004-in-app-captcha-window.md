# 0004. Captchas are solved in an in-app window

- Status: accepted (2026-12-13), implementation deferred until after the engine
- Context: Upstream used a browser extension plus JxBrowser (proprietary). The brief wants an in-app, seamless solver.
- Decision: The engine exposes a `captcha.Solver` interface and emits challenge events. The Wails UI provides a solver window (webview) that loads the challenge page and returns the token. No third-party captcha bypass services by default.
- Alternatives: external browser extension (what upstream did), paid solving services.
- Consequences: engine stays testable with a fake solver. Window work waits for the UI milestone.
