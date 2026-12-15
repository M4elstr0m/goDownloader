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

// Expansion may also carry Links: URLs that the engine resolves again through the registry
// (depth limited), so a crawler does not need to know which plugin handles what it found.

type Linker interface { // optional: fetch the real download URL right before a download starts
    Link(ctx context.Context, c *http.Client, source *url.URL, r *Resolved) (*Resolved, error)
}
```

Flow: the registry returns the first registered hoster whose `Matches` is true, else the fallback (DirectHTTP). During a grab the engine calls `Expand` (if implemented; `nil, nil` means "not a container"), otherwise `Resolve`. `Resolve` returns name, size and a URL; failures become offline entries in the LinkGrabber with the error text. When a download starts the engine calls `Link` (if implemented) so short-lived URLs are fresh. Plugins are one package each under `plugins/`, with offline `httptest` tests; `plugins/all` registers them. Base URLs are struct fields so tests point plugins at a fake server.

| Plugin | Upstream class | Status |
|---|---|---|
| directhttp | `DirectHTTP` | done: redirects, Content-Disposition, Content-Range size, HTML page rejection, 401, basic auth in URL, Apache/nginx directory index expansion. Missing: cookies, referer rules, HEAD preference, rate limit handling |
| pixeldrain | `PixeldrainCom`, `PixeldrainComFolder` | done for `/u/`, `/api/file/`, `/l/` lists (+`#item=N`). Missing: filesystem links, API key account, captcha/speed limit actions |
| dropbox | `DropboxCom`, `DropBoxComCrawler` | file links (`/s/`, `/sc/`, `/scl/fi/`) and shared folders (`/sh/`, `/scl/fo/`, delivered as one zip through `dl=1`). Missing: browsing a folder as separate files, accounts |
| archive.org | `ArchiveOrg`, `ArchiveOrgCrawler` | done for `/details/<id>` (original files only). Direct `/download/` links go through directhttp. Missing: account, collections, search |
| mediafire | `MediafireCom` | done for `/file/` links: API info and page scraping (`kNO`, `downloadButton`, scrambled URL) at download start. Missing: password files, folders, accounts |
| googledrive | `GoogleDrive` | done for file links: `uc?export=download`, large-file confirm page, quota and virus messages. Missing: folders, Google Docs export, API mode, accounts |
| hls | `GenericM3u8Decrypter` | done for VOD playlists: master picks highest bandwidth, `EXT-X-MAP`, concatenates to `.ts`. Missing: encrypted streams, live, resume, parallel segments, muxing to mp4 |
| gofile | `GofileIo`, `GoFileIoCrawler` | done like upstream: guest token from `POST /accounts`, `X-Website-Token` (SHA-256 of agent, token, 4 hour block and the upstream salt), folder expansion with subfolders (depth 3), fresh token-bound links at download start with the account cookie and referer. Fake API tests pass, but the LIVE service rejected our client (`error-notPremium`), see blocked.md B7: treat as not working. Missing: passwords, premium accounts, our own agent string may be treated differently from upstream's |
| web (fallback with directhttp) | `GenericHTTPDirectoryIndexCrawler` and the generic media crawlers | HTML pages: finds `og:video`/`og:audio`, JSON-LD `contentUrl`, `<video>`/`<audio>`/`<source>`, and bare media URLs in scripts (mp4, webm, mp3, m3u8 and more); every found link is resolved by the plugin that matches it (recursion depth 2), live-tested on a W3Schools page with a CC video. Missing: sites that need JavaScript to build the player |
| bandcamp | `BandCampCom` | done for album and track pages: reads `data-tralbum`, streams `mp3-128` as numbered files. Fake-server tests only, no live test (cannot vouch for the legality of any particular release). Missing: paid downloads, covers, other formats |
| xfilesharing | `XFileSharingProBasic` (202 upstream hosts) | generic engine for the 484 domains listed by the upstream plugins (`plugins/xfs/domains.go`): file info from the page, free flow `download1` then countdown, captcha (image and reCAPTCHA/hCaptcha through the in-app window) and `download2`, link patterns, premium-only and limit messages (temporary). Fake-site tests only; no live site was tried (the sites are mostly file lockers whose files I cannot vouch for). Missing: passwords, premium accounts, official video download pages, `embed-` stream extraction beyond `sources` |
| yetishare | `YetiShareCore` (49 upstream hosts) | generic engine for the 66 domains in `plugins/xfs/yeti_domains.go`: continue link (`dlTimer`, `x-data`, `.download-timer`, `pt=` links), `submitted` form with captcha, `download_token` or `/files/` links. Fake-site tests only. Missing: the API mode, accounts |
| paste | `AbstractPastebinCrawler` and friends | pastebin.com, rentry, paste.ee, hastebin, controlc, justpaste.it, pastes.io: fetches the raw text and resolves every link in it through the matching plugin. Fake-server tests only |
| kvs | `KernelVideoSharingComV2` (87 upstream hosts) | 262 domains from the upstream host lists, page parsing for qualities (`*_text` pairs, `sources`, `function/0/` URLs), license-code URL decryption ported from upstream and checked against vectors produced by running the upstream Java code, best quality wins, HLS and mp4. Fake-page tests only, no live site tried |
| flashvars | video pages with an age gate | Player pages that set an age cookie and describe their streams in a `flashvars` script object: the cookie is sent, the object is parsed, progressive mp4 qualities are read from the stream list endpoint, HLS is the fallback, best quality wins and every quality can be chosen. Fake-page tests only, no live site tried |
| web (links of known hosters) | generic decrypters | any page: media tags, iframes (kept only when a plugin resolves them), and links or plain-text URLs that a specific plugin handles are followed (two levels). Covers decrypters that only collect hoster links from a page; does not cover sites that hide links behind forms, captchas or scripts |
| recipes | about 150 single-site classes (shorteners, image and video sites, folder pages, PeerTube with 2,029 instances, Wallhaven, Streamable, media.ccc.de) | Data-driven flows in `plugins/recipe/recipes.json`, one fixture test per recipe, see ADR 0016. Wallhaven, Streamable, media.ccc.de and PeerTube are also tested against the live sites (`just test-live`); the others only against fixtures. |
| 1fichier | `OneFichierCom` | Link check through `check_links.pl`, free flow (form post, wait and slot errors as temporary errors), API token from the Account Manager. Fake site only. |
| debrid | `RealDebridCom`, `AllDebridCom`, `PremiumizeMe` | API token from the Account Manager, host lists cached for an hour, tested against fake servers only. |
| nzb | `GenericNZBDecrypter`, `UseNet` (26 provider classes) | NZB links (`.nzb`): file list from the XML, NNTP download with login from the Account Manager (server in Settings, Usenet), several connections, yEnc decoding with CRC check, sparse writes by part offset. Tested against a fake news server; no live provider (needs a paid account). Missing: par2 repair, resume of a half-finished file (restarts), NNTP over proxies |
| ftp | `Ftp` | done: anonymous and user:password in the URL or Account Manager, EPSV with PASV fallback, SIZE, resume with REST, live-tested on ftp.gnu.org including stop and resume. Missing: FTPS, directories, active mode |
| youtube | `YoutubeHelper`, `YoutubeDashV2` | done (single videos, no live/OTF/DRM; playlists not yet) |
| mega | `MegaNz` | file links (`/file/ID#KEY` and `#!ID!KEY`): API lookup, attribute decryption, AES-CTR streaming decryption, resume at 16-byte block boundaries, error codes. Tested against a self-encrypted fixture. Missing: folders, the MAC integrity check (not implemented because I could not verify it against the real service), live test (no public file I can vouch for) |
| imgur | `ImgurComHoster` | posts (og:video, else og:image, gifv to mp4) without any API key. Albums and galleries through the keyless `album_images/hit.json` and `ajaxalbums` listings (live check: the endpoint answers JSON, unknown ids give a clean 404 error). Direct `i.imgur.com` links work through directhttp. Fake tests only |
| reddit | `RedditCom` | not possible anonymously: Reddit answers 403 to unauthenticated API and page requests, an app registration or login is required (blocked.md B9) |
| twitter | `TwitterCom` | not done on purpose (blocked.md B9) |
| pinterest | `PinterestCom`, `PinterestComDecrypter`, `PinterestComShorturl` | single pins (pinterest.* and pin.it): the original image or the biggest mp4 (HLS if there is no mp4), plus a `.txt` with title, description, author, original poster, board, link, date, saves, repins, reactions and comment count. Read from the pin page itself, no private API. Not done: boards, idea pins, the text of comments (only Pinterest's private API serves it). Live-tested: an image pin, a video pin (also read from the schema.org snippets that newer pages carry) and an mp4 download |
| vimeo | `VimeoCom` | public player config: largest progressive file, else the default CDN HLS stream, privacy hash support. Fake tests, config shape checked live on one public video (metadata only) |
| (rest) | see `upstream-map.md` | not started |

Nexus Mods (`plugins/nexusmods`): mod pages list their files through the official API, `nxm://` links work for free accounts. Needs the API key in the Account Manager (host `nexusmods.com`, key in the password field). Tested against a fake API only.

Metalink (`plugins/metalink`): `.meta4` and `.metalink` files (Metalink 3 and 4) expand into their files, using the mirror with the best priority and the strongest checksum listed. The downloader verifies md5, sha1, sha256 and sha512 (`Link.Hash`, `sha256:...`); a mismatch deletes the file and fails the link.

Feeds: Settings, Feeds watches RSS and Atom feeds (`feeds/`, `app/feeds.go`). The first check only remembers existing items. Seen items are kept in `<config>/feeds-seen.json`.

Premium and API hosters (tested against fake APIs only, they need an account to try for real):
- Rapidgator (`plugins/rapidgator`, upstream `RapidGatorNet`): official API v2. Add your account (host `rapidgator.net`, e-mail and password) to the Account Manager. Link check and download address come from `user/login`, `file/info` and `file/download`; the session is reused for 20 minutes and renewed once when rejected; the MD5 of the file is verified. Free downloads need a captcha and a wait and are not supported.
- Nitroflare (`plugins/nitroflare`, upstream `NitroFlareCom`): link checks use the public `getFileInfo` API without an account (name, size, MD5). Downloads use `getDownloadLink` with your premium key (host `nitroflare.com`, user name, the key in the password field).
- upload.ee (recipe `UploadEe`): free download without captcha.
- Keep2Share family (`plugins/k2s`, upstream `K2SApi`: keep2share, k2s, fileboom, tezfiles, publish2): API v2 with your premium account in the Account Manager (host = the site you use, for example `k2s.cc`). File info (name, size, MD5) needs no account. Free downloads work too: the picture captcha opens in the captcha window, the plugin waits the time the service asks for, then downloads.

Torrents (`plugins/torrent`, library `anacrolix/torrent`): magnet links and `.torrent` addresses. Paste them like any link; the LinkGrabber lists one link per file of the torrent (so you can pick files), and each file is downloaded, verified by the torrent's piece hashes and copied to the download folder. Partial data lives in the user cache folder and is dropped when the last file is done. Nothing is seeded after the download, and no router port is opened (UPnP port mapping is off).
Privacy: peers and trackers see your address. With "Only use this interface" set (Settings, Privacy) the torrent client binds its listen sockets, DHT, UDP trackers, tracker and peer connections to that interface's address, and it refuses to start when the interface is down. The test `TestOutgoingConnectionsUseTheBoundAddress` checks with a local seeder that the peer connection really comes from the bound address. Without a bound interface nothing hides your address, use a VPN. The download speed limit does not apply to torrents.

More recipes: filebin.net (zip of a bin), directupload.net and .eu.
