package app

import (
	"context"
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

func (s *Service) Handler() (http.Handler, error) {
	sub, err := fs.Sub(Assets, "frontend")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/captcha/widget", s.WidgetHandler())
	mux.Handle("/", http.FileServerFS(sub))
	mux.HandleFunc("GET /api/events", s.serveEvents)
	mux.HandleFunc("POST /api/{method}", s.serveCall)
	return guard(mux), nil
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

func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackName(hostOnly(r.Host)) && os.Getenv("GODL_ALLOW_REMOTE") != "1" {
			http.Error(w, "forbidden host", http.StatusForbidden)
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
		next.ServeHTTP(w, r)
	})
}

func (s *Service) serveCall(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("method")
	m := reflect.ValueOf(s).MethodByName(name)
	if !m.IsValid() || name == "Run" || name == "Handler" || name == "Engine" || name == "ServiceStartup" {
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
