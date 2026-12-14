package app

import (
	"context"
	"time"

	"godownloader/engine"
)

func (s *Service) staleLinkIDs() []int {
	var ids []int
	for _, l := range s.eng.Links() {
		if l.State == engine.Finished || l.State == engine.Downloading {
			continue
		}
		if !l.Online || l.State == engine.Failed {
			ids = append(ids, l.ID)
		}
	}
	return ids
}

func (s *Service) healthTick(ctx context.Context, now time.Time) int {
	hours := s.eng.Settings().RecheckHours
	if hours <= 0 {
		return 0
	}
	if !s.health.last.IsZero() && now.Sub(s.health.last) < time.Duration(hours)*time.Hour {
		return 0
	}
	s.health.last = now
	ids := s.staleLinkIDs()
	if len(ids) == 0 {
		return 0
	}
	online := s.eng.Recheck(ctx, ids)
	s.eng.Logf("link health: %d of %d offline or failed links are online again", online, len(ids))
	return online
}

func (s *Service) runHealth(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.healthTick(ctx, time.Now())
		}
	}
}
