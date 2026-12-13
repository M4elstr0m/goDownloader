package all

import (
	"godownloader/plugin"
	"godownloader/plugins/archiveorg"
	"godownloader/plugins/directhttp"
	"godownloader/plugins/dropbox"
	"godownloader/plugins/ftp"
	"godownloader/plugins/gofile"
	"godownloader/plugins/googledrive"
	"godownloader/plugins/hls"
	"godownloader/plugins/mediafire"
	"godownloader/plugins/pixeldrain"
)

func Registry() *plugin.Registry {
	r := &plugin.Registry{}
	r.Register(pixeldrain.New())
	r.Register(dropbox.New())
	r.Register(mediafire.New())
	r.Register(googledrive.New())
	r.Register(hls.Hoster{})
	r.Register(gofile.New())
	r.Register(ftp.Hoster{})
	r.Register(archiveorg.New())
	r.SetFallback(directhttp.Hoster{})
	return r
}
