# Glossary

- **Link**: one downloadable file. Belongs to a **package** (a named group, also a default folder rule).
- **Grab / LinkGrabber**: stage where pasted text is parsed and links are resolved before they join the download list. Offline links stay here with their error.
- **Commit**: move grabbed links to the download list (optionally starting them).
- **Hoster / plugin**: code that knows one site. `Resolve` gets name and size, `Expand` turns a container into many links, `Link` fetches the final URL right before download, `Download` lets a plugin do the transfer itself.
- **Direct URL**: the URL the transfer layer actually requests.
- **Chunk**: one byte range of a file downloaded over its own connection.
- **`.part` / `.part.json`**: partial file and its resume sidecar (ADR 0005).
- **Broker**: the captcha queue between plugins and the UI.
- **Web mode**: `godownloader -web`, the same UI served over loopback HTTP (ADR 0009, 0012).
- **Reference screenshots**: pictures of the real upstream app kept locally in `upstream/refs` for UI parity checks.
