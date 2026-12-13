package main

import (
	"io/fs"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"godownloader/app"
)

var version = "dev"

func main() {
	svc, err := app.NewService(version)
	if err != nil {
		log.Fatal(err)
	}
	sub, err := fs.Sub(app.Assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	a := application.New(application.Options{
		Name:        "goDownloader",
		Description: "Download manager (unofficial, not affiliated with AppWork)",
		Services:    []application.Service{application.NewService(svc)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(sub)},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	a.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "goDownloader",
		Width:  1100,
		Height: 700,
		URL:    "/",
	})
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}
