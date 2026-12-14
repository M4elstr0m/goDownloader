package automation

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTargetsAreSentTheRightPayload(t *testing.T) {
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got[r.URL.Path] = string(b) + "|" + r.Header.Get("Content-Type") + "|" + r.Header.Get("Title")
	}))
	defer srv.Close()
	m := Message{Event: "finish", Text: "movie.mkv done", Name: "movie.mkv", Host: "files.example", Size: 42}
	for _, tgt := range []Target{{Kind: KindWebhook, URL: srv.URL + "/hook"}, {Kind: KindDiscord, URL: srv.URL + "/discord"}, {Kind: KindNtfy, URL: srv.URL + "/topic"}} {
		if err := Send(context.Background(), srv.Client(), tgt, m); err != nil {
			t.Fatalf("%s: %v", tgt.Kind, err)
		}
	}
	var w Message
	json.Unmarshal([]byte(strings.Split(got["/hook"], "|")[0]), &w)
	if w.Event != "finish" || w.Name != "movie.mkv" || w.Size != 42 {
		t.Fatalf("%q", got["/hook"])
	}
	if !strings.HasPrefix(got["/discord"], `{"content":"movie.mkv done"}|application/json`) {
		t.Fatalf("%q", got["/discord"])
	}
	if got["/topic"] != "movie.mkv done|text/plain|goDownloader" {
		t.Fatalf("%q", got["/topic"])
	}
}

func TestSendRetriesServerErrorsOnlyOnce(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	if err := Send(context.Background(), srv.Client(), Target{Kind: KindWebhook, URL: srv.URL}, Message{}); err == nil || n.Load() != 2 {
		t.Fatalf("%v after %d tries", err, n.Load())
	}
	n.Store(0)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n.Add(1); http.Error(w, "no", 403) }))
	defer bad.Close()
	if err := Send(context.Background(), bad.Client(), Target{Kind: KindWebhook, URL: bad.URL}, Message{}); err == nil || n.Load() != 1 {
		t.Fatalf("a client error must not be retried: %v %d", err, n.Load())
	}
}

func TestTargetValidationAndMasking(t *testing.T) {
	for name, tg := range map[string]Target{
		"plain http to the internet": {Kind: KindWebhook, URL: "http://example.com/x"},
		"unknown kind":               {Kind: "sms", URL: "https://a"},
		"telegram without chat":      {Kind: KindTelegram, URL: "123:abc"},
		"telegram url":               {Kind: KindTelegram, URL: "https://x/123:abc", Chat: "1"},
		"bad event":                  {Kind: KindNtfy, URL: "https://ntfy.sh/t", Events: []string{"nuke"}},
		"no host":                    {Kind: KindDiscord, URL: "https://"},
	} {
		if ValidateTarget(tg) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for _, tg := range []Target{{Kind: KindWebhook, URL: "http://192.168.1.5:8080/x"}, {Kind: KindNtfy, URL: "http://localhost:80/t"}, {Kind: KindTelegram, URL: "123:abc", Chat: "9", Events: []string{"idle"}}} {
		if err := ValidateTarget(tg); err != nil {
			t.Errorf("%+v: %v", tg, err)
		}
	}
	m := Target{Kind: KindDiscord, URL: "https://discord.com/api/webhooks/1/SECRET"}.Masked()
	if strings.Contains(m.URL, "SECRET") || m.URL != "https://discord.com/..." {
		t.Fatalf("%q", m.URL)
	}
	if tg := (Target{Kind: KindTelegram, URL: "1:SECRET"}).Masked(); tg.URL == "1:SECRET" {
		t.Fatal("bot token shown")
	}
	on, off := Target{Enabled: true, Events: []string{"idle"}}, Target{Enabled: false, Events: []string{"idle"}}
	if !on.Wants("idle") || off.Wants("idle") {
		t.Fatal("Wants")
	}
}
