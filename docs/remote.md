# Remote access

Settings, Remote. Off by default.

- When enabled, goDownloader serves its UI and API on `127.0.0.1:9667` (port configurable). With "Allow other devices on my network" it listens on all interfaces. The traffic is plain HTTP: use your VPN, Tailscale or an HTTPS reverse proxy outside a network you trust.
- Every request needs the access token. Only the SHA-256 of the token is stored (in the system keychain), the token is shown once when you create it, and creating a new one invalidates the old one. The browser logs in by opening `http://host:port/?token=...`, which sets an HttpOnly, SameSite=Strict cookie and redirects to a clean address.
- Remote clients can never change programs (hooks) or notification targets (see `automation.md`).
- The UI adapts to phone widths (fewer columns, stacked panels).

## Scripting API
All with `Authorization: Bearer <token>`:

| Request | Result |
|---|---|
| `GET /api/v1/status` | `{version, running, speed, total, downloading, finished, failed}` |
| `GET /api/v1/links` | every link with state, progress and speed |
| `POST /api/v1/links` `{"urls": [...], "text": "...", "package": "...", "comment": "...", "start": true}` | adds the links, optionally starts them, returns `{"added": [...]}` |
| `POST /api/v1/start`, `POST /api/v1/stop` | start or stop all downloads |

The full RPC used by the UI (`POST /api/<Method>`) is also available behind the same token.
