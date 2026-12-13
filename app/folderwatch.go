package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"godownloader/engine"
)

type crawlJob struct {
	Text           string `json:"text"`
	PackageName    string `json:"packageName"`
	DownloadFolder string `json:"downloadFolder"`
	Comment        string `json:"comment"`
	AutoStart      any    `json:"autoStart"`
	Enabled        any    `json:"enabled"`
}

func truthy(v any, def bool) bool {
	switch x := v.(type) {
	case nil:
		return def
	case bool:
		return x
	case string:
		switch strings.ToUpper(strings.TrimSpace(x)) {
		case "TRUE", "1", "YES":
			return true
		case "FALSE", "0", "NO":
			return false
		}
		return def
	}
	return def
}

func parseCrawlJobs(data []byte) ([]crawlJob, error) {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "[") {
		var jobs []crawlJob
		if err := json.Unmarshal([]byte(trimmed), &jobs); err != nil {
			return nil, err
		}
		return jobs, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var job crawlJob
		if err := json.Unmarshal([]byte(trimmed), &job); err != nil {
			return nil, err
		}
		return []crawlJob{job}, nil
	}
	var jobs []crawlJob
	for _, block := range strings.Split(trimmed, "->NEW ENTRY<-") {
		kv := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if i := strings.IndexAny(line, "=:"); i > 0 {
				kv[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
			}
		}
		if kv["text"] == "" {
			continue
		}
		job := crawlJob{Text: kv["text"], PackageName: kv["packageName"], DownloadFolder: kv["downloadFolder"], Comment: kv["comment"]}
		if v, ok := kv["autoStart"]; ok {
			job.AutoStart = v
		}
		if v, ok := kv["enabled"]; ok {
			job.Enabled = v
		}
		jobs = append(jobs, job)
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("no crawl job found")
	}
	return jobs, nil
}

func (s *Service) ScanWatchFolder(ctx context.Context) int {
	dir := s.eng.Settings().WatchDir
	if dir == "" {
		return 0
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.crawljob"))
	added := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		jobs, err := parseCrawlJobs(data)
		suffix := ".added"
		if err != nil {
			s.eng.Logf("folder watch: %s: %v", filepath.Base(f), err)
			suffix = ".failed"
		}
		for _, j := range jobs {
			if !truthy(j.Enabled, true) {
				continue
			}
			links := s.Grab(ctx, j.Text, GrabOptions{Dir: j.DownloadFolder, Package: j.PackageName, Comment: j.Comment})
			added += len(links)
			if truthy(j.AutoStart, false) {
				var ids []int
				for _, l := range links {
					ids = append(ids, l.ID)
				}
				s.Commit(ids, true)
			}
		}
		os.Rename(f, f+suffix)
	}
	return added
}

func (s *Service) runWatchFolder(ctx context.Context, every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.ScanWatchFolder(ctx)
			}
		}
	}()
}

func (s *Service) ClipboardTick(ctx context.Context, text string) int {
	if !s.eng.Settings().ClipboardMonitor || text == "" {
		return 0
	}
	s.clipMu.Lock()
	same := text == s.lastClip
	s.lastClip = text
	s.clipMu.Unlock()
	if same {
		return 0
	}
	var urls []string
	for _, u := range engine.ExtractLinks(text) {
		if s.eng.Supported(u) {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return 0
	}
	return len(s.Grab(ctx, strings.Join(urls, "\n"), GrabOptions{Comment: "clipboard"}))
}

func (s *Service) RunClipboard(ctx context.Context, read func() (string, bool), every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if text, ok := read(); ok {
					s.ClipboardTick(ctx, text)
				}
			}
		}
	}()
}
