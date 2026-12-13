package app

import (
	"context"
	"time"
)

func (s *Service) RunSchedulerOnce(now time.Time) int {
	rules := s.eng.Settings().Schedules
	minute := now.Format("2006-01-02 15:04")
	fired := 0
	for i, r := range rules {
		if !r.Due(now) {
			continue
		}
		s.schedMu.Lock()
		if s.schedLast == nil {
			s.schedLast = map[int]string{}
		}
		already := s.schedLast[i] == minute
		s.schedLast[i] = minute
		s.schedMu.Unlock()
		if already {
			continue
		}
		fired++
		s.eng.Logf("scheduler: %s %d at %s", r.Action, r.Value, r.Time)
		switch r.Action {
		case "start":
			s.setPaused(false)
			s.Start()
		case "stop":
			s.Stop()
		case "pause":
			s.setPaused(true)
		case "resume":
			s.setPaused(false)
		case "speedlimit":
			s.UpdateSettings(map[string]any{"speedLimitOn": r.Value > 0, "speedLimit": r.Value * 1024})
		case "maxparallel":
			s.UpdateSettings(map[string]any{"maxParallel": r.Value})
		}
	}
	return fired
}

func (s *Service) RunScheduler(ctx context.Context, clock func() time.Time, every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.RunSchedulerOnce(clock())
			}
		}
	}()
}

func (s *Service) setPaused(want bool) {
	if s.eng.Settings().Paused != want {
		s.TogglePause()
	}
}
