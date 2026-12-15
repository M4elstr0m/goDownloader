# Media pages and choosing formats

Settings, General: "Media pages: only one link with the best quality". When it is on a media page gives one link with the best file that has picture and sound. When it is off (default) the page gives one link per stream, like the original: files with picture and sound, video only, audio only, thumbnails and subtitles. Each link shows an icon for its kind and the quality in its name (`Title [1080p video only].mp4`). The best file is switched on (the best with sound and picture, or else the best video plus the best audio); everything else is added switched off. Switch on what you want with the right-click menu (Enable), or use Media format (video with sound, audio only, video only, merged) and Quality (best, 1080p, 720p, 480p, 360p, lowest) on the package or on selected links, then start the downloads. Quality picks, for every video, the tallest picture stream that is not taller than the choice (or the smallest if none fits) and leaves the sound alone.

## Where it works
- **YouTube** (`plugins/youtube`), ported from the original `YoutubeHelper`: the watch page gives the player script address, the player service answers with the stream list (same client identity as the original), signatures and the throttling parameter are computed by running the player's own functions in an embedded JavaScript engine (goja, no browser, no external tool). One link per stream: video with sound, video only, audio only, thumbnails (max resolution when it exists) and subtitles (VTT). Not offered: live streams, DRM, segmented (OTF) streams. If YouTube changes the player and the port breaks, the page falls back to yt-dlp when it is installed. Playlists and channels are not expanded, only single videos.
- Vimeo (every progressive quality, or the HLS stream).
- Sites handled by **yt-dlp**, when you have it installed (`yt-dlp` found in PATH): Twitch, TikTok, X, Reddit, Bilibili, Instagram, Facebook, VK, Rumble and Odysee. goDownloader asks yt-dlp for the list of files (`--dump-single-json`, the page address after `--`, a small environment, 90 second limit), keeps the plain https files and HLS playlists, and downloads them itself with its own queue, limits, proxy rules and VPN binding. Segmented DASH streams and anything that needs a login are not offered. These sites change often, so they go through the tool you installed.
- Plugins can offer streams with `plugin.BuildExpansion(title, streams)` and `plugin.WantsAllStreams(ctx)`, see `plugin/media.go` and `plugins/vimeo`.

Respect the terms of the sites you use, and only download what you are allowed to keep.

## Playlists and choosing what to keep
A YouTube playlist address (`youtube.com/playlist?list=...`) becomes one package named after the playlist with every video in it, numbered in playlist order, each with its own streams (the first 100 videos are read, videos that are private or removed are skipped). Right click the package, or any selection of media links, and use Media format:
- Video with sound, one file: the best stream that already has picture and sound.
- Audio only: the best audio stream of every video.
- Video only: the best picture stream of every video.
- Best video and audio, merged: both streams are downloaded and joined without re-encoding by ffmpeg (`.mp4` for H.264 with AAC, `.mkv` otherwise), then the two parts are deleted. Needs `ffmpeg` on the PATH; the menu entry says so when it is missing and the choice is refused with a message.

Streams already finished or running are left alone. When ffmpeg is installed, a video that comes as separate picture and sound streams is marked for merging by default, and the merge starts as soon as both parts are done.
