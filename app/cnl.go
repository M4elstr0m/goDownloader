package app

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const defaultCNLPort = 9666

var jkKey = regexp.MustCompile(`['"]([0-9a-fA-F]{32})['"]`)

func decryptCNL(jk, crypted string) (string, error) {
	m := jkKey.FindStringSubmatch(jk)
	if m == nil {
		return "", errors.New("no 128 bit key in jk")
	}
	key, err := hex.DecodeString(m[1])
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(crypted), ""))
	if err != nil {
		return "", fmt.Errorf("crypted is not base64: %w", err)
	}
	if len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return "", errors.New("crypted has a wrong length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, key).CryptBlocks(out, raw)
	return strings.TrimRight(string(out), "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f\x10"), nil
}

func loopbackHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func (s *Service) CNLHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/jdcheck.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprint(w, "jdownloader=true;\nvar version='"+s.Version+"';")
	})
	mux.HandleFunc("/flash/add", s.cnlAdd(false))
	mux.HandleFunc("/flash/addcrypted2", s.cnlAdd(true))
	mux.HandleFunc("/flash/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "goDownloader Click'n'Load") })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "goDownloader Click'n'Load") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		mux.ServeHTTP(w, r)
	})
}

func (s *Service) cnlAdd(encrypted bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		var text string
		if encrypted {
			var err error
			text, err = decryptCNL(r.FormValue("jk"), r.FormValue("crypted"))
			if err != nil {
				http.Error(w, "could not decrypt: "+err.Error(), http.StatusBadRequest)
				return
			}
		} else {
			text = r.FormValue("urls")
		}
		links := s.Grab(r.Context(), text, GrabOptions{Package: strings.TrimSpace(r.FormValue("package")), Comment: strings.TrimSpace(r.FormValue("source"))})
		if len(links) == 0 {
			http.Error(w, "no links found", http.StatusBadRequest)
			return
		}
		s.cnlAdded.Add(int64(len(links)))
		fmt.Fprint(w, "success\r\n")
	}
}

func (s *Service) ApplyClickNLoad() error {
	st := s.eng.Settings()
	s.cnlMu.Lock()
	defer s.cnlMu.Unlock()
	port := st.ClickNLoadPort
	if port == 0 {
		port = defaultCNLPort
	}
	want := fmt.Sprintf("127.0.0.1:%d", port)
	if s.cnlListen != "" {
		want = s.cnlListen
	}
	if s.cnlSrv != nil && (!st.ClickNLoad || s.cnlWant != want) {
		s.cnlSrv.Close()
		s.cnlSrv, s.cnlAddr, s.cnlWant = nil, "", ""
	}
	if !st.ClickNLoad || s.cnlSrv != nil {
		return nil
	}
	ln, err := net.Listen("tcp", want)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.CNLHandler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute}
	s.cnlSrv, s.cnlAddr, s.cnlWant = srv, ln.Addr().String(), want
	go srv.Serve(ln)
	return nil
}

func (s *Service) ClickNLoadAddr() string {
	s.cnlMu.Lock()
	defer s.cnlMu.Unlock()
	return s.cnlAddr
}
