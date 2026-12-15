package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"godownloader"
	"godownloader/app"
	"godownloader/cli"
	"godownloader/updater"
)

var version = "dev"

var quitting atomic.Bool

func main() {
	updater.CleanupOld()
	if len(os.Args) > 1 && cli.IsCommand(os.Args[1]) {
		attachConsole()
		os.Exit(cli.Run(os.Args[1:], version))
	}
	web := flag.String("web", "", "serve the UI over HTTP on this address (e.g. 127.0.0.1:8080) instead of opening a window")
	flag.Parse()

	paths, err := app.DefaultPaths()
	if err != nil {
		log.Fatal(err)
	}
	svc, err := app.NewService(version, paths)
	if err != nil {
		log.Fatal(err)
	}
	if *web != "" {
		serveWeb(svc, *web)
		return
	}
	sub, err := fs.Sub(app.Assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	svc.SetFolderPicker(func(current string) (string, error) {
		dlg := application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetTitle("Choose a folder")
		if current != "" {
			dlg.SetDirectory(current)
		}
		return dlg.PromptForSingleSelection()
	})
	svc.SetFilePicker(func(current string) (string, error) {
		dlg := application.Get().Dialog.OpenFile().CanChooseFiles(true).SetTitle("Choose a file")
		if current != "" {
			dlg.SetDirectory(current)
		}
		return dlg.PromptForSingleSelection()
	})
	quietStderr()
	ensureDesktopEntry()
	notes := notifications.New()
	a := application.New(application.Options{
		Name:        "goDownloader",
		Description: "Downloads at Go's speed! (unofficial, not affiliated with AppWork)",
		Services:    []application.Service{application.NewService(svc), application.NewService(notes)},
		Assets:      application.AssetOptions{Handler: svc.AssetHandler(application.AssetFileServerFS(sub))},
		Icon:        godownloader.Icon,
		Linux:       application.LinuxOptions{ApplicationID: appID},
		LogLevel:    slog.LevelWarn,
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	win := a.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "goDownloader",
		Frameless: true,
		Width:     1024,
		Height:    728,
		URL:       "/",

		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.RGBA{},
		Windows:          application.WindowsWindow{BackdropType: application.Acrylic},
		Mac:              application.MacWindow{Backdrop: application.MacBackdropTranslucent},
	})
	a.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		application.InvokeSync(func() {
			makeWindowTransparent()
			setWindowTitles("goDownloader")
		})
	})
	win.RegisterHook(events.Common.WindowShow, func(*application.WindowEvent) {
		application.InvokeAsync(func() { setWindowTitles("goDownloader") })
	})
	svc.SetFrameless(true)
	svc.SetDesktop(true)
	svc.SetNotifier(func(title, body string) {
		notes.SendNotification(notifications.NotificationOptions{ID: fmt.Sprintf("godl-%d", time.Now().UnixNano()), Title: title, Body: body})
	})
	svc.SetQuitter(func() { quitting.Store(true); a.Quit() })
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if quitting.Load() || !svc.Settings().CloseToTray {
			return
		}
		e.Cancel()
		win.Hide()
	})
	setupTray(a, win, svc)
	svc.SetClipboardReader(a.Clipboard.Text)
	svc.RunClipboard(context.Background(), a.Clipboard.Text, time.Second)
	err = a.Run()
	svc.Flush()
	if err != nil {
		log.Fatal(err)
	}
}

func serveWeb(svc *app.Service, addr string) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	svc.Run(ctx, nil)
	h, err := svc.Handler()
	if err != nil {
		log.Fatal(err)
	}
	if err := app.CheckListenAddr(addr); err != nil {
		log.Fatal(err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	token := app.NewWebToken()
	if t := os.Getenv("GODL_WEB_TOKEN"); t != "" {
		token = t
	}
	fmt.Println("listening on http://" + ln.Addr().String() + "/?token=" + token)
	srv := &http.Server{Handler: app.WithToken(h, token), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	err = srv.Serve(ln)
	svc.Flush()
	if err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
