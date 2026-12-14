const known = ["1fichier.com", "4shared.com", "alldebrid.com", "archive.org", "ardmediathek.de", "arte.tv", "bandcamp.com", "bitchute.com", "box.com", "dailymotion.com", "ddownload.com", "deviantart.com", "doodstream.com", "drive.google.com", "dropbox.com", "facebook.com", "filemoon.sx", "flickr.com", "github.com", "gofile.io", "imgur.com", "instagram.com", "katfile.com", "krakenfiles.com", "media.ccc.de", "mediafire.com", "mega.nz", "mixdrop.ag", "nexusmods.com", "nitroflare.com", "pastebin.com", "pixeldrain.com", "pixhost.to", "pixiv.net", "postimages.org", "premiumize.me", "rapidgator.net", "real-debrid.com", "reddit.com", "send.cm", "soundcloud.com", "streamable.com", "streamtape.com", "terabox.com", "tiktok.com", "turbobit.net", "twitch.tv", "twitter.com", "uploaded.net", "vimeo.com", "voe.sx", "wallhaven.cc", "wetransfer.com", "youtube.com", "zdf.de"];
const alias = { "youtu.be": "youtube.com", "docs.google.com": "drive.google.com", "mega.co.nz": "mega.nz", "dai.ly": "dailymotion.com", "x.com": "twitter.com", "postimg.cc": "postimages.org", "ibb.co": "imgbb.com", "fb.watch": "facebook.com", "desfichiers.com": "1fichier.com", "alterupload.com": "1fichier.com", "cjoint.net": "1fichier.com", "pixeldrain.net": "pixeldrain.com" };

export function hostIcon(host) {
  let h = String(host || "").toLowerCase().replace(/^www\./, "");
  if (alias[h]) h = alias[h];
  const hit = known.find((k) => h === k || h.endsWith("." + k));
  return hit ? `<img class="host-icon" src="hosts/${hit}.png" width="16" height="16" alt="">` : "";
}
