package app

import (
	"regexp"
	"strings"
	"testing"
)

func TestEveryFontNamedInTheStylesheetIsShipped(t *testing.T) {
	css, err := Assets.ReadFile("frontend/theme.css")
	if err != nil {
		t.Fatal(err)
	}
	files := regexp.MustCompile(`url\("(fonts/[^"]+)"\)`).FindAllStringSubmatch(string(css), -1)
	if len(files) < 8 {
		t.Fatalf("expected the bundled fonts, found %d", len(files))
	}
	for _, m := range files {
		b, err := Assets.ReadFile("frontend/" + m[1])
		if err != nil || len(b) < 1000 || string(b[:4]) != "wOF2" {
			t.Errorf("%s is missing or not a woff2 font: %v", m[1], err)
		}
	}
	if _, err := Assets.ReadFile("frontend/fonts/OFL.txt"); err != nil {
		t.Error("the font license must ship with the fonts")
	}
	if !strings.Contains(string(css), `"Inter"`) {
		t.Error("Inter must be the default interface font")
	}
}
