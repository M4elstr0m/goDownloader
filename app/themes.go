package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const maxThemeBytes = 512 << 10

var (
	themeID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	metaLine    = regexp.MustCompile(`^\s*(name|author|description)\s*:\s*(.+?)\s*$`)
	remoteURL   = regexp.MustCompile(`(?i)url\(\s*["']?\s*(?:https?:|ftp:|//|javascript:)`)
	importRule  = regexp.MustCompile(`(?i)@import`)
	forbiddenJS = regexp.MustCompile(`(?i)expression\s*\(|javascript:|</style|<script`)
)

type ThemeInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Author      string `json:"author"`
	Description string `json:"description"`
	Builtin     bool   `json:"builtin"`
}

var builtinThemes = map[string]string{"light": "themes/light.css", "netwatch": "themes/netwatch.css", "arasaka": "themes/arasaka.css", "ctos": "themes/ctos.css", "cyberpunk": "themes/cyberpunk.css", "obsidian": "themes/obsidian.css", "glass": "themes/glass.css"}

func ValidateThemeCSS(css string) error {
	switch {
	case len(css) > maxThemeBytes:
		return errors.New("the CSS is larger than 512 KB")
	case importRule.MatchString(css):
		return errors.New("@import is not allowed, put the CSS in one file")
	case remoteURL.MatchString(css):
		return errors.New("themes may not load anything from the internet (url(http...)), use data: URLs instead")
	case forbiddenJS.MatchString(css):
		return errors.New("script-like content is not allowed in CSS")
	}
	return nil
}

func themeMeta(id, css string) ThemeInfo {
	info := ThemeInfo{ID: id, Name: id}
	trimmed := strings.TrimLeft(css, " \t\r\n\ufeff")
	if !strings.HasPrefix(trimmed, "/*") {
		return info
	}
	end := strings.Index(trimmed[2:], "*/")
	if end < 0 {
		return info
	}
	comment := trimmed[2 : 2+end]
	for _, line := range strings.Split(comment, "\n") {
		if m := metaLine.FindStringSubmatch(line); m != nil {
			switch m[1] {
			case "name":
				info.Name = m[2]
			case "author":
				info.Author = m[2]
			case "description":
				info.Description = m[2]
			}
		}
	}
	return info
}

func (s *Service) userThemePath(id string) (string, error) {
	if !themeID.MatchString(id) {
		return "", errors.New("invalid theme name: use letters, digits, dot, dash and underscore")
	}
	return filepath.Join(s.themeDir, id+".css"), nil
}

func (s *Service) Themes() []ThemeInfo {
	out := []ThemeInfo{{ID: "", Name: "Dark (default)", Author: "goDownloader", Description: "The default dark look.", Builtin: true}}
	ids := make([]string, 0, len(builtinThemes))
	for id := range builtinThemes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		b, _ := fs.ReadFile(Assets, "frontend/"+builtinThemes[id])
		info := themeMeta(id, string(b))
		info.Builtin = true
		out = append(out, info)
	}
	entries, _ := os.ReadDir(s.themeDir)
	for _, en := range entries {
		id := strings.TrimSuffix(en.Name(), ".css")
		if en.IsDir() || id == en.Name() || !themeID.MatchString(id) {
			continue
		}
		if _, taken := builtinThemes[id]; taken {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.themeDir, en.Name()))
		if err != nil || len(b) > maxThemeBytes {
			continue
		}
		out = append(out, themeMeta(id, string(b)))
	}
	return out
}

func (s *Service) ThemeCSS(id string) (string, error) {
	if id == "" {
		return "", nil
	}
	if path, ok := builtinThemes[id]; ok {
		b, err := fs.ReadFile(Assets, "frontend/"+path)
		return string(b), err
	}
	path, err := s.userThemePath(id)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("theme not found")
	}
	if err := ValidateThemeCSS(string(b)); err != nil {
		return "", fmt.Errorf("theme %q is not usable: %w", id, err)
	}
	return string(b), nil
}

func (s *Service) ThemeTemplate() string {
	b, _ := fs.ReadFile(Assets, "frontend/theme.css")
	return "/* name: My theme\n   author: me\n   description: Describe the look here. */\n" + string(b)
}

func (s *Service) InstallTheme(id, css string) (ThemeInfo, error) {
	if _, builtin := builtinThemes[id]; builtin {
		return ThemeInfo{}, errors.New("this name is used by a built-in theme")
	}
	path, err := s.userThemePath(id)
	if err != nil {
		return ThemeInfo{}, err
	}
	if err := ValidateThemeCSS(css); err != nil {
		return ThemeInfo{}, err
	}
	if err := os.MkdirAll(s.themeDir, 0o755); err != nil {
		return ThemeInfo{}, err
	}
	if err := os.WriteFile(path, []byte(css), 0o644); err != nil {
		return ThemeInfo{}, err
	}
	return themeMeta(id, css), nil
}

func (s *Service) DeleteTheme(id string) error {
	if _, builtin := builtinThemes[id]; builtin || id == "" {
		return errors.New("built-in themes cannot be deleted")
	}
	path, err := s.userThemePath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return errors.New("theme not found")
	}
	if s.eng.Settings().Theme == id {
		s.UpdateSettings(map[string]any{"theme": ""})
	}
	return nil
}

func (s *Service) CustomCSS() string {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(s.themeDir), "custom.css"))
	return string(b)
}

func (s *Service) SetCustomCSS(css string) error {
	if err := ValidateThemeCSS(css); err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(s.themeDir), "custom.css")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(css), 0o644)
}
