package app

import (
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"testing"
)

var cssVar = regexp.MustCompile(`(--[a-z0-9-]+)\s*:\s*(#[0-9a-fA-F]{6})\b`)

func themeColors(t *testing.T, files ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range files {
		b, err := fs.ReadFile(Assets, "frontend/"+f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range cssVar.FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = m[2]
		}
	}
	return out
}

func luminance(hex string) float64 {
	ch := func(s string) float64 {
		v, _ := strconv.ParseUint(s, 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(hex[1:3]) + 0.7152*ch(hex[3:5]) + 0.0722*ch(hex[5:7])
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestBuiltInThemesMeetWCAGContrast(t *testing.T) {
	type pair struct {
		fg, bg string
		min    float64
	}
	pairs := []pair{
		{"--color-text", "--color-window", 4.5},
		{"--color-text", "--color-surface", 4.5},
		{"--color-text", "--color-surface-alt", 4.5},
		{"--color-text", "--color-row-selected", 4.5},
		{"--color-text", "--color-row-hover", 4.5},
		{"--color-text", "--color-package-row", 4.5},
		{"--color-text", "--color-menu-bg", 4.5},
		{"--color-text", "--color-menu-hover", 4.5},
		{"--color-text", "--color-button", 4.5},
		{"--color-text", "--color-button-hover", 4.5},
		{"--color-text", "--color-tab", 4.5},
		{"--color-text", "--color-tab-active", 4.5},
		{"--color-text-muted", "--color-surface", 4.5},
		{"--color-text-muted", "--color-window", 4.5},
		{"--color-header-text", "--color-header", 4.5},
		{"--color-accent-text", "--color-accent", 4.5},
		{"--color-danger", "--color-surface", 4.5},
		{"--color-success", "--color-surface", 4.5},
		{"--color-warning", "--color-surface", 4.5},
		{"--color-progress-text", "--color-progress-track", 4.5},
		{"--color-progress-text", "--color-progress-fill", 4.5},
		{"--color-progress-text", "--color-progress-done", 4.5},
		{"--color-focus", "--color-surface", 3},
		{"--color-accent", "--color-window", 3},
		{"--color-border-strong", "--color-surface", 3},
		{"--color-progress-fill", "--color-progress-track", 1.5},
		{"--color-progress-done", "--color-progress-track", 1.5},
		{"--color-icon", "--color-surface", 3},
	}
	for name, files := range map[string][]string{
		"dark":      {"theme.css"},
		"light":     {"theme.css", "themes/light.css"},
		"netwatch":  {"theme.css", "themes/netwatch.css"},
		"arasaka":   {"theme.css", "themes/arasaka.css"},
		"ctos":      {"theme.css", "themes/ctos.css"},
		"cyberpunk": {"theme.css", "themes/cyberpunk.css"},
		"obsidian":  {"theme.css", "themes/obsidian.css"},
		"glass":     {"theme.css", "themes/glass.css"},
	} {
		c := themeColors(t, files...)
		for _, p := range pairs {
			fg, bg := c[p.fg], c[p.bg]
			if fg == "" || bg == "" {
				t.Errorf("%s: %s or %s is not defined as #rrggbb", name, p.fg, p.bg)
				continue
			}
			if r := contrast(fg, bg); r < p.min {
				t.Errorf("%s: %s %s on %s %s is %.2f:1, needs %.1f:1", name, p.fg, fg, p.bg, bg, r, p.min)
			}
		}
	}
}
