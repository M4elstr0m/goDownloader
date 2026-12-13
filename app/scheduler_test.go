package app

import (
	"context"
	"testing"
	"time"

	"godownloader/engine"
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
