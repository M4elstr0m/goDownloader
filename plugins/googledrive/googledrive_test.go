package googledrive

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const fid = "1AbCdEfGhIjKlMnOpQrStUv"

func setup(t *testing.T) (*Hoster, *httptest.Server) {
	mux := http.NewServeMux()
	mux.HandleFunc("/uc", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		switch {
		case id == fid && r.URL.Query().Get("confirm") == "":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><form>too big to scan <a href="/uc?export=download&amp;id=` + fid + `&amp;confirm=t&amp;uuid=77">Download anyway</a></form>` +
				`<a href="` + "http://" + r.Host + `/uc?export=download&amp;id=` + fid + `&amp;confirm=t&amp;uuid=77">x</a></html>`))
		case id == fid:
			w.Header().Set("Content-Disposition", `attachment; filename="big file.iso"`)
			w.Header().Set("Content-Range", "bytes 0-0/9999999")
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte("x"))
		case id == "small000000000000000":
			w.Header().Set("Content-Disposition", `attachment; filename="small.txt"`)
			w.Header().Set("Content-Length", "12")
			w.Write([]byte("hello world!"))
		case id == "quota00000000000000":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<p class="error-subcaption">Too many users have viewed or downloaded this file recently. Please try accessing the file again later.</p>`))
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html>Sorry, the file you have requested does not exist.</html>`))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	host, _ := url.Parse(srv.URL)
	return &Hoster{Hosts: []string{host.Hostname()}, Base: srv.URL}, srv
}

func resolve(t *testing.T, h *Hoster, raw string) (string, int64, error) {
	u, _ := url.Parse(raw)
	r, err := h.Resolve(context.Background(), http.DefaultClient, u)
	if err != nil {
		return "", 0, err
	}
	return r.Name, r.Size, nil
}

func TestMatches(t *testing.T) {
	h := New()
	for u, want := range map[string]bool{
		"https://drive.google.com/file/d/" + fid + "/view?usp=sharing": true,
		"https://drive.google.com/open?id=" + fid:                      true,
		"https://docs.google.com/uc?id=" + fid + "&export=download":    true,
		"https://drive.usercontent.google.com/download?id=" + fid:      true,
		"https://drive.google.com/drive/folders/" + fid:                false,
		"https://drive.google.com/":                                    false,
		"https://example.com/file/d/" + fid:                            false,
	} {
		p, _ := url.Parse(u)
		if h.Matches(p) != want {
			t.Errorf("%s want %v", u, want)
		}
	}
}

func TestDirectSmallFile(t *testing.T) {
	h, srv := setup(t)
	name, size, err := resolve(t, h, srv.URL+"/file/d/small000000000000000/view")
	if err != nil || name != "small.txt" || size != 12 {
		t.Fatalf("%s %d %v", name, size, err)
	}
}

func TestLargeFileNeedsConfirmation(t *testing.T) {
	h, srv := setup(t)
	name, size, err := resolve(t, h, srv.URL+"/open?id="+fid)
	if err != nil || name != "big file.iso" || size != 9999999 {
		t.Fatalf("%s %d %v", name, size, err)
	}
}

func TestQuotaAndMissing(t *testing.T) {
	h, srv := setup(t)
	if _, _, err := resolve(t, h, srv.URL+"/open?id=quota00000000000000"); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("%v", err)
	}
	if _, _, err := resolve(t, h, srv.URL+"/open?id=missing0000000000000"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
}
