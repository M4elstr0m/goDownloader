//go:build live

package uitest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"godownloader/captcha"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestLiveStopStartThroughTheUI(t *testing.T) {
	const url = "https://proof.ovh.net/files/1Mb.dat"
	resp, err := http.Get(url)
	if err != nil {
		t.Skip("network unavailable")
	}
	want, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	p := newPage(t)
	p.svc.UpdateSettings(map[string]any{"speedLimitOn": true, "speedLimit": 150 << 10, "chunks": 2})
	p.addLinks(url)
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.waitJS(`window.__godl.store.links.size === 1 && [...window.__godl.store.links.values()][0].done > 150000`)
	p.click("tb-stop")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=queued]')`)
	part := filepath.Join(p.dl, "1Mb.dat.part")
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("no partial file after Stop: %v", err)
	}
	var side struct {
		Chunks []struct {
			Done int64 `json:"done"`
		} `json:"chunks"`
	}
	raw, err := os.ReadFile(part + ".json")
	if err != nil || json.Unmarshal(raw, &side) != nil {
		t.Fatalf("resume sidecar missing: %v", err)
	}
	var stoppedAt int64
	for _, c := range side.Chunks {
		stoppedAt += c.Done
	}
	if stoppedAt <= 0 || stoppedAt >= int64(len(want)) {
		t.Fatalf("stopped at %d of %d bytes, the stop did not happen midway", stoppedAt, len(want))
	}

	p.svc.UpdateSettings(map[string]any{"speedLimitOn": false})
	p.click("tb-start")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=finished]')`)
	got, _ := os.ReadFile(filepath.Join(p.dl, "1Mb.dat"))
	if sha256.Sum256(got) != sha256.Sum256(want) {
		t.Fatalf("resumed file differs (stopped with %d bytes)", stoppedAt)
	}
	t.Logf("stopped at %d bytes, resumed to %d", stoppedAt, len(got))
}

func TestLiveRecaptchaWidgetRendersWithGoogleTestKey(t *testing.T) {
	if _, err := http.Get("https://www.google.com/recaptcha/api.js"); err != nil {
		t.Skip("network unavailable")
	}
	p := newPage(t)
	go p.svc.Engine().Captcha().Solve(context.Background(), captcha.Challenge{Host: "demo.example", Kind: "recaptcha2", SiteKey: "6LeIxAcTAAAAAJcZVRqyHh71UMIEGNQ_MXjiZKhI"})
	p.waitJS(`document.querySelector('[data-testid=captcha-dialog]').open`)
	p.waitJS(`document.querySelector('[data-testid=captcha-frame]').contentDocument?.querySelector('iframe[src*="recaptcha"]')`)
}
