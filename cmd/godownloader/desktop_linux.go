package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"godownloader"
)

const appID = "io.github.m4elstr0m.godownloader"

func desktopEntry(exe string) string {
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nName=goDownloader\nComment=Downloads at Go's speed!\nExec=%s\nIcon=%s\nTerminal=false\nCategories=Network;FileTransfer;\nStartupWMClass=%s\nX-GoDownloader=1\n", quoteExec(exe), appID, appID)
}

func quoteExec(p string) string {
	if strings.ContainsAny(p, " \t\"'\\$`") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(p) + `"`
	}
	return p
}

// Wayland has no per-window icon: the shell finds it through a desktop file named after the app id.
// A binary from `go run` or `go test` lives in a throw-away directory and must never become the start menu entry.
func temporaryBuild(exe string) bool {
	return strings.Contains(exe, string(filepath.Separator)+"go-build") || strings.HasPrefix(exe, os.TempDir()+string(filepath.Separator))
}

func registerDesktopEntry(dataHome string) (changed bool, err error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return false, err
	}
	apps := filepath.Join(dataHome, "applications")
	entry := filepath.Join(apps, appID+".desktop")
	if old, err := os.ReadFile(entry); err == nil && !strings.Contains(string(old), "X-GoDownloader=1") {
		return false, nil
	}
	sizes, _ := godownloader.IconSizes.ReadDir("assets/icons")
	for _, e := range sizes {
		px := strings.TrimSuffix(e.Name(), ".png")
		data, err := godownloader.IconSizes.ReadFile("assets/icons/" + e.Name())
		if err != nil {
			continue
		}
		icon := filepath.Join(dataHome, "icons", "hicolor", px+"x"+px, "apps", appID+".png")
		if err := os.MkdirAll(filepath.Dir(icon), 0o755); err != nil {
			return false, err
		}
		if cur, err := os.ReadFile(icon); err != nil || string(cur) != string(data) {
			if err := os.WriteFile(icon, data, 0o644); err != nil {
				return false, err
			}
			changed = true
		}
	}
	svg := filepath.Join(dataHome, "icons", "hicolor", "scalable", "apps", appID+".svg")
	if cur, err := os.ReadFile(svg); err == nil && string(cur) != string(godownloader.IconSVG) {
		// install.sh of an older version put its logo here, and a scalable icon wins over the PNG.
		if err := os.WriteFile(svg, godownloader.IconSVG, 0o644); err == nil {
			changed = true
		}
	}
	want := desktopEntry(exe)
	if cur, err := os.ReadFile(entry); err == nil && string(cur) == want {
		return changed, nil
	}
	if err := os.MkdirAll(apps, 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(entry, []byte(want), 0o644)
}

func ensureDesktopEntry() {
	if os.Getenv("GODL_NO_DESKTOP_ENTRY") != "" {
		return
	}
	if exe, err := os.Executable(); err != nil || temporaryBuild(exe) {
		return
	}
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return
		}
		home = filepath.Join(h, ".local", "share")
	}
	if changed, _ := registerDesktopEntry(home); changed {
		refreshIconCaches(home)
	}
}

// Plasma and GTK keep their own copies of icons and desktop files; without a nudge a new icon only shows after the next login.
func refreshIconCaches(dataHome string) {
	now := time.Now()
	for _, d := range []string{filepath.Join(dataHome, "icons", "hicolor"), filepath.Join(dataHome, "icons", "hicolor", "256x256", "apps"), filepath.Join(dataHome, "applications")} {
		os.Chtimes(d, now, now)
	}
	go func() {
		for _, tool := range []string{"kbuildsycoca6", "kbuildsycoca5", "update-desktop-database"} {
			if bin, err := exec.LookPath(tool); err == nil {
				args := []string{}
				if tool == "update-desktop-database" {
					args = []string{filepath.Join(dataHome, "applications")}
				}
				exec.Command(bin, args...).Run()
			}
		}
		// Running KDE programs (the panel, the start menu) reload their icons when told the icon theme changed.
		if bin, err := exec.LookPath("dbus-send"); err == nil {
			exec.Command(bin, "--session", "--type=signal", "/KIconLoader", "org.kde.KIconLoader.iconChanged", "int32:0").Run()
			exec.Command(bin, "--session", "--type=signal", "/KGlobalSettings", "org.kde.KGlobalSettings.notifyChange", "int32:4", "int32:0").Run()
		}
	}()
}
