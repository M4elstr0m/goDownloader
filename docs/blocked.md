# Limits and decisions

What goDownloader does not do, and why. Old items that were solved are summarised at the end.

## Not implemented on purpose
- **Solving bot checks without a person** (Cloudflare Turnstile, invisible captchas). A person solves them in the app window (`captcha.md`), or a solving service the user chose does (`captcha/services`).
- **Encrypted HLS and DLC containers** (copy protection schemes), see `excluded.md`.
- **My.JDownloader and other closed services.** A local, token protected API replaces them (`remote.md`).

## What covers those sites anyway
- YouTube has its own plugin, ported from the original (`media.md`). Sites with fast changing extractors (Twitch, TikTok, X, Reddit, Bilibili, Instagram, Facebook, VK, Rumble, Odysee) go through the user's own **yt-dlp** when it is installed (`media.md`).
- Premium hosters use their official APIs with the user's account: Rapidgator, Nitroflare, Keep2Share family, debrid services, 1fichier, Mega, Nexus Mods.
- Hosters whose free download shows a picture captcha work with the in-app captcha window (Keep2Share free download, XFileSharing sites, YetiShare).

## Still open
- **Hoster coverage.** About 1,180 of the 1,796 upstream plugin classes are not covered, almost all single-site hosters, decrypters and premium-only services. `python3 scripts/plugin-coverage.py` lists them, `hoster-status.md` says which of the uncovered hosters still answer on the internet (about 560 do, 35 are dead or parked). Each one is a recipe (`recipes.md`) or a Go plugin with a fake-site test.
- **Windows and macOS desktop builds** are produced but have never been run on those systems (`release.md`).
- **Real-site tests** exist for HTTP, archive.org, HLS, FTP, a media page and a few recipe sites (`testing.md`); API plugins that need an account are tested against fake servers only.

## Solved earlier
Upstream source checkout (B1), approval gate (B2), transitive licenses (B3, ADR 0008), UI verification (B4, ADR 0009), folder picker (B5), GoFile, Imgur and similar (B7, B8: GoFile needs the user's own account, Imgur works with upstream's public client), Cloudflare challenged recipe sites (B10: fixture tests only).
