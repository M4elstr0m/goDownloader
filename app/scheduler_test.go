package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"godownloader/engine"
	"godownloader/updater"
)

func TestSchedulerFiresOncePerMinuteOnMatchingDays(t *testing.T) {
	_, svc := newAPI(t)
	_, err := svc.UpdateSettings(map[string]any{"schedules": []engine.ScheduleRule{
		{Enabled: true, Time: "02:30", Days: []int{1, 2, 3, 4, 5}, Action: "speedlimit", Value: 500},
		{Enabled: true, Time: "02:30", Action: "maxparallel", Value: 7},
		{Enabled: false, Time: "02:30", Action: "pause"},
		{Enabled: true, Time: "06:00", Action: "pause"},
		{Enabled: true, Time: "07:00", Action: "resume"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	sunday := time.Date(2026, 12, 13, 2, 30, 5, 0, time.UTC)
	monday := time.Date(2026, 12, 14, 2, 30, 5, 0, time.UTC)
	if n := svc.RunSchedulerOnce(sunday); n != 1 {
		t.Fatalf("sunday fired %d", n)
	}
	if st := svc.Settings(); st.SpeedLimitOn || st.MaxParallel != 7 {
		t.Fatalf("%+v", st)
	}
	if n := svc.RunSchedulerOnce(sunday.Add(10 * time.Second)); n != 0 {
		t.Fatalf("fired twice in one minute: %d", n)
	}
	if n := svc.RunSchedulerOnce(monday); n != 2 {
		t.Fatalf("monday fired %d", n)
	}
	if st := svc.Settings(); !st.SpeedLimitOn || st.SpeedLimit != 500*1024 {
		t.Fatalf("%+v", st)
	}
	svc.RunSchedulerOnce(time.Date(2026, 12, 14, 6, 0, 0, 0, time.UTC))
	if !svc.Settings().Paused {
		t.Fatal("pause not applied")
	}
	svc.RunSchedulerOnce(time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC))
	if svc.Settings().Paused {
		t.Fatal("resume not applied")
	}
}

func TestSchedulerRejectsBadRules(t *testing.T) {
	_, svc := newAPI(t)
	for _, bad := range []engine.ScheduleRule{
		{Enabled: true, Time: "25:00", Action: "start"},
		{Enabled: true, Time: "10:00", Action: "format-disk"},
		{Enabled: true, Time: "10:00", Action: "start", Days: []int{9}},
		{Enabled: true, Time: "10:00", Action: "maxparallel", Value: 0},
	} {
		if _, err := svc.UpdateSettings(map[string]any{"schedules": []engine.ScheduleRule{bad}}); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestApplicationClosesAfterDownloadsWhenAsked(t *testing.T) {
	for _, mode := range []string{"", "quit"} {
		_, svc := newAPI(t)
		quit := make(chan struct{}, 2)
		svc.SetQuitter(func() { quit <- struct{}{} })
		if _, err := svc.UpdateSettings(map[string]any{"afterDownloads": mode}); err != nil {
			t.Fatal(err)
		}
		fs := fileServer(t)
		links := svc.Grab(context.Background(), fs.URL+"/a.bin "+fs.URL+"/b.bin", GrabOptions{})
		var ids []int
		for _, l := range links {
			ids = append(ids, l.ID)
		}
		svc.Commit(ids, true)
		select {
		case <-quit:
			if mode == "" {
				t.Fatal("closed although not asked")
			}
		case <-time.After(3 * time.Second):
			if mode == "quit" {
				t.Fatal("did not close after the downloads finished")
			}
		}
	}
}

func TestKeepAwakeIsHeldOnlyWhileDownloading(t *testing.T) {
	_, svc := newAPI(t)
	var mu sync.Mutex
	held, released := 0, 0
	svc.SetInhibitor(func() (func(), error) {
		mu.Lock()
		held++
		mu.Unlock()
		return func() { mu.Lock(); released++; mu.Unlock() }, nil
	})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		w.Write([]byte("x"))
	}))
	defer slow.Close()
	if _, err := svc.UpdateSettings(map[string]any{"keepAwake": true}); err != nil {
		t.Fatal(err)
	}
	links := svc.Grab(context.Background(), slow.URL+"/a.bin", GrabOptions{})
	svc.Commit([]int{links[0].ID}, true)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := held == 1 && released == 1
		mu.Unlock()
		if done {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("held %d released %d", held, released)
}

func TestComputerPowerActionsRunOnlyWhenChosen(t *testing.T) {
	for _, mode := range []string{"shutdown", "suspend"} {
		_, svc := newAPI(t)
		got := make(chan string, 2)
		svc.SetPower(func(m string) error { got <- m; return nil })
		svc.SetQuitter(func() { t.Error("must not quit") })
		svc.UpdateSettings(map[string]any{"afterDownloads": mode})
		fs := fileServer(t)
		links := svc.Grab(context.Background(), fs.URL+"/a.bin", GrabOptions{})
		svc.Commit([]int{links[0].ID}, true)
		select {
		case m := <-got:
			if m != mode {
				t.Fatal(m)
			}
		case <-time.After(4 * time.Second):
			t.Fatalf("%s not triggered", mode)
		}
	}
}

func TestVerifyPar2RejectsOtherFiles(t *testing.T) {
	_, svc := newAPI(t)
	fs := fileServer(t)
	links := svc.Grab(context.Background(), fs.URL+"/a.bin", GrabOptions{})
	if _, err := svc.VerifyPar2(links[0].ID); err == nil {
		t.Fatal("non par2 file accepted")
	}
}

func TestAutoUpdateNotifiesAboutNewReleases(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v9.9.9","body":"notes","assets":[]}`))
	}))
	defer api.Close()
	_, svc := newAPI(t)
	c := updater.New("1.0.0")
	c.API = api.URL
	c.Repo = "owner/repo"
	svc.SetUpdater(c)
	got := make(chan string, 2)
	svc.SetNotifier(func(title, body string) { got <- title + "|" + body })
	svc.autoUpdate(context.Background())
	select {
	case m := <-got:
		if !strings.Contains(m, "v9.9.9") {
			t.Fatal(m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no notification")
	}
	time.Sleep(300 * time.Millisecond)
	for len(got) > 0 {
		<-got
	}
	svc.UpdateSettings(map[string]any{"autoUpdate": false})
	svc.autoUpdate(context.Background())
	select {
	case m := <-got:
		t.Fatal("notified although switched off: " + m)
	case <-time.After(200 * time.Millisecond):
	}
}
