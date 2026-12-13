# Plugins

```go
type Hoster interface {
    Name() string
    Matches(u *url.URL) bool
    Resolve(ctx context.Context, c *Client, u *url.URL) (*Resolved, error)
}
```

`Resolved` carries file name, size (or -1), the final direct URL, extra request headers, and whether Range is supported. Plugins are ported one at a time, one package each under `plugins/`, with an offline test using `httptest`.

| Plugin | Upstream class | Status |
|---|---|---|
| directhttp | `DirectHTTP` | done for http(s): redirects, Content-Disposition, size. Missing: auth, cookies, referer rules |
| youtube | `YoutubeDashV2` | not started |
| googledrive | `GoogleDrive` | not started |
| mega | `MegaNz` | not started |
| dropbox | `DropboxCom` | not started |
| mediafire | `MediafireCom` | not started |
| imgur | `ImgurComHoster` | not started |
| reddit | `RedditCom` | not started |
| twitter | `TwitterCom` | not started |
| vimeo | `VimeoCom` | not started |
| (rest) | see `upstream-map.md` | not started |
