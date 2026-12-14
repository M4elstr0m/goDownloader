package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"godownloader/captcha"
)

var fast = Config{Poll: 5 * time.Millisecond, Deadline: 2 * time.Second}

func TestTwoCaptchaSolvesImagesAndTokens(t *testing.T) {
	polls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/in.php", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("key") != "K" {
			w.Write([]byte(`{"status":0,"request":"ERROR_WRONG_USER_KEY"}`))
			return
		}
		switch r.Form.Get("method") {
		case "base64":
			if r.Form.Get("body") != "QUJD" {
				t.Errorf("body %q", r.Form.Get("body"))
			}
			w.Write([]byte(`{"status":1,"request":"77"}`))
		case "userrecaptcha":
			if r.Form.Get("googlekey") != "SK" || r.Form.Get("pageurl") != "https://x.example/p" {
				t.Errorf("%v", r.Form)
			}
			w.Write([]byte(`{"status":1,"request":"78"}`))
		}
	})
	mux.HandleFunc("/res.php", func(w http.ResponseWriter, r *http.Request) {
		polls++
		if polls == 1 {
			w.Write([]byte(`{"status":0,"request":"CAPCHA_NOT_READY"}`))
			return
		}
		if r.URL.Query().Get("id") == "77" {
			w.Write([]byte(`{"status":1,"request":"abc12"}`))
		} else {
			w.Write([]byte(`{"status":1,"request":"TOKEN"}`))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s := &TwoCaptcha{Config: fast, Key: "K", Base: srv.URL}
	got, err := s.Solve(context.Background(), captcha.Challenge{Kind: "image", Image: "data:image/png;base64,QUJD"})
	if err != nil || got != "abc12" {
		t.Fatalf("%q %v", got, err)
	}
	tok, err := s.Solve(context.Background(), captcha.Challenge{Kind: "recaptcha2", SiteKey: "SK", Page: "https://x.example/p"})
	if err != nil || tok != "TOKEN" {
		t.Fatalf("%q %v", tok, err)
	}
	if _, err := (&TwoCaptcha{Config: fast, Key: "bad", Base: srv.URL}).Solve(context.Background(), captcha.Challenge{Kind: "image", Image: "data:;base64,QUJD"}); err == nil || !strings.Contains(err.Error(), "WRONG_USER_KEY") {
		t.Fatalf("%v", err)
	}
	if _, err := s.Solve(context.Background(), captcha.Challenge{Kind: "weird"}); err != ErrUnsupported {
		t.Fatalf("%v", err)
	}
}

func TestAntiCaptchaAndCapMonsterShareTheTaskApi(t *testing.T) {
	var seenTypes []string
	mux := http.NewServeMux()
	mux.HandleFunc("/createTask", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ClientKey string         `json:"clientKey"`
			Task      map[string]any `json:"task"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.ClientKey != "K" {
			w.Write([]byte(`{"errorId":1,"errorCode":"ERROR_KEY_DOES_NOT_EXIST","errorDescription":"x"}`))
			return
		}
		seenTypes = append(seenTypes, req.Task["type"].(string))
		w.Write([]byte(`{"errorId":0,"taskId":5}`))
	})
	mux.HandleFunc("/getTaskResult", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"errorId":0,"status":"ready","solution":{"text":"xyz","gRecaptchaResponse":"TOK"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, s := range []*AntiCaptcha{{Config: fast, Key: "K", Base: srv.URL, Name: "anti"}, {Config: fast, Key: "K", Base: srv.URL, Name: "capmonster"}} {
		if got, err := s.Solve(context.Background(), captcha.Challenge{Kind: "image", Image: "data:;base64,QUJD"}); err != nil || got != "xyz" {
			t.Fatalf("%q %v", got, err)
		}
		if _, err := s.Solve(context.Background(), captcha.Challenge{Kind: "hcaptcha", SiteKey: "k", Page: "https://x"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(seenTypes) != 4 || seenTypes[0] != "ImageToTextTask" || seenTypes[1] != "HCaptchaTaskProxyless" {
		t.Fatalf("%v", seenTypes)
	}
	bad := &AntiCaptcha{Config: fast, Key: "no", Base: srv.URL, Name: "anti"}
	if _, err := bad.Solve(context.Background(), captcha.Challenge{Kind: "image", Image: "data:;base64,QUJD"}); err == nil || !strings.Contains(err.Error(), "KEY_DOES_NOT_EXIST") {
		t.Fatalf("%v", err)
	}
}

func TestTesseractRunsTheBinaryAndRejectsOtherKinds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "tesseract")
	os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\necho ' aB 7x '\n"), 0o755)
	got, err := Tesseract{Binary: bin}.Solve(context.Background(), captcha.Challenge{Kind: "image", Image: "data:;base64,QUJD"})
	if err != nil || got != "aB7x" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := (Tesseract{Binary: bin}).Solve(context.Background(), captcha.Challenge{Kind: "recaptcha2"}); err != ErrUnsupported {
		t.Fatal(err)
	}
	if _, err := (Tesseract{Binary: filepath.Join(dir, "missing")}).Solve(context.Background(), captcha.Challenge{Kind: "image", Image: "data:;base64,QUJD"}); err == nil {
		t.Fatal("missing binary accepted")
	}
}

type fixed struct {
	ans string
	err error
}

func (f fixed) Solve(context.Context, captcha.Challenge) (string, error) { return f.ans, f.err }

func TestChainFallsBackToTheHumanWindow(t *testing.T) {
	var logged []error
	c := Chain{Solvers: []captcha.Solver{fixed{err: ErrUnsupported}, fixed{err: context.DeadlineExceeded}, fixed{ans: "ok"}}, Fallback: fixed{ans: "human"}, OnError: func(e error) { logged = append(logged, e) }}
	if got, _ := c.Solve(context.Background(), captcha.Challenge{}); got != "ok" || len(logged) != 1 {
		t.Fatalf("%q %v", got, logged)
	}
	c = Chain{Solvers: []captcha.Solver{fixed{err: ErrUnsupported}}, Fallback: fixed{ans: "human"}}
	if got, _ := c.Solve(context.Background(), captcha.Challenge{}); got != "human" {
		t.Fatal(got)
	}
	if _, err := (Chain{}).Solve(context.Background(), captcha.Challenge{}); err == nil {
		t.Fatal("empty chain solved")
	}
}
