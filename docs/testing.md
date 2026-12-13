# Testing

`just test` runs `go test -race ./...`. All tests are offline, using `httptest` servers that support `Range`, `ETag` and failure injection (see `transfer/transfer_test.go`). No test touches the network or the real home directory.

Covered: chunked download, resume after a dropped connection (asserts less than the full size is re-served), restart when the remote ETag changes, servers without Range, checksum mismatch, empty files, cancel keeps state, engine end to end, pause/resume, failure reporting, queue persistence.

Upstream comparison tests (brief section 3) are not possible until upstream source or captured behavior fixtures exist, see `blocked.md` B1. Plan: record filename and size resolution cases from the installed DirectHTTP behavior as fixtures.
