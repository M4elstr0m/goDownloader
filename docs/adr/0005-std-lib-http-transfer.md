# 0005. Transfer layer uses net/http, Range requests and a `.part` file

- Status: accepted (2026-12-13)
- Context: Need resume and multi-chunk downloads with behavior close to upstream (which writes to `<name>.part` and resumes through HTTP Range).
- Decision: Use `net/http`. Data is written to `<final>.part`, with a small `<final>.part.json` sidecar holding the URL, validators (ETag, Last-Modified), total size and completed chunk ranges. On restart, if validators still match and the server answers 206 to Range, continue, else restart. Chunks write with `WriteAt` to a pre-sized file. Final rename happens only after size (and optional checksum) verification.
- Alternatives: third-party download libs (hide behavior we must match), in-file resume metadata (corrupts the payload).
- Consequences: no dependency, sidecar format is ours (upstream's own resume format is not shared).
