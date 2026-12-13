# Excluded or blocked parts

| Part | Why | Decision |
|---|---|---|
| MyJDownloader remote service | Server side is closed and run by AppWork. | Not ported. A compatible local API may come after parity. |
| JDClosed / JDBrowser (closed revisions in `build.json`) | Not open source. | Not ported. |
| JxBrowser (embedded Chromium for captchas) | Proprietary license. | Replaced by the in-app captcha window, see ADR 0004. |
| Synthetica look and feel, Icons8 icons (paid license) | Commercial licenses, not redistributable. | Not used. We use our own CSS theme and open-licensed icons. |
| Router reconnect plugins (`jd/controlling/reconnect`) | Large, router specific, low value on modern networks. | Deferred. Revisit after parity. |
| Premium account "multihoster" integrations that require partner keys | Need AppWork keys or contracts. | Case by case, recorded here when hit. |
| Anything that defeats DRM or copy protection | Out of scope per project brief. | Never implemented. |
