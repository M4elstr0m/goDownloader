package uitest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"godownloader/speedtest"
)

func TestNetworkDashboardHasTilesQueueTooltipsAndToggles(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/slow/dash.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=graph-total] polyline') && document.querySelector('[data-testid=graph-hostsplit] polyline')`)
	for _, id := range []string{"graph-conns", "graph-remaining", "graph-etaall", "graph-today", "graph-active"} {
		p.waitJS(`!!document.querySelector('[data-testid=` + id + `]')`)
	}
	p.waitJS(`document.querySelector('[data-testid=graph-queue] .g-donut-n').textContent === '1' && document.querySelector('[data-testid=graph-queue]').innerText.includes('Running: 1')`)
	p.waitJS(`document.querySelector('[data-testid=graph-active] tbody tr td.g-name')?.innerText.includes('dash.bin')`)
	p.waitJS(`document.querySelectorAll('.g-card .g-spark polyline').length >= 1`)

	p.eval(`(() => { const s = document.querySelector('[data-testid=graph-total]'); const r = s.getBoundingClientRect(); s.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, clientX: r.left + r.width * 0.9, clientY: r.top + r.height / 2 })); return true; })()`, nil)
	p.waitJS(`(() => { const t = document.querySelector('.g-tip'); return t && !t.hidden && t.innerText.includes('Total:') && document.querySelector('[data-testid=graph-total] .g-cross').getAttribute('visibility') === 'visible'; })()`)

	p.eval(`document.querySelector('[data-testid=graph-total]').dispatchEvent(new PointerEvent('pointerout', { bubbles: true, relatedTarget: document.body })); true`, nil)
	p.waitJS(`document.querySelector('.g-tip').hidden`)

	p.eval(`document.querySelector('[data-toggle="graph-total:total"]').click(); true`, nil)
	p.waitJS(`!document.querySelector('[data-testid=graph-total] polyline') && document.querySelector('[data-toggle="graph-total:total"]').getAttribute('aria-pressed') === 'false'`)
	p.eval(`document.querySelector('[data-toggle="graph-total:total"]').click(); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=graph-total] polyline')`)

	p.run(chromedp.SetValue(`[data-testid=graph-window]`, "3600"))
	p.eval(`document.querySelector('[data-testid=graph-window]').dispatchEvent(new Event('change', { bubbles: true })); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=graph-window]').value === '3600'`)
	p.run(chromedp.SetValue(`[data-testid=graph-history-range]`, "7"))
	p.eval(`document.querySelector('[data-testid=graph-history-range]').dispatchEvent(new Event('change', { bubbles: true })); true`, nil)
	p.waitJS(`document.querySelectorAll('[data-testid=graph-history] rect.g-bar-rect').length === 7`)
}

func fakeOokla(out string) speedtest.Runner {
	return speedtest.Runner{
		Lookup: func(string) (string, error) { return "/usr/bin/speedtest", nil },
		Exec: func(ctx context.Context, bin string, a ...string) ([]byte, error) {
			if len(a) == 1 && a[0] == "--version" {
				return []byte("Speedtest by Ookla 1.2.0"), nil
			}
			time.Sleep(300 * time.Millisecond)
			return []byte(out), nil
		},
	}
}

func TestSpeedtestPanelNeedsConsentThenShowsTheResult(t *testing.T) {
	p := newPage(t)
	p.svc.SetSpeedtestRunner(fakeOokla(`{"type":"result","timestamp":"2026-12-14T20:00:20Z","ping":{"jitter":0.4,"latency":11.5},"download":{"bandwidth":12500000},"upload":{"bandwidth":2500000},"isp":"Some ISP","interface":{"name":"eth0"},"server":{"name":"Paris Net","location":"Paris","country":"France"}}`))
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=st-run]')`)
	p.waitJS(`document.querySelector('[data-testid=st-run]').disabled`)
	p.eval(`document.querySelector('[data-testid=st-accept]').click(); true`, nil)
	p.waitJS(`!document.querySelector('[data-testid=st-run]').disabled`)
	p.eval(`document.querySelector('[data-testid=st-run]').click(); true`, nil)
	p.waitJS(`document.querySelector('[data-testid=st-run]')?.innerText.includes('Testing')`)
	p.waitJS(`document.querySelector('[data-testid=st-down]')?.innerText === '100.0 Mbit/s'`)
	if got := p.text("st-up"); got != "20.0 Mbit/s" {
		t.Fatalf("upload %q", got)
	}
	if !strings.Contains(p.text("st-where"), "Paris Net") {
		t.Fatal(p.text("st-where"))
	}
	p.eval(`document.querySelector('[data-testid=st-clear]').click(); true`, nil)
	p.waitJS(`!document.querySelector('[data-testid=st-down]')`)
}

func TestSpeedtestPanelExplainsAMissingTool(t *testing.T) {
	p := newPage(t)
	p.svc.SetSpeedtestRunner(speedtest.Runner{Lookup: func(string) (string, error) { return "", context.Canceled }})
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=st-missing]')?.innerText.includes('Speedtest CLI')`)
	p.waitJS(`!document.querySelector('[data-testid=st-run]')`)
}

func TestResetRecordsClearsEveryStatOfThePanel(t *testing.T) {
	p := newPage(t)
	p.addLinks(p.fileURL("/slow/reset.bin"))
	p.waitJS(`document.querySelectorAll('#panel-grabber tr.link').length === 1`)
	p.click("grabber-start-all")
	p.waitJS(`document.querySelector('#panel-downloads tr.link[data-state=downloading]')`)
	p.click("tb-graph")
	p.waitJS(`document.querySelector('[data-testid=graph-record]') && !document.querySelector('[data-testid=graph-record]').innerText.startsWith('0 ') && document.querySelector('tr[data-host]')`)
	p.svc.Stop()
	p.click("graph-reset")
	p.waitJS(`document.querySelector('[data-testid=graph-record]').innerText.startsWith('0 ') && !document.querySelector('tr[data-host]') && [...document.querySelectorAll('[data-testid=graph-host-max]')].every((c) => c.innerText.startsWith('0 '))`)
	if h := p.svc.History(7); h.Total != 0 || len(h.Hosts) != 0 {
		t.Fatalf("the history must be cleared too: %+v", h)
	}
}
