# 0011. Accounts in the OS keychain, captchas through a broker

- Status: accepted (2026-12-13)
- Context: The brief requires credentials in the OS keychain, no secrets in logs, and an in-app captcha window instead of a browser extension (ADR 0004 only reserved the idea).
- Decision:
  - `accounts.Manager` keeps only metadata (id, host, username, created) in `accounts.json`. Passwords live in the OS keychain through `go-keyring` (Secret Service on Linux, Keychain on macOS, Credential Manager on Windows). The API never returns passwords. Plugins read credentials through `plugin.CredentialsFor(ctx, host)`, and DirectHTTP uses a stored account to answer a Basic auth challenge.
  - `captcha.Broker` holds pending challenges. A plugin calls `captcha.Solve(ctx, Challenge{...})` from `Resolve`/`Link`, which blocks until the user answers or skips in the UI dialog, or the context ends. The engine relays broker events (`captcha` events) to every UI. Skipping fails the link with a clear message, "Later" keeps the challenge pending and a status bar link reopens it.
  - Tests use `accounts.MemoryStore`; production uses the keyring; `GODL_SECRETS=memory` selects the memory store for demos and web mode experiments.
- Alternatives: a config file with obfuscated passwords (rejected, insecure), a browser extension for captchas (what upstream did).
- Consequences: image and text captchas work end to end. reCAPTCHA and hCaptcha need an embedded page and are not done yet; the challenge type is a string so they can be added without changing the broker. On systems without a Secret Service the add-account call fails with a clear error instead of falling back to plaintext.
