package plugin

import (
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"unicode"
)

func FileName(h http.Header, u *url.URL) string {
	if cd := h.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if n := Sanitize(params["filename"]); n != "" {
				return n
			}
		}
	}
	if n := Sanitize(path.Base(u.Path)); n != "" && u.Path != "" && u.Path != "/" {
		return n
	}
	if n := Sanitize(u.Hostname()); n != "" {
		return n
	}
	return "download"
}

func Sanitize(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			return '_'
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimLeft(name, ". \t\r\n"), ". \t\r\n")
	if name == "" || name == "." || name == ".." {
		return ""
	}
	if len(name) > 200 {
		ext := path.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:200-len(ext)] + ext
	}
	return name
}
