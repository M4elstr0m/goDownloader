package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"godownloader/engine"
	"godownloader/feeds"
)

const maxSeen = 2000

type feedState struct {
	mu      sync.Mutex
	seen    map[string][]string
	lastRun map[string]time.Time
	loaded  bool
}

type FeedResult struct {
	New   int `json:"new"`
	Added int `json:"added"`
}

func (s *Service) feedStatePath() string {
	return filepath.Join(filepath.Dir(s.themeDir), "feeds-seen.json")
}

func (s *Service) loadFeedState() {
	if s.feedSt.loaded {
		return
	}
	s.feedSt.loaded = true
	s.feedSt.seen = map[string][]string{}
	s.feedSt.lastRun = map[string]time.Time{}
	if b, err := os.ReadFile(s.feedStatePath()); err == nil {
		json.Unmarshal(b, &s.feedSt.seen)
	}
}

func (s *Service) saveFeedState() {
	b, err := json.Marshal(s.feedSt.seen)
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(s.feedStatePath()), 0o755)
	os.WriteFile(s.feedStatePath(), b, 0o600)
}

func (s *Service) fetchFeed(ctx context.Context, raw string) ([]feeds.Item, error) {
	if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("not an http feed address")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml")
	resp, err := s.eng.Client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	return feeds.Parse(resp.Body)
}

func (s *Service) pollFeed(ctx context.Context, f engine.Feed) (FeedResult, error) {
	items, err := s.fetchFeed(ctx, strings.TrimSpace(f.URL))
	if err != nil {
		return FeedResult{}, err
	}
	var match *regexp.Regexp
	if f.Match != "" {
		match, _ = regexp.Compile("(?i)" + f.Match)
	}
	s.feedSt.mu.Lock()
	s.loadFeedState()
	key := strings.TrimSpace(f.URL)
	known := map[string]bool{}
	for _, id := range s.feedSt.seen[key] {
		known[id] = true
	}
	first := len(s.feedSt.seen[key]) == 0
	var fresh []feeds.Item
	for _, it := range items {
		if it.ID == "" || known[it.ID] {
			continue
		}
		known[it.ID] = true
		s.feedSt.seen[key] = append(s.feedSt.seen[key], it.ID)
		fresh = append(fresh, it)
	}
	if n := len(s.feedSt.seen[key]); n > maxSeen {
		s.feedSt.seen[key] = s.feedSt.seen[key][n-maxSeen:]
	}
	s.saveFeedState()
	s.feedSt.mu.Unlock()

	res := FeedResult{New: len(fresh)}
	if first && !f.Existing {
		return res, nil
	}
	for _, it := range fresh {
		if match != nil && !match.MatchString(it.Title) && !match.MatchString(strings.Join(it.Links, " ")) {
			continue
		}
		if len(it.Links) == 0 {
			continue
		}
		pkg := f.Package
		if pkg == "" {
			pkg = it.Title
		}
		added := s.Grab(ctx, strings.Join(it.Links, "\n"), GrabOptions{Package: pkg, Comment: "feed: " + hostOf(key)})
		res.Added += len(added)
	}
	return res, nil
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Hostname()
	}
	return raw
}

func (s *Service) CheckFeed(ctx context.Context, index int) (FeedResult, error) {
	list := s.eng.Settings().Feeds
	if index < 0 || index >= len(list) {
		return FeedResult{}, errors.New("no such feed")
	}
	res, err := s.pollFeed(ctx, list[index])
	if err != nil {
		s.eng.Logf("feed %s: %v", hostOf(list[index].URL), err)
	}
	return res, err
}

func (s *Service) feedsDue(now time.Time) []engine.Feed {
	var due []engine.Feed
	s.feedSt.mu.Lock()
	defer s.feedSt.mu.Unlock()
	s.loadFeedState()
	for _, f := range s.eng.Settings().Feeds {
		if !f.Enabled {
			continue
		}
		key := strings.TrimSpace(f.URL)
		if last, ok := s.feedSt.lastRun[key]; ok && now.Sub(last) < time.Duration(f.Every)*time.Minute {
			continue
		}
		s.feedSt.lastRun[key] = now
		due = append(due, f)
	}
	return due
}

func (s *Service) runFeeds(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		for _, f := range s.feedsDue(time.Now()) {
			if _, err := s.pollFeed(ctx, f); err != nil {
				s.eng.Logf("feed %s: %v", hostOf(f.URL), err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
