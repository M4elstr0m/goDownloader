package main

import (
	"fmt"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"godownloader"
	"godownloader/app"
)

func setupTray(a *application.App, win *application.WebviewWindow, svc *app.Service) {
	tray := a.SystemTray.New()
	tray.SetIcon(godownloader.Icon)
	tray.SetTooltip("goDownloader")
	toggle := func() {
		if win.IsVisible() {
			win.Hide()
		} else {
			win.Show()
			win.Focus()
		}
	}
	tray.OnClick(toggle)
	menu := a.NewMenu()
	menu.Add("Show or hide the window").OnClick(func(*application.Context) { toggle() })
	menu.Add("Set speed limit...").OnClick(func(*application.Context) { showLimitWindow(a) })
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

var limitWin *application.WebviewWindow

func showLimitWindow(a *application.App) {
	if limitWin == nil {
		limitWin = a.Window.NewWithOptions(application.WebviewWindowOptions{
			Title:         "goDownloader speed limit",
			Frameless:     true,
			Width:         340,
			Height:        210,
			DisableResize: true,
			AlwaysOnTop:   true,
			URL:           "/?view=limit",
		})
		limitWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
			if quitting.Load() {
				return
			}
			e.Cancel()
			limitWin.Hide()
		})
	} else {
		limitWin.Reload()
	}
	limitWin.Show()
	limitWin.Focus()
}
