package recipe

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

type fake struct{ pages map[string]string }

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := f.pages[r.URL.RequestURI()]
	if !ok {
		body, ok = f.pages[r.URL.Path]
	}
	if !ok {
		body = "STATUS 404"
	}
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Request: r}
	switch {
	case strings.HasPrefix(body, "REDIRECT "):
		resp.StatusCode = 302
		resp.Header.Set("Location", strings.TrimPrefix(body, "REDIRECT "))
		body = ""
	case strings.HasPrefix(body, "STATUS "):
		resp.StatusCode = 404
		body = ""
	}
	resp.Body = io.NopCloser(strings.NewReader(body))
	return resp, nil
}

func TestRecipesLoadAndHaveFixtures(t *testing.T) {
	rs, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range rs {
		if seen[r.Name] {
			t.Errorf("duplicate recipe %s", r.Name)
		}
		seen[r.Name] = true
		if r.Test == nil {
			t.Errorf("%s has no fixture", r.Name)
		}
	}
}

func TestEveryRecipeAgainstItsFixture(t *testing.T) {
	rs, _ := Load()
	h := &Hoster{Recipes: rs}
	for _, r := range rs {
		r := r
		t.Run(r.Name, func(t *testing.T) {
			c := &http.Client{Transport: fake{r.Test.Pages}, CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
			u, _ := url.Parse(r.Test.URL)
			if !h.Matches(u) {
				t.Fatalf("recipe does not match its own fixture url %s", u)
			}
			exp, err := h.Expand(context.Background(), c, u)
			if r.Test.Offline {
				if err != ErrOffline {
					t.Fatalf("want offline, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Test.Links) > 0 && !reflect.DeepEqual(exp.Links, r.Test.Links) {
				t.Fatalf("links %v want %v", exp.Links, r.Test.Links)
			}
			if r.Test.File != "" {
				if len(exp.Items) == 0 || exp.Items[0].URL != r.Test.File || (r.Test.Name != "" && exp.Items[0].Name != r.Test.Name) {
					t.Fatalf("items %+v want %s %s", exp.Items, r.Test.File, r.Test.Name)
				}
			}
		})
	}
}

func TestOfflineAnd404(t *testing.T) {
	rs, _ := Load()
	h := &Hoster{Recipes: rs}
	c := &http.Client{Transport: fake{map[string]string{}}}
	u, _ := url.Parse("https://tinyurl.com/zzz")
	if _, err := h.Expand(context.Background(), c, u); err != ErrOffline {
		t.Fatalf("%v", err)
	}
}

func TestMissingMarkerMeansOffline(t *testing.T) {
	rs, _ := Load()
	h := &Hoster{Recipes: rs}
	c := &http.Client{Transport: fake{map[string]string{"/aBc12.png": "<html>gone</html>"}}}
	u, _ := url.Parse("https://uploads.ru/aBc12.png")
	if _, err := h.Expand(context.Background(), c, u); err != ErrOffline {
		t.Fatalf("%v", err)
	}
}

func TestCookiesSetByAnEarlierStepAreSentLater(t *testing.T) {
	var seen string
	rt := roundTrip(func(r *http.Request) (*http.Response, error) {
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader("<a href=\"https://example.net/ok\">x</a>"))}
		if r.URL.Path == "/first" {
			resp.Header.Add("Set-Cookie", "age=1; Path=/")
		} else {
			seen = r.Header.Get("Cookie")
		}
		return resp, nil
	})
	r := &Recipe{Name: "cookie-test", Hosts: []string{"example.org"}, Steps: []Step{
		{Op: "get", URL: "https://example.org/first"},
		{Op: "get", URL: "https://example.org/second"},
		{Op: "httplinks", Var: "l", Skip: "example\\.org"},
		{Op: "link", Var: "l"},
	}}
	if err := r.compile(); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://example.org/start")
	exp, err := r.Run(context.Background(), &http.Client{Transport: rt}, u)
	if err != nil || len(exp.Links) != 1 || seen != "age=1" {
		t.Fatalf("%+v %v cookie=%q", exp, err, seen)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
