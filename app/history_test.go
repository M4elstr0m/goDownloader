package app

import (
	"path/filepath"

	"context"
	"godownloader/accounts"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHistoryKeepsBytesPerDayAndHostWithoutGaps(t *testing.T) {
	_, svc := newAPI(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	svc.recordHistory("a.example", 1000, now)
	svc.recordHistory("a.example", 500, now)
	svc.recordHistory("b.example", 200, now.AddDate(0, 0, -2))
	svc.recordHistory("", 99, now)
	svc.recordHistory("c.example", 0, now)
	h := svc.historyAt(5, now)
	if len(h.Days) != 5 || h.Days[4].Date != "2026-12-14" || h.Days[4].Total != 1500 || h.Days[2].Hosts["b.example"] != 200 || h.Days[3].Total != 0 {
		t.Fatalf("%+v", h)
	}
	if h.Total != 1700 || h.Hosts["a.example"] != 1500 {
		t.Fatalf("%+v", h)
	}
	svc.Flush()
	svc2, err := NewService("test", Paths{Config: filepath.Dir(svc.themeDir), Downloads: t.TempDir(), Secrets: &accounts.MemoryStore{}})
	if err != nil {
		t.Fatal(err)
	}
	if got := svc2.historyAt(5, now); got.Total != 0 {
		t.Fatalf("the history belongs to the running session only: %+v", got)
	}
	svc.ResetHistory()
	if got := svc.historyAt(5, now); got.Total != 0 || len(got.Hosts) != 0 {
		t.Fatalf("reset must clear everything: %+v", got)
	}
}

func TestHealthRecheckBringsBackLinksAndRespectsTheInterval(t *testing.T) {
	up := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", "10")
		w.Write([]byte("0123456789"))
	}))
	defer srv.Close()
	_, svc := newAPI(t)
	links := svc.Grab(context.Background(), srv.URL+"/later.bin", GrabOptions{})
	if len(links) != 1 || links[0].Online {
		t.Fatalf("the link should start offline: %+v", links)
	}
	now := time.Now()
	if n := svc.healthTick(context.Background(), now); n != 0 {
		t.Fatalf("rechecking is off by default: %d", n)
	}
	if _, err := svc.UpdateSettings(map[string]any{"recheckHours": 6}); err != nil {
		t.Fatal(err)
	}
	if n := svc.healthTick(context.Background(), now); n != 0 {
		t.Fatalf("still offline: %d", n)
	}
	up = true
	if n := svc.healthTick(context.Background(), now.Add(time.Hour)); n != 0 {
		t.Fatal("rechecked before the interval")
	}
	if n := svc.healthTick(context.Background(), now.Add(7*time.Hour)); n != 1 {
		t.Fatalf("the link should be online again: %d", n)
	}
	if _, err := svc.UpdateSettings(map[string]any{"recheckHours": 9999}); err != nil || svc.Settings().RecheckHours != 0 {
		t.Fatalf("out of range hours must fall back to off: %d", svc.Settings().RecheckHours)
	}
}
