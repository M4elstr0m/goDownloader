# Hoster liveness check

Checked on 2026-12-14 for the 596 hoster classes that had no plugin of ours then (first three domains of each class: DNS lookup, then an HTTPS and an HTTP request with a plain browser identity). A site that answers is only "alive": its flow can still have changed since the original plugin was written. Dead and parked classes are not worth porting.

| Result | Classes |
|---|---|
| Alive | 561 |
| Dead (no DNS, refused, timeout or error) | 30 |
| Parked or for sale | 5 |

## Dead

| Class | Domain | Result |
|---|---|---|
| AnimeggOrg | animegg.org | TimeoutError |
| BiguzNet | biguz.net | http 428 |
| BundestagDe | bundestag.de | http 400 |
| EPornerCom | eporner.com | URLError |
| FShareVn | fshare.vn | http 413 |
| FaceBookComVideos | facebook.com | http 400 |
| File4GoCom | file4go.net | no dns |
| FileHippoCom | filehippo.com | http 412 |
| FileImCom | fileim.com | no dns |
| FirefileCc | firefile.cc | URLError |
| GfyCatCom | gfycat.com | no dns |
| HqqTv | hqq.tv | URLError |
| HyperFileShareCom | hyperfileshare.com | URLError |
| IncstflixCom | incestflix.com | no dns |
| MediadeliveryNet | mediadelivery.net | no dns |
| MultiVipNet | multivip.net | URLError |
| OmfoSpace | 365file.me | no dns |
| OneHundretSixteenPanXyz | 116pan.com | no dns |
| PlaymateTo | playmate.to | http 525 |
| PluginForCaptchaSolverNineKw | 9kw.eu | URLError |
| PobierzBiz | pobierz.biz | URLError |
| SaintTo | saint.to | no dns |
| Top4topIo | top4top.io | URLError |
| TurboviplayCom | emturbovid.com | URLError |
| UpcloudsTo | upclouds.to | TimeoutError |
| VideoBoxCom | videobox.com | URLError |
| VideoHaberturkCom | video.haberturk.com | no dns |
| VizeyCo | vizey.co | URLError |
| XporniumNet | xpornium.net | URLError |
| YourfilestoreCom | yourfilestore.com | no dns |

## Parked or for sale

| Class | Domain |
|---|---|
| BiqleRu | biqle.ru |
| DuFileCom | dufile.com |
| FileFactory | filefactory.com |
| PluginForCaptchaSolverTwoCaptcha | 2captcha.com |
| SnotrCom | snotr.com |

Sites that answered with an error such as 400 or 413 to this simple request (for example Facebook, Bundestag) are listed as dead above only because the probe was refused; they are not necessarily gone.
