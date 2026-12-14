# Media pages and choosing formats

Settings, General: "Media pages: offer every format". When it is off (default) a media page gives one link with the best file that has picture and sound. When it is on, the page gives one link per stream, like the original: files with picture and sound, video only, audio only, thumbnails and subtitles. Each link shows an icon for its kind and the quality in its name (`Title [1080p video only].mp4`). The best file is switched on (the best with sound and picture, or else the best video plus the best audio); everything else is added switched off. Switch on what you want with the right-click menu (Enable) or Start, then start the downloads. Video and audio files are not merged, use ffmpeg for that.

## Where it works
- Vimeo (every progressive quality, or the HLS stream).
- Sites handled by **yt-dlp**, when you have it installed (`yt-dlp` found in PATH): YouTube, Twitch, TikTok, X, Reddit, Bilibili, Instagram, Facebook, VK, Rumble and Odysee. goDownloader asks yt-dlp for the list of files (`--dump-single-json`, the page address after `--`, a small environment, 90 second limit), keeps the plain https files and HLS playlists, and downloads them itself with its own queue, limits, proxy rules and VPN binding. Segmented DASH streams and anything that needs a login are not offered. goDownloader does not contain any code that unscrambles or impersonates a site's player, which is why these sites go through the tool you installed and keep working when the sites change.
- Plugins can offer streams with `plugin.BuildExpansion(title, streams)` and `plugin.WantsAllStreams(ctx)`, see `plugin/media.go` and `plugins/vimeo`.

Respect the terms of the sites you use, and only download what you are allowed to keep.
