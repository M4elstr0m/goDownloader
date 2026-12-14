# Limits and decisions

What goDownloader does not do, and why. Old items that were solved are summarised at the end.

## Not implemented on purpose
- **Defeating a site's protection.** Code that unscrambles player signatures (YouTube), lifts tokens out of a site's own web client, fakes another client's identity to get past a rejection, or solves bot checks without a person (Cloudflare Turnstile, invisible captchas) is not written. It breaks whenever the site changes, it is the part sites treat as an access control, and the project does not carry it. Captchas are solved by a person in the app window, or by a solving service the user chose (`captcha/services`).
- **Encrypted HLS and DLC containers** (copy protection schemes), see `excluded.md`.
- **My.JDownloader and other closed services.** A local, token protected API replaces them (`remote.md`).

## What covers those sites anyway
- Sites with fast changing extractors (YouTube, Twitch, TikTok, X, Reddit, Bilibili, Instagram, Facebook, VK, Rumble, Odysee) go through the user's own **yt-dlp** when it is installed (`media.md`).
- Premium hosters use their official APIs with the user's account: Rapidgator, Nitroflare, Keep2Share family, debrid services, 1fichier, Mega, Nexus Mods.
- Hosters whose free download shows a picture captcha work with the in-app captcha window (Keep2Share free download, XFileSharing sites, YetiShare).

## Still open
- **Hoster coverage.** About 1,150 of the 1,796 upstream plugin classes are not covered, almost all single-site hosters, decrypters and premium-only services. `python3 scripts/plugin-coverage.py` lists them. Each one is a recipe (`recipes.md`) or a Go plugin with a fake-site test.
- **Windows and macOS desktop builds** are produced but have never been run on those systems (`release.md`).
- **Real-site tests** exist for HTTP, archive.org, HLS, FTP, a media page and a few recipe sites (`testing.md`); API plugins that need an account are tested against fake servers only.

## Solved earlier
Upstream source checkout (B1), approval gate (B2), transitive licenses (B3, ADR 0008), UI verification (B4, ADR 0009), folder picker (B5), GoFile, Imgur and similar (B7, B8: GoFile needs the user's own account, Imgur works with upstream's public client), Cloudflare challenged recipe sites (B10: fixture tests only).
