package directhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func mustURL(t *testing.T, s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func server() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/file.zip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-0/12345")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte("x"))
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dl/real%20name.iso", http.StatusFound)
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		w.Write([]byte("0123456789"))
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte("<html>hello</html>"))
	})
	mux.HandleFunc("/attach", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Disposition", `attachment; filename="export.html"`)
		w.Write([]byte("<html>data</html>"))
	})
	mux.HandleFunc("/secret", func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "bob" || p != "pw" {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Length", "3")
		w.Write([]byte("abc"))
	})
	mux.HandleFunc("/gone", http.NotFound)
	mux.HandleFunc("/pub/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pub/" {
			w.Header().Set("Content-Length", "5")
			w.Write([]byte("12345"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Index of /pub/</title></head><body><h1>Index of /pub/</h1>
<a href="?C=N;O=D">Name</a><a href="/">Parent Directory</a><a href="sub/">sub/</a>
<a href="b%20file.txt">b file.txt</a><a href="a.bin">a.bin</a><a href="http://elsewhere.example/x.bin">x</a></body></html>`))
	})
	mux.HandleFunc("/plain/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html><a href='a.bin'>a</a></html>"))
	})
	return httptest.NewServer(mux)
}

func TestResolveSizeFromContentRangeAndRedirect(t *testing.T) {
	s := server()
	defer s.Close()
	r, err := Hoster{}.Resolve(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/file.zip"))
	if err != nil || r.Size != 12345 || r.Name != "file.zip" {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Hoster{}.Resolve(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/redirect"))
	if err != nil || r.Name != "real name.iso" || !strings.HasSuffix(r.URL, "/dl/real%20name.iso") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestErrors(t *testing.T) {
	s := server()
	defer s.Close()
	if _, err := (Hoster{}).Resolve(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/gone")); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("want 404 error, got %v", err)
	}
	if _, err := (Hoster{}).Resolve(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/page")); err != ErrNotAFile {
		t.Fatalf("html page must not be a file: %v", err)
	}
	r, err := Hoster{}.Resolve(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/attach"))
	if err != nil || r.Name != "export.html" {
		t.Fatalf("html sent as attachment is a file: %+v %v", r, err)
	}
	if _, err := (Hoster{}).Resolve(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/secret")); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("want 401, got %v", err)
	}
}

func TestBasicAuthFromURL(t *testing.T) {
	s := server()
	defer s.Close()
	u := mustURL(t, strings.Replace(s.URL, "http://", "http://bob:pw@", 1)+"/secret")
	r, err := Hoster{}.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.URL, "bob") {
		t.Fatal("credentials must not stay in the stored URL")
	}
	if r.Header.Get("Authorization") == "" {
		t.Fatal("authorization header must travel with the link")
	}
}

func TestDirectoryIndexExpansion(t *testing.T) {
	s := server()
	defer s.Close()
	exp, err := Hoster{}.Expand(context.Background(), http.DefaultClient, mustURL(t, s.URL+"/pub/"))
	if err != nil || exp == nil {
		t.Fatalf("%v %v", exp, err)
	}
	if exp.Package != "pub" {
		t.Fatalf("package %q", exp.Package)
	}
	var names []string
	for _, it := range exp.Items {
		names = append(names, it.Name)
	}
	if strings.Join(names, ",") != "a.bin,b file.txt" {
		t.Fatalf("files: %v", names)
	}
	if exp.Items[0].Size != 5 {
		t.Fatalf("sizes must be probed: %d", exp.Items[0].Size)
	}
}

func TestExpandIgnoresNonIndexes(t *testing.T) {
	s := server()
	defer s.Close()
	for _, p := range []string{"/file.zip", "/plain/"} {
		exp, err := Hoster{}.Expand(context.Background(), http.DefaultClient, mustURL(t, s.URL+p))
		if err != nil || exp != nil {
			t.Fatalf("%s: %v %v", p, exp, err)
		}
	}
}
