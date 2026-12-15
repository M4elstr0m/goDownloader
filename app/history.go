package app

import (
	"sort"
	"sync"
	"time"
)

const keepDays = 400

type historyState struct {
	mu     sync.Mutex
	loaded bool
	days   map[string]map[string]int64
}

type HistoryDay struct {
	Date  string           `json:"date"`
	Total int64            `json:"total"`
	Hosts map[string]int64 `json:"hosts"`
}

type History struct {
	Days  []HistoryDay     `json:"days"`
	Hosts map[string]int64 `json:"hosts"`
	Total int64            `json:"total"`
}

// The history only covers the running program: nothing is read from or written to disk.
func (s *Service) loadHistory() {
	if s.hist.loaded {
		return
	}
	s.hist.loaded = true
	s.hist.days = map[string]map[string]int64{}
}

func (s *Service) ResetHistory() {
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	s.hist.loaded = true
	s.hist.days = map[string]map[string]int64{}
}

func (s *Service) recordHistory(host string, bytes int64, at time.Time) {
	if bytes <= 0 || host == "" {
		return
	}
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	s.loadHistory()
	day := at.Format("2006-01-02")
	if s.hist.days[day] == nil {
		s.hist.days[day] = map[string]int64{}
	}
	s.hist.days[day][host] += bytes
	if len(s.hist.days) > keepDays {
		keys := make([]string, 0, len(s.hist.days))
		for k := range s.hist.days {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[:len(keys)-keepDays] {
			delete(s.hist.days, k)
		}
	}
}

// History returns the bytes finished per day and host for the last days, oldest first, without gaps.
func (s *Service) History(days int) History {
	return s.historyAt(days, time.Now())
}

func (s *Service) historyAt(days int, now time.Time) History {
	if days < 1 {
		days = 1
	}
	if days > keepDays {
		days = keepDays
	}
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	s.loadHistory()
	out := History{Hosts: map[string]int64{}}
	for i := days - 1; i >= 0; i-- {
		date := now.AddDate(0, 0, -i).Format("2006-01-02")
		d := HistoryDay{Date: date, Hosts: map[string]int64{}}
		for h, n := range s.hist.days[date] {
			d.Hosts[h] = n
			d.Total += n
			out.Hosts[h] += n
		}
		out.Total += d.Total
		out.Days = append(out.Days, d)
	}
	return out
}
