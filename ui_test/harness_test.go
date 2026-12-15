package uitest

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"godownloader/accounts"
	"godownloader/app"
	"godownloader/plugin"
	"godownloader/plugins/all"
)

type page struct {
	t     *testing.T
	ctx   context.Context
	base  string
	files string
	dl    string
	cfg   string
	svc   *app.Service
}

func chromium(t *testing.T) string {
	for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	t.Skip("no chromium found, skipping UI tests")
	return ""
}

func fileHandler() http.Handler {
	mux := http.NewServeMux()
	body := func(name string, n int) []byte {
		return []byte(strings.Repeat(name+"|", n/(len(name)+1)+1)[:n])
	}
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/files/")
		http.ServeContent(w, r, name, time.Time{}, strings.NewReader(string(body(name, 200_000))))
	})
	mux.HandleFunc("/arc/", func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		f, _ := zw.Create("inside/hello.txt")
		f.Write([]byte("zipped hello"))
		zw.Close()
		http.ServeContent(w, r, "x.zip", time.Time{}, bytes.NewReader(buf.Bytes()))
	})
	mux.HandleFunc("/slow/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/slow/")
		data := body(name, 4<<20)
		w.Header().Set("Accept-Ranges", "bytes")
		start := 0
		if rg := r.Header.Get("Range"); rg != "" {
			fmt.Sscanf(rg, "bytes=%d-", &start)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
			w.WriteHeader(http.StatusPartialContent)
		}
		if r.Header.Get("Range") == "bytes=0-0" {
			w.Write(data[:1])
			return
		}
		fl, _ := w.(http.Flusher)
		for off := start; off < len(data); off += 32 << 10 {
			end := min(off+32<<10, len(data))
			if _, err := w.Write(data[off:end]); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(40 * time.Millisecond):
			}
		}
	})
	return mux
}

func newPage(t *testing.T) *page {
	t.Helper()
	return newPageWith(t, nil)
}

func newPageWith(t *testing.T, reg *plugin.Registry) *page {
	t.Helper()
	exe := chromium(t)
	p := &page{t: t, dl: t.TempDir(), cfg: t.TempDir()}
	files := httptest.NewServer(fileHandler())
	t.Cleanup(files.Close)
	p.files = files.URL

	if reg == nil {
		reg = all.Registry()
	}
	svc, err := app.NewServiceWith("test", app.Paths{Config: p.cfg, Downloads: p.dl, Secrets: &accounts.MemoryStore{}}, reg)
	if err != nil {
		t.Fatal(err)
	}
	p.svc = svc
	if _, err := svc.UpdateSettings(map[string]any{"skipQualityPrompt": true}); err != nil {
		t.Fatal(err)
	}
	sctx, scancel := context.WithCancel(context.Background())
	t.Cleanup(scancel)
	svc.Run(sctx, nil)
	t.Cleanup(func() {
		svc.Stop()
		for i := 0; i < 100; i++ {
			busy := false
			for _, l := range svc.Links() {
				if l.State == "downloading" {
					busy = true
				}
			}
			if !busy {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	h, err := svc.Handler()
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(h)
	t.Cleanup(web.Close)
	p.base = web.URL

	alloc, acancel := chromedp.NewExecAllocator(context.Background(),
		chromedp.ExecPath(exe), chromedp.Headless, chromedp.NoSandbox, chromedp.DisableGPU,
		chromedp.WindowSize(1024, 728))
	t.Cleanup(acancel)
	ctx, ccancel := chromedp.NewContext(alloc)
	t.Cleanup(ccancel)
	ctx, tcancel := context.WithTimeout(ctx, 90*time.Second)
	t.Cleanup(tcancel)
	p.ctx = ctx
	p.run(chromedp.Navigate(p.base + "/"))
	p.waitJS(`document.querySelector('[data-testid=downloads-table] th') !== null`)
	return p
}

func (p *page) run(actions ...chromedp.Action[chromedp.Void]) {
	p.t.Helper()
	for _, a := range actions {
		if _, err := chromedp.Run(p.ctx, a); err != nil {
			p.t.Fatal(err)
		}
	}
}

func (p *page) eval(js string, out any) {
	p.t.Helper()
	raw, err := chromedp.Run(p.ctx, chromedp.Evaluate[json.RawMessage](js, chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatalf("eval %s: %v", js, err)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			p.t.Fatalf("eval %s: %v", js, err)
		}
	}
}

func (p *page) waitJS(js string) {
	p.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		ok, err := chromedp.Run(p.ctx, chromedp.Evaluate[bool]("Boolean("+js+")"))
		if err != nil {
			p.t.Fatal(err)
		}
		if ok {
			return
		}
		if time.Now().After(deadline) {
			html, _ := chromedp.Run(p.ctx, chromedp.Evaluate[string](`document.body.innerText.slice(0,1500)`))
			p.t.Fatalf("timeout waiting for: %s\npage text:\n%s", js, html)
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func sel(id string) string { return fmt.Sprintf(`[data-testid="%s"]`, id) }

func (p *page) click(id string) {
	p.t.Helper()
	p.waitJS(fmt.Sprintf(`document.querySelector('%s') && !document.querySelector('%s').disabled && !document.getAnimations().some((a) => a.effect && a.effect.getComputedTiming().iterations !== Infinity && a.playState === 'running')`, sel(id), sel(id)))
	p.run(chromedp.Click(sel(id)))
}

func (p *page) text(id string) string {
	p.t.Helper()
	var s string
	p.eval(fmt.Sprintf(`(document.querySelector('%s')||{innerText:'<missing>'}).innerText`, sel(id)), &s)
	return s
}

func (p *page) attr(id, name string) string {
	p.t.Helper()
	var s string
	p.eval(fmt.Sprintf(`document.querySelector('%s')?.getAttribute(%q) ?? ''`, sel(id), name), &s)
	return s
}

func (p *page) exists(css string) bool {
	var b bool
	p.eval(fmt.Sprintf(`document.querySelector(%q) !== null`, css), &b)
	return b
}

func (p *page) count(css string) int {
	var n int
	p.eval(fmt.Sprintf(`document.querySelectorAll(%q).length`, css), &n)
	return n
}

func (p *page) texts(css string) []string {
	var out []string
	p.eval(fmt.Sprintf(`[...document.querySelectorAll(%q)].map(e => e.innerText.trim())`, css), &out)
	return out
}

func (p *page) setValue(id, v string) {
	p.run(chromedp.SetValue(sel(id), v))
}

func (p *page) addLinks(text string, extra ...[2]string) {
	p.t.Helper()
	p.eval(`document.dispatchEvent(new KeyboardEvent('keydown', {key: 'l', ctrlKey: true, bubbles: true})); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=add-dialog]').open`)
	p.setValue("add-text", text)
	for _, e := range extra {
		p.setValue(e[0], e[1])
	}
	p.click("add-continue")
}

func (p *page) fileURL(path string) string { return p.files + path }

func (p *page) settingsFile() map[string]any {
	b, err := os.ReadFile(filepath.Join(p.cfg, "settings.json"))
	if err != nil {
		return nil
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

func fileHandlerServer(t *testing.T) string {
	srv := httptest.NewServer(fileHandler())
	t.Cleanup(srv.Close)
	return srv.URL
}
