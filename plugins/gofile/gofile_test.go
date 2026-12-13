package gofile

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fake struct {
	srv      *httptest.Server
	accounts atomic.Int32
	badWT    atomic.Int32
	h        *Hoster
	clock    time.Time
}

func newFake(t *testing.T) *fake {
	f := &fake{clock: time.Unix(1_800_000_000, 0)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /accounts", func(w http.ResponseWriter, r *http.Request) {
		n := f.accounts.Add(1)
		fmt.Fprintf(w, `{"status":"ok","data":{"token":"tok%d"}}`, n)
	})
	mux.HandleFunc("GET /contents/{id}", func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Header.Get("X-Website-Token") != websiteToken(auth, f.clock) {
			f.badWT.Add(1)
		}
		switch r.PathValue("id") {
		case "root":
			fmt.Fprintf(w, `{"status":"ok","data":{"type":"folder","name":"My Share","canAccess":true,"children":{
				"f1":{"id":"f1","type":"file","name":"a.zip","size":100,"link":"%[1]s/dl/%[2]s/a.zip"},
				"f2":{"id":"f2","type":"file","name":"b.txt","size":5,"link":"%[1]s/dl/%[2]s/b.txt"},
				"d1":{"id":"d1","type":"folder","name":"sub","code":"subcode"}}}}`, f.srv.URL, auth)
		case "subcode":
			fmt.Fprintf(w, `{"status":"ok","data":{"type":"folder","name":"sub","canAccess":true,"children":{
				"f3":{"id":"f3","type":"file","name":"c.bin","size":7,"link":"%s/dl/%s/c.bin"}}}}`, f.srv.URL, auth)
		case "locked":
			w.Write([]byte(`{"status":"ok","data":{"passwordStatus":"passwordRequired"}}`))
		case "private":
			w.Write([]byte(`{"status":"ok","data":{"type":"folder","canAccess":false}}`))
		case "empty":
			w.Write([]byte(`{"status":"ok","data":{"type":"folder","name":"e","canAccess":true,"children":{}}}`))
		default:
			w.Write([]byte(`{"status":"error-notFound","data":{}}`))
		}
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	host, _ := url.Parse(f.srv.URL)
	f.h = &Hoster{Hosts: []string{host.Hostname()}, API: f.srv.URL, Site: f.srv.URL, Now: func() time.Time { return f.clock }}
	return f
}

func parse(s string) *url.URL { u, _ := url.Parse(s); return u }

func TestMatches(t *testing.T) {
	h := New()
	for raw, want := range map[string]bool{
		"https://gofile.io/d/AbC123":   true,
		"https://gofile.io/?c=AbC123":  true,
		"https://gofile.io/":           false,
		"https://gofile.io/about":      false,
		"https://example.com/d/AbC123": false,
	} {
		if h.Matches(parse(raw)) != want {
			t.Errorf("%s", raw)
		}
	}
}

func TestExpandFolderWithSubfolderAndTokens(t *testing.T) {
	f := newFake(t)
	exp, err := f.h.Expand(context.Background(), http.DefaultClient, parse(f.srv.URL+"/d/root"))
	if err != nil || exp.Package != "My Share" || len(exp.Items) != 3 {
		t.Fatalf("%+v %v", exp, err)
	}
	names := []string{}
	for _, it := range exp.Items {
		names = append(names, it.Name)
	}
	if strings.Join(names, ",") != "a.zip,b.txt,c.bin" {
		t.Fatalf("%v", names)
	}
	it := exp.Items[0]
	if it.Header.Get("Cookie") != "accountToken=tok1" || !strings.HasSuffix(it.Header.Get("Referer"), "/") {
		t.Fatalf("download needs the account cookie and referer: %v", it.Header)
	}
	if !strings.Contains(it.Source, "?c=root#file=f1") || !strings.Contains(exp.Items[2].Source, "?c=subcode#file=f3") {
		t.Fatalf("%s %s", it.Source, exp.Items[2].Source)
	}
	if f.accounts.Load() != 1 {
		t.Fatalf("guest token must be created once, got %d", f.accounts.Load())
	}
	if f.badWT.Load() != 0 {
		t.Fatal("X-Website-Token did not match the upstream formula")
	}
}

func TestWebsiteTokenFormula(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	a, b := websiteToken("tok", at), websiteToken("tok", at.Add(3*time.Hour))
	if a == "" || len(a) != 64 {
		t.Fatal(a)
	}
	if a != websiteToken("tok", at) {
		t.Fatal("must be deterministic")
	}
	if websiteToken("other", at) == a {
		t.Fatal("must depend on the token")
	}
	_ = b
	if websiteToken("tok", at.Add(5*time.Hour)) == a {
		t.Fatal("must change with the 4 hour block")
	}
}

func TestLinkRefreshesBoundDownloadURL(t *testing.T) {
	f := newFake(t)
	exp, err := f.h.Expand(context.Background(), http.DefaultClient, parse(f.srv.URL+"/d/root"))
	if err != nil {
		t.Fatal(err)
	}
	old := exp.Items[1]
	f.clock = f.clock.Add(time.Hour)
	fresh, err := f.h.Link(context.Background(), http.DefaultClient, parse(old.Source), old)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.URL == old.URL || !strings.Contains(fresh.URL, "/dl/tok2/b.txt") || fresh.Header.Get("Cookie") != "accountToken=tok2" {
		t.Fatalf("download URLs are bound to the token and must be refreshed: %+v", fresh)
	}
	if f.badWT.Load() != 0 {
		t.Fatal("bad website token")
	}
}

func TestSingleFileLinkAndErrors(t *testing.T) {
	f := newFake(t)
	exp, err := f.h.Expand(context.Background(), http.DefaultClient, parse(f.srv.URL+"/?c=root#file=f2"))
	if err != nil || len(exp.Items) != 1 || exp.Items[0].Name != "b.txt" {
		t.Fatalf("%+v %v", exp, err)
	}
	for id, want := range map[string]string{"locked": "password", "private": "private", "empty": "empty", "nothere": "not found"} {
		if _, err := f.h.Expand(context.Background(), http.DefaultClient, parse(f.srv.URL+"/d/"+id)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
}
