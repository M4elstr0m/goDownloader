package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"godownloader"
)

const appID = "io.github.m4elstr0m.godownloader"

func desktopEntry(exe string) string {
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nName=goDownloader\nComment=Download manager\nExec=%s\nIcon=%s\nTerminal=false\nCategories=Network;FileTransfer;\nStartupWMClass=%s\nX-GoDownloader=1\n", quoteExec(exe), appID, appID)
}

func quoteExec(p string) string {
	if strings.ContainsAny(p, " \t\"'\\$`") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(p) + `"`
	}
	return p
}

// Wayland has no per-window icon: the shell finds it through a desktop file named after the app id.
func registerDesktopEntry(dataHome string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	apps := filepath.Join(dataHome, "applications")
	entry := filepath.Join(apps, appID+".desktop")
	if old, err := os.ReadFile(entry); err == nil && !strings.Contains(string(old), "X-GoDownloader=1") {
		return nil
	}
	icon := filepath.Join(dataHome, "icons", "hicolor", "256x256", "apps", appID+".png")
	if err := os.MkdirAll(filepath.Dir(icon), 0o755); err != nil {
		return err
	}
	if cur, err := os.ReadFile(icon); err != nil || len(cur) != len(godownloader.Icon) {
		if err := os.WriteFile(icon, godownloader.Icon, 0o644); err != nil {
			return err
		}
	}
	want := desktopEntry(exe)
	if cur, err := os.ReadFile(entry); err == nil && string(cur) == want {
		return nil
	}
	if err := os.MkdirAll(apps, 0o755); err != nil {
		return err
	}
	return os.WriteFile(entry, []byte(want), 0o644)
}

func ensureDesktopEntry() {
	if os.Getenv("GODL_NO_DESKTOP_ENTRY") != "" {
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
	registerDesktopEntry(home)
}
