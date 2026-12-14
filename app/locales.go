package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var localeCode = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)

const maxLocaleBytes = 1 << 20

type LocaleInfo struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (s *Service) userLocaleDir() string { return filepath.Join(filepath.Dir(s.themeDir), "locales") }

func parseLocale(b []byte) (map[string]string, error) {
	if len(b) > maxLocaleBytes {
		return nil, errors.New("translation file is too large")
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Service) Locales() []LocaleInfo {
	names := map[string]string{}
	add := func(code string, b []byte) {
		if !localeCode.MatchString(code) {
			return
		}
		m, err := parseLocale(b)
		if err != nil {
			return
		}
		name := m["_name"]
		if name == "" {
			name = code
		}
		names[code] = name
	}
	if entries, err := fs.ReadDir(Assets, "frontend/locales"); err == nil {
		for _, en := range entries {
			if b, err := fs.ReadFile(Assets, "frontend/locales/"+en.Name()); err == nil {
				add(strings.TrimSuffix(en.Name(), ".json"), b)
			}
		}
	}
	if entries, err := os.ReadDir(s.userLocaleDir()); err == nil {
		for _, en := range entries {
			if en.IsDir() || !strings.HasSuffix(en.Name(), ".json") {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(s.userLocaleDir(), en.Name())); err == nil {
				add(strings.TrimSuffix(en.Name(), ".json"), b)
			}
		}
	}
	out := make([]LocaleInfo, 0, len(names))
	for c, n := range names {
		out = append(out, LocaleInfo{c, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func (s *Service) LocaleStrings(code string) (map[string]string, error) {
	if !localeCode.MatchString(code) {
		return nil, errors.New("unknown language")
	}
	out := map[string]string{}
	found := false
	if b, err := fs.ReadFile(Assets, "frontend/locales/"+code+".json"); err == nil {
		if m, err := parseLocale(b); err == nil {
			found = true
			for k, v := range m {
				out[k] = v
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.userLocaleDir(), code+".json")); err == nil {
		if m, err := parseLocale(b); err == nil {
			found = true
			for k, v := range m {
				out[k] = v
			}
		}
	}
	if !found {
		return nil, errors.New("unknown language")
	}
	return out, nil
}
