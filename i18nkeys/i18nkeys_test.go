package i18nkeys

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const frontend = "../app/frontend"

var placeholder = regexp.MustCompile(`\{\w+\}`)

func load(t *testing.T, name string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(frontend, "locales", name))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s is not valid JSON of strings: %v", name, err)
	}
	return m
}

func TestEnglishKeyFileIsUpToDate(t *testing.T) {
	keys, err := Extract(os.DirFS(frontend))
	if err != nil {
		t.Fatal(err)
	}
	en := load(t, "en.json")
	for _, k := range keys {
		if en[k] != k {
			t.Errorf("%q is used by the UI but missing from locales/en.json, run: just i18n", k)
		}
	}
	for k := range en {
		if k != "_name" && !slices.Contains(keys, k) {
			t.Errorf("%q is in locales/en.json but no longer used, run: just i18n", k)
		}
	}
}

func TestEveryLanguageOnlyUsesKnownKeysAndKeepsPlaceholders(t *testing.T) {
	en := load(t, "en.json")
	files, _ := filepath.Glob(filepath.Join(frontend, "locales", "*.json"))
	for _, f := range files {
		name := filepath.Base(f)
		if name == "en.json" {
			continue
		}
		m := load(t, name)
		if m["_name"] == "" {
			t.Errorf("%s has no _name", name)
		}
		for k, v := range m {
			if k == "_name" {
				continue
			}
			if _, ok := en[k]; !ok {
				t.Errorf("%s: unknown key %q", name, k)
				continue
			}
			a, b := placeholder.FindAllString(k, -1), placeholder.FindAllString(v, -1)
			slices.Sort(a)
			slices.Sort(b)
			if !slices.Equal(a, b) {
				t.Errorf("%s: placeholders of %q differ: %v vs %v", name, k, a, b)
			}
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s: empty translation for %q", name, k)
			}
		}
	}
}

func TestShippedLanguagesAreComplete(t *testing.T) {
	en := load(t, "en.json")
	for _, code := range []string{"fr", "es", "pt", "zh", "ru", "de"} {
		m := load(t, code+".json")
		for k := range en {
			if m[k] == "" {
				t.Errorf("%s.json: missing translation for %q", code, k)
			}
		}
	}
}
