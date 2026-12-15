package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const keepDays = 400

type historyState struct {
	mu     sync.Mutex
	loaded bool
	days   map[string]map[string]int64
	dirty  bool
	timer  *time.Timer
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

func (s *Service) historyPath() string {
	return filepath.Join(filepath.Dir(s.themeDir), "history.json")
}

func (s *Service) loadHistory() {
	if s.hist.loaded {
		return
	}
	s.hist.loaded = true
	s.hist.days = map[string]map[string]int64{}
	if b, err := os.ReadFile(s.historyPath()); err == nil {
		json.Unmarshal(b, &s.hist.days)
	}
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
	s.hist.dirty = true
	if s.hist.timer == nil {
		s.hist.timer = time.AfterFunc(2*time.Second, s.flushHistory)
	}
}

func (s *Service) flushHistory() {
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	if s.hist.timer != nil {
		s.hist.timer.Stop()
		s.hist.timer = nil
	}
	if !s.hist.dirty {
		return
	}
	s.hist.dirty = false
	if b, err := json.Marshal(s.hist.days); err == nil {
		os.MkdirAll(filepath.Dir(s.historyPath()), 0o755)
		os.WriteFile(s.historyPath(), b, 0o600)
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
