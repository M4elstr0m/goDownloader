package main

import (
	"fmt"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"godownloader"
	"godownloader/app"
)

func setupTray(a *application.App, win *application.WebviewWindow, svc *app.Service) {
	tray := a.SystemTray.New()
	tray.SetIcon(godownloader.Icon)
	tray.SetTooltip("goDownloader")
	menu := a.NewMenu()
	menu.Add("Show or hide the window").OnClick(func(*application.Context) {
		if win.IsVisible() {
			win.Hide()
		} else {
			win.Show()
			win.Focus()
		}
	})
	menu.AddSeparator()
	menu.Add("Start downloads").OnClick(func(*application.Context) { svc.Start() })
	menu.Add("Stop downloads").OnClick(func(*application.Context) { svc.Stop() })
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { svc.Quit() })
	tray.SetMenu(menu)

	go func() {
		for range time.Tick(2 * time.Second) {
			var speed int64
			running := 0
			for _, l := range svc.Links() {
				if l.State == "downloading" {
					running++
					speed += l.Speed
				}
			}
			if running == 0 {
				tray.SetTooltip("goDownloader")
			} else {
				tray.SetTooltip(fmt.Sprintf("goDownloader: %d running, %.1f MB/s", running, float64(speed)/(1<<20)))
			}
		}
	}()
}
