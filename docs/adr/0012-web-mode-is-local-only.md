# 0012. Web mode is loopback-only and CSRF-hardened

- Status: accepted (2026-12-13)
- Context: `godownloader -web` (ADR 0009) exposes an API that can write files and use stored credentials. The brief forbids exposing the user's machine to needless risk.
- Decision: The server refuses to start on a non-loopback address unless `GODL_ALLOW_REMOTE=1`. Every request must carry a loopback `Host` (blocks DNS rebinding), a same-origin `Origin` when present, and POSTs must be `application/json` (forces a CORS preflight for cross-site pages). Passwords are never returned by any API. There is no login; remote use is the operator's responsibility.
- Alternatives: token authentication (good next step if remote use is wanted), no restrictions (rejected).
- Consequences: a local browser or the tests work out of the box; remote access needs an explicit opt-in and, ideally, a reverse proxy with authentication.
