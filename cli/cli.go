package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"godownloader/engine"
	"godownloader/plugins/all"
)

func IsCommand(arg string) bool {
	return arg == "get" || arg == "version" || arg == "encrypt" || arg == "decrypt"
}

func Run(args []string, version string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	switch args[0] {
	case "get":
		return get(args[1:])
	case "encrypt":
		return encryptCmd(args[1:])
	case "decrypt":
		return decryptCmd(args[1:])
	case "version":
		fmt.Println("godownloader", version)
		return 0
	}
	usage()
	return 2
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: godownloader get [-d dir] [-n chunks] [-j parallel] [-sha256 hex] <url>...\n       godownloader encrypt [-o out] [-password-file f] <file|folder>\n       godownloader decrypt [-o folder] [-password-file f] <file.age>\n       godownloader version\n       godownloader [-web addr]   (no command: open the window)")
}

func get(args []string) int {
	fs := flag.NewFlagSet("get", flag.ExitOnError)
	dir := fs.String("d", ".", "download directory")
	chunks := fs.Int("n", 4, "connections per file")
	parallel := fs.Int("j", 3, "files downloaded at once")
	sum := fs.String("sha256", "", "expected SHA-256 (single url only)")
	fs.Parse(args)
	urls := fs.Args()
	if len(urls) == 0 {
		usage()
		return 2
	}
	if *sum != "" && len(urls) != 1 {
		fmt.Fprintln(os.Stderr, "-sha256 needs exactly one url")
		return 2
	}

	e := engine.New(engine.Config{Settings: engine.Settings{DownloadDir: *dir, MaxParallel: *parallel, Chunks: *chunks}, Registry: all.Registry()})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	events, unsub := e.Subscribe()
	defer unsub()
	e.Spawn(ctx)

	code := 0
	var ids []int
	for _, l := range e.Grab(ctx, urls, engine.Options{SHA256: *sum}) {
		if !l.Online {
			fmt.Fprintf(os.Stderr, "error: %s: %s\n", l.URL, l.Error)
			code = 1
			continue
		}
		fmt.Fprintf(os.Stderr, "queued %s (%s)\n", l.Name, human(l.Size))
		ids = append(ids, l.ID)
	}
	if len(ids) == 0 {
		return code
	}
	e.Commit(ids, true)

	done := make(chan struct{})
	go func() {
		e.WaitIdle(ctx)
		close(done)
	}()
	for {
		select {
		case ev := <-events:
			render(ev)
		case <-done:
			interrupted := ctx.Err() != nil
			stop()
			for _, l := range e.Links() {
				if l.State == engine.Failed {
					code = 1
				}
			}
			if interrupted {
				code = 130
			}
			return code
		}
	}
}

func render(ev engine.Event) {
	l := ev.Link
	switch {
	case ev.Kind == engine.EventProgress:
		fmt.Fprintf(os.Stderr, "\r%-40s %s / %s", clip(l.Name, 40), human(l.Done), human(l.Size))
	case ev.Kind == engine.EventState && l.State == engine.Finished:
		fmt.Fprintf(os.Stderr, "\r%-40s done -> %s\n", clip(l.Name, 40), filepath.Clean(l.Dest))
	case ev.Kind == engine.EventState && l.State == engine.Failed:
		fmt.Fprintf(os.Stderr, "\r%-40s failed: %s\n", clip(l.Name, 40), l.Error)
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "~"
	}
	return s
}

func human(n int64) string {
	if n < 0 {
		return "?"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return strings.TrimSpace(fmt.Sprintf("%.1f %s", f, units[i]))
}
