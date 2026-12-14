package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalesListEmbeddedAndUserFiles(t *testing.T) {
	_, svc := newAPI(t)
	got := map[string]string{}
	for _, l := range svc.Locales() {
		got[l.Code] = l.Name
	}
	if got["en"] != "English" || got["fr"] != "Français" {
		t.Fatalf("%v", got)
	}
	dir := svc.userLocaleDir()
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "xx.json"), []byte(`{"_name":"Testlish","Downloads":"Loads"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`not json`), 0o644)
	os.WriteFile(filepath.Join(dir, "../x.json"), []byte(`{}`), 0o644)
	got = map[string]string{}
	for _, l := range svc.Locales() {
		got[l.Code] = l.Name
	}
	if got["xx"] != "Testlish" || got["bad"] != "" {
		t.Fatalf("%v", got)
	}
	m, err := svc.LocaleStrings("xx")
	if err != nil || m["Downloads"] != "Loads" {
		t.Fatalf("%v %v", m, err)
	}
	fr, err := svc.LocaleStrings("fr")
	if err != nil || fr["Downloads"] != "Téléchargements" {
		t.Fatalf("%v", err)
	}
	os.WriteFile(filepath.Join(dir, "fr.json"), []byte(`{"Downloads":"Chargements"}`), 0o644)
	if fr, _ = svc.LocaleStrings("fr"); fr["Downloads"] != "Chargements" || fr["Close"] != "Fermer" {
		t.Fatalf("a user file must override single strings and keep the rest: %v", fr["Downloads"])
	}
	for _, bad := range []string{"", "../etc/passwd", "FR", "fr/../../x", "zz"} {
		if _, err := svc.LocaleStrings(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
