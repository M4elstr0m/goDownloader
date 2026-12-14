package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFeedGrabsOnlyNewMatchingItems(t *testing.T) {
	var round atomic.Int32
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := `<item><title>Show S01E01</title><guid>1</guid><enclosure url="http://files.example/s01e01.mkv"/></item>`
		if round.Load() >= 1 {
			items += `<item><title>Show S01E02</title><guid>2</guid><enclosure url="http://files.example/s01e02.mkv"/></item>` +
				`<item><title>Other thing</title><guid>3</guid><enclosure url="http://files.example/other.bin"/></item>`
		}
		fmt.Fprintf(w, `<rss version="2.0"><channel>%s</channel></rss>`, items)
	}))
	defer feed.Close()
	a, svc := newAPI(t)
	if _, err := svc.UpdateSettings(map[string]any{"feeds": []map[string]any{{"enabled": true, "url": feed.URL, "every": 5, "match": "S01E", "package": "Show"}}}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.CheckFeed(context.Background(), 0)
	if err != nil || res.New != 1 || res.Added != 0 {
		t.Fatalf("the first look only records what exists: %+v %v", res, err)
	}
	round.Store(1)
	res, err = svc.CheckFeed(context.Background(), 0)
	if err != nil || res.New != 2 || res.Added != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	links := svc.Links()
	if len(links) != 1 || !strings.Contains(links[0].URL, "s01e02") || links[0].Package != "Show" {
		t.Fatalf("%+v", links)
	}
	res, _ = svc.CheckFeed(context.Background(), 0)
	if res.New != 0 {
		t.Fatalf("items must not be taken twice: %+v", res)
	}
	if _, code := a.call("UpdateSettings", map[string]any{"feeds": []map[string]any{{"enabled": true, "url": "ftp://x", "every": 5}}}); code == http.StatusOK {
		t.Fatal("a non http feed was accepted")
	}
	if _, code := a.call("UpdateSettings", map[string]any{"feeds": []map[string]any{{"enabled": true, "url": feed.URL, "every": 1}}}); code == http.StatusOK {
		t.Fatal("an interval below 5 minutes was accepted")
	}
}

func TestFeedsRunOnTheirInterval(t *testing.T) {
	_, svc := newAPI(t)
	svc.UpdateSettings(map[string]any{"feeds": []map[string]any{{"enabled": true, "url": "http://127.0.0.1:1/a", "every": 10}, {"enabled": false, "url": "http://127.0.0.1:1/b", "every": 10}}})
	now := time.Now()
	if due := svc.feedsDue(now); len(due) != 1 {
		t.Fatalf("%v", due)
	}
	if due := svc.feedsDue(now.Add(9 * time.Minute)); len(due) != 0 {
		t.Fatal("polled too early")
	}
	if due := svc.feedsDue(now.Add(11 * time.Minute)); len(due) != 1 {
		t.Fatal("not polled after the interval")
	}
}
