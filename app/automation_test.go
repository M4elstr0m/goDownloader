package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"godownloader/automation"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestHooksAndNotificationsCannotBeChangedFromTheWeb(t *testing.T) {
	a, svc := newAPI(t)
	for _, m := range []string{"SetHooks", "TestHook", "AddNotifyTarget", "RemoveNotifyTarget", "EnableNotifyTarget", "TestNotifyTarget", "SetDesktop"} {
		if _, code := a.call(m, map[string]any{}); code != http.StatusNotFound {
			t.Errorf("%s reachable through the web API: %d", m, code)
		}
	}
	if _, err := svc.SetHooks(automation.Config{}); err == nil {
		t.Fatal("hooks changed without the desktop app")
	}
	if err := svc.AddNotifyTarget(automation.Target{Kind: "ntfy", URL: "https://ntfy.sh/x"}); err == nil {
		t.Fatal("target added without the desktop app")
	}
	if svc.Capabilities().Hooks {
		t.Fatal("hooks advertised outside the desktop app")
	}
}

func TestFinishAndIdleHooksRunAndNotificationsAreSent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	data := bytes.Repeat([]byte("x"), 50_000)
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "a.bin", time.Time{}, bytes.NewReader(data))
	}))
	defer files.Close()
	var mu sync.Mutex
	var hooks []string
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		hooks = append(hooks, string(b))
		mu.Unlock()
	}))
	defer hookSrv.Close()

	_, svc := newAPI(t)
	svc.SetDesktop(true)
	tools := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.log")
	prog := filepath.Join(tools, "hook.sh")
	os.WriteFile(prog, []byte("#!/bin/sh\necho \"$1|$2\" >> "+out+"\n"), 0o755)
	if _, err := svc.SetHooks(automation.Config{Hooks: []automation.Hook{
		{Enabled: true, Event: "finish", Program: prog, Args: []string{"finish", "{name}"}},
		{Enabled: true, Event: "idle", Program: prog, Args: []string{"idle", "{count}"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddNotifyTarget(automation.Target{Enabled: true, Kind: "webhook", URL: hookSrv.URL + "/secret-token", Events: []string{"finish", "idle"}}); err != nil {
		t.Fatal(err)
	}
	if shown := svc.Notifications().Targets[0].URL; strings.Contains(shown, "secret-token") {
		t.Fatalf("the secret part of the address is shown: %q", shown)
	}

	links := svc.Grab(context.Background(), files.URL+"/one.bin", GrabOptions{})
	svc.Commit([]int{links[0].ID}, true)
	waitFor(t, "hook output", func() bool {
		b, _ := os.ReadFile(out)
		return strings.Contains(string(b), "finish|one.bin") && strings.Contains(string(b), "idle|1")
	})
	waitFor(t, "notifications", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(hooks) >= 2
	})
	mu.Lock()
	joined := strings.Join(hooks, "\n")
	mu.Unlock()
	if !strings.Contains(joined, `"event":"finish"`) || !strings.Contains(joined, `"event":"idle"`) {
		t.Fatalf("%s", joined)
	}

	if err := svc.TestNotifyTarget(context.Background(), svc.Notifications().Targets[0].ID); err != nil {
		t.Fatal(err)
	}
	if out, err := svc.TestHook(context.Background(), 0); err != nil || out != "" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := svc.SetHooks(automation.Config{Hooks: []automation.Hook{{Event: "finish", Program: "relative.sh"}}}); err == nil {
		t.Fatal("an unsafe hook was saved")
	}
	if err := svc.RemoveNotifyTarget(svc.Notifications().Targets[0].ID); err != nil || len(svc.Notifications().Targets) != 0 {
		t.Fatalf("%v", err)
	}
}
