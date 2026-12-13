# Plugins

```go
type Hoster interface {
    Name() string
    Matches(u *url.URL) bool
    Resolve(ctx context.Context, c *http.Client, u *url.URL) (*Resolved, error)
}

type Expander interface { // optional: containers (folders, lists, index pages)
    Expand(ctx context.Context, c *http.Client, u *url.URL) (*Expansion, error)
}

type Downloader interface { // optional: plugin does the transfer itself (HLS)
    Download(ctx, c, r *Resolved, dest string, limiter *transfer.Limiter, progress func(done, total int64)) error
}

type Linker interface { // optional: fetch the real download URL right before a download starts
    Link(ctx context.Context, c *http.Client, source *url.URL, r *Resolved) (*Resolved, error)
}
```

Flow: the registry returns the first registered hoster whose `Matches` is true, else the fallback (DirectHTTP). During a grab the engine calls `Expand` (if implemented; `nil, nil` means "not a container"), otherwise `Resolve`. `Resolve` returns name, size and a URL; failures become offline entries in the LinkGrabber with the error text. When a download starts the engine calls `Link` (if implemented) so short-lived URLs are fresh. Plugins are one package each under `plugins/`, with offline `httptest` tests; `plugins/all` registers them. Base URLs are struct fields so tests point plugins at a fake server.

| Plugin | Upstream class | Status |
|---|---|---|
| directhttp | `DirectHTTP` | done: redirects, Content-Disposition, Content-Range size, HTML page rejection, 401, basic auth in URL, Apache/nginx directory index expansion. Missing: cookies, referer rules, HEAD preference, rate limit handling |
| pixeldrain | `PixeldrainCom`, `PixeldrainComFolder` | done for `/u/`, `/api/file/`, `/l/` lists (+`#item=N`). Missing: filesystem links, API key account, captcha/speed limit actions |
| dropbox | `DropboxCom` | done for `/s/` and `/scl/fi/` file links (forces `dl=1`). Missing: folders (`/sh/`), accounts |
| archive.org | `ArchiveOrg`, `ArchiveOrgCrawler` | done for `/details/<id>` (original files only). Direct `/download/` links go through directhttp. Missing: account, collections, search |
| mediafire | `MediafireCom` | done for `/file/` links: API info and page scraping (`kNO`, `downloadButton`, scrambled URL) at download start. Missing: password files, folders, accounts |
| googledrive | `GoogleDrive` | done for file links: `uc?export=download`, large-file confirm page, quota and virus messages. Missing: folders, Google Docs export, API mode, accounts |
| hls | `GenericM3u8Decrypter` | done for VOD playlists: master picks highest bandwidth, `EXT-X-MAP`, concatenates to `.ts`. Missing: encrypted streams, live, resume, parallel segments, muxing to mp4 |
| youtube | `YoutubeDashV2` | not started |
| mega | `MegaNz` | not started |
| imgur | `ImgurComHoster` | not started |
| reddit | `RedditCom` | not started |
| twitter | `TwitterCom` | not started |
| vimeo | `VimeoCom` | not started |
| (rest) | see `upstream-map.md` | not started |
