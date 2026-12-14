package app

import (
	"regexp"
	"strings"
	"testing"
)

func TestEveryListedHostIconExists(t *testing.T) {
	js, err := Assets.ReadFile("frontend/hosts.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const known = \[(.*?)\]`).FindStringSubmatch(string(js))
	if m == nil {
		t.Fatal("no list")
	}
	names := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1)
	if len(names) < 40 {
		t.Fatalf("only %d icons", len(names))
	}
	for _, n := range names {
		b, err := Assets.ReadFile("frontend/hosts/" + n[1] + ".png")
		if err != nil || len(b) < 150 || !strings.HasPrefix(string(b), "\x89PNG") {
			t.Errorf("%s: %v", n[1], err)
		}
	}
}
