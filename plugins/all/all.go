package all

import (
	"godownloader/plugin"
	"godownloader/plugins/archiveorg"
	"godownloader/plugins/ard"
	"godownloader/plugins/bandcamp"
	"godownloader/plugins/dailymotion"
	"godownloader/plugins/debrid"
	"godownloader/plugins/dropbox"
	"godownloader/plugins/flashvars"
	"godownloader/plugins/ftp"
	"godownloader/plugins/gofile"
	"godownloader/plugins/googledrive"
	"godownloader/plugins/hls"
	"godownloader/plugins/imgur"
	"godownloader/plugins/k2s"
	"godownloader/plugins/kvs"
	"godownloader/plugins/mediafire"
	"godownloader/plugins/mega"
	"godownloader/plugins/metalink"
	"godownloader/plugins/nexusmods"
	"godownloader/plugins/nitroflare"
	"godownloader/plugins/nzb"
	"godownloader/plugins/onefichier"
	"godownloader/plugins/paste"
	"godownloader/plugins/pinterest"
	"godownloader/plugins/pixeldrain"
	"godownloader/plugins/posts"
	"godownloader/plugins/rapidgator"
	"godownloader/plugins/recipe"
	"godownloader/plugins/reddit"
	"godownloader/plugins/soundcloud"
	"godownloader/plugins/torrent"
	"godownloader/plugins/vimeo"
	"godownloader/plugins/web"
	"godownloader/plugins/xfs"
	"godownloader/plugins/youtube"
	"godownloader/plugins/ytdlp"
)

func Registry() *plugin.Registry { return RegistryWith(nil, nil) }

func RegistryWith(usenet func() nzb.Server, hasAccount func(host string) bool) *plugin.Registry {
	if usenet == nil {
		usenet = func() nzb.Server { return nzb.Server{} }
	}
	r := &plugin.Registry{}
	r.Register(debrid.New(hasAccount))
	r.Register(nzb.New(usenet))
	r.Register(onefichier.New())
	r.Register(ard.New())
	r.Register(nexusmods.New())
	r.Register(pixeldrain.New())
	r.Register(dropbox.New())
	r.Register(mediafire.New())
	r.Register(googledrive.New())
	r.Register(hls.Hoster{})
	r.Register(gofile.New())
	r.Register(ftp.Hoster{})
	r.Register(mega.New())
	r.Register(dailymotion.New())
	r.Register(vimeo.New())
	r.Register(soundcloud.New())
	r.Register(bandcamp.Hoster{})
	r.Register(archiveorg.New())
	r.Register(&imgur.Hoster{})
	r.Register(paste.New())
	r.Register(kvs.New())
	r.Register(flashvars.New())
	r.Register(xfs.New())
	r.Register(xfs.NewYeti())
	r.Register(metalink.Hoster{})
	r.Register(&youtube.Hoster{Base: "https://www.youtube.com", ImageCDN: "https://i.ytimg.com", Fallback: ytdlp.New()})
	r.Register(ytdlp.New())
	r.Register(pinterest.New())
	r.Register(posts.New())
	r.Register(reddit.New())
	r.Register(rapidgator.New())
	r.Register(nitroflare.New())
	r.Register(k2s.New())
	r.Register(torrent.New(nil))
	r.Register(recipe.New())
	r.SetFallback(web.Hoster{})
	return r
}
