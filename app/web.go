package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
)

var (
	ctxType = reflect.TypeFor[context.Context]()
	errType = reflect.TypeFor[error]()
)

func (s *Service) Handler() (http.Handler, error) { return s.handler(false) }

func (s *Service) handler(anyHost bool) (http.Handler, error) {
	sub, err := fs.Sub(Assets, "frontend")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/captcha/widget", s.WidgetHandler())
	mux.Handle("/", http.FileServerFS(sub))
	mux.HandleFunc("GET /api/events", s.serveEvents)
	mux.HandleFunc("POST /api/{method}", s.serveCall)
	s.mountV1(mux)
	return guardHosts(mux, anyHost), nil
}

var desktopOnly = map[string]bool{"SetHooks": true, "TestHook": true, "AddNotifyTarget": true, "RemoveNotifyTarget": true, "EnableNotifyTarget": true, "TestNotifyTarget": true, "EncryptPath": true, "DecryptPath": true, "PickFile": true, "Restart": true, "ClipboardLinks": true}

var internalMethods = map[string]bool{
	"Run": true, "Handler": true, "Engine": true, "ServiceStartup": true, "CNLHandler": true, "WidgetHandler": true,
	"AssetHandler": true, "RunScheduler": true, "RunSchedulerOnce": true, "RunClipboard": true, "ClipboardTick": true,
	"ScanWatchFolder": true, "SetPromoConfig": true, "SetRandom": true, "SetFrameless": true, "SetDesktop": true, "ExposeDesktopOnlyForTests": true, "SetSpeedtestRunner": true, "SetRestartSpawner": true,
}

const maxAPIBody = 16 << 20

func NewWebToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func WithToken(next http.Handler, token string) http.Handler {
	return WithTokenCheck(next, token, func(a string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(token)) == 1 })
}

// WithTokenCheck authorises requests with any value for which same returns true, and gives the cookie the value token.
func WithTokenCheck(next http.Handler, token string, same func(string) bool) http.Handler {
	const cookie = "godl_token"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(cookie); err == nil && same(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		if t := r.URL.Query().Get("token"); r.Method == http.MethodGet && same(t) {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			q := r.URL.Query()
			q.Del("token")
			u := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
			w.Header().Set("Referrer-Policy", "no-referrer")
			http.Redirect(w, r, u.String(), http.StatusSeeOther)
			return
		}
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") && same(strings.TrimPrefix(h, "Bearer ")) {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "unauthorized: open the address printed at start, it carries the access token", http.StatusUnauthorized)
	})
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

func isLoopbackName(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func CheckListenAddr(addr string) error {
	if os.Getenv("GODL_ALLOW_REMOTE") == "1" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !isLoopbackName(host) {
		return fmt.Errorf("refusing to listen on %q: the web UI has no login, bind to 127.0.0.1 or set GODL_ALLOW_REMOTE=1 and protect it yourself", addr)
	}
	return nil
}

func guard(next http.Handler) http.Handler { return guardHosts(next, false) }

func guardHosts(next http.Handler, anyHost bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !anyHost && !isLoopbackName(hostOnly(r.Host)) && os.Getenv("GODL_ALLOW_REMOTE") != "1" {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, maxAPIBody)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) serveCall(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("method")
	m := reflect.ValueOf(s).MethodByName(name)
	if !m.IsValid() || internalMethods[name] || (desktopOnly[name] && !s.exposeDesktopOnly) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown method " + name})
		return
	}
	var raw []json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil && err.Error() != "EOF" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	t := m.Type()
	var args []reflect.Value
	idx := 0
	for i := 0; i < t.NumIn(); i++ {
		if t.In(i) == ctxType {
			args = append(args, reflect.ValueOf(r.Context()))
			continue
		}
		if idx >= len(raw) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("%s: missing argument %d", name, idx+1)})
			return
		}
		v := reflect.New(t.In(i))
		if err := json.Unmarshal(raw[idx], v.Interface()); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("%s argument %d: %v", name, idx+1, err)})
			return
		}
		args = append(args, v.Elem())
		idx++
	}
	out := m.Call(args)
	var result any
	for _, o := range out {
		if o.Type() == errType {
			if !o.IsNil() {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": o.Interface().(error).Error()})
				return
			}
			continue
		}
		result = o.Interface()
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Service) serveEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, unsub := s.subscribeWeb()
	defer unsub()
	fmt.Fprint(w, ": ready\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", strings.ReplaceAll(string(b), "\n", ""))
			fl.Flush()
		}
	}
}
