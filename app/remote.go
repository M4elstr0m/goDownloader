package app

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"godownloader/engine"
)

const (
	defaultRemotePort = 9667
	remoteSecretKey   = "godownloader-remote-token-hash"
)

type remoteState struct {
	mu   sync.Mutex
	srv  *http.Server
	addr string
	want string
}

type RemoteStatus struct {
	Enabled  bool   `json:"enabled"`
	Addr     string `json:"addr"`
	LAN      bool   `json:"lan"`
	HasToken bool   `json:"hasToken"`
	Error    string `json:"error,omitempty"`
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// NewRemoteToken makes a new access token, keeps only its hash, and returns the token once.
func (s *Service) NewRemoteToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	if err := s.secrets.Set(remoteSecretKey, hashToken(token)); err != nil {
		return "", fmt.Errorf("the token could not be stored: %w", err)
	}
	return token, nil
}

func (s *Service) remoteTokenOK(presented string) bool {
	want, err := s.secrets.Get(remoteSecretKey)
	if err != nil || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(presented)), []byte(want)) == 1
}

func (s *Service) remoteHandler() (http.Handler, error) {
	h, err := s.handler(true)
	if err != nil {
		return nil, err
	}
	return WithTokenCheck(h, "", s.remoteTokenOK), nil
}

func (s *Service) ApplyRemote() error {
	st := s.eng.Settings()
	port := st.RemotePort
	if port == 0 {
		port = defaultRemotePort
	}
	host := "127.0.0.1"
	if st.RemoteLAN {
		host = "0.0.0.0"
	}
	want := net.JoinHostPort(host, fmt.Sprint(port))
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	if s.remote.srv != nil && (!st.RemoteAPI || s.remote.want != want) {
		s.remote.srv.Close()
		s.remote.srv, s.remote.addr, s.remote.want = nil, "", ""
	}
	if !st.RemoteAPI || s.remote.srv != nil {
		return nil
	}
	if !s.hasRemoteToken() {
		return errors.New("create an access token first")
	}
	h, err := s.remoteHandler()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", want)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	s.remote.srv, s.remote.addr, s.remote.want = srv, ln.Addr().String(), want
	go srv.Serve(ln)
	return nil
}

func (s *Service) hasRemoteToken() bool {
	v, err := s.secrets.Get(remoteSecretKey)
	return err == nil && v != ""
}

func (s *Service) RemoteStatus() RemoteStatus {
	st := s.eng.Settings()
	s.remote.mu.Lock()
	addr := s.remote.addr
	s.remote.mu.Unlock()
	return RemoteStatus{Enabled: st.RemoteAPI, Addr: addr, LAN: st.RemoteLAN, HasToken: s.hasRemoteToken()}
}

func (s *Service) closeRemote() {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	if s.remote.srv != nil {
		s.remote.srv.Close()
		s.remote.srv = nil
	}
}

type v1Status struct {
	Version     string `json:"version"`
	Running     bool   `json:"running"`
	Speed       int64  `json:"speed"`
	Total       int    `json:"total"`
	Downloading int    `json:"downloading"`
	Finished    int    `json:"finished"`
	Failed      int    `json:"failed"`
}

func (s *Service) mountV1(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		out := v1Status{Version: s.Version, Running: s.eng.Running()}
		for _, l := range s.eng.Links() {
			out.Total++
			switch l.State {
			case engine.Downloading:
				out.Downloading++
				out.Speed += l.Speed
			case engine.Finished:
				out.Finished++
			case engine.Failed:
				out.Failed++
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /api/v1/links", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.eng.Links())
	})
	mux.HandleFunc("POST /api/v1/links", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			URLs    []string `json:"urls"`
			Text    string   `json:"text"`
			Package string   `json:"package"`
			Comment string   `json:"comment"`
			Start   bool     `json:"start"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		text := in.Text + "\n" + strings.Join(in.URLs, "\n")
		added := s.Grab(r.Context(), text, GrabOptions{Package: in.Package, Comment: in.Comment})
		if in.Start && len(added) > 0 {
			ids := make([]int, len(added))
			for i, l := range added {
				ids[i] = l.ID
			}
			s.Commit(ids, true)
		}
		writeJSON(w, http.StatusOK, map[string]any{"added": added})
	})
	mux.HandleFunc("POST /api/v1/start", func(w http.ResponseWriter, r *http.Request) {
		s.Start()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/v1/stop", func(w http.ResponseWriter, r *http.Request) {
		s.Stop()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
