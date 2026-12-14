package app

import (
	"strings"
	"testing"
)

func TestPromoNeverShowsWithoutProjectsAndOnlyOpensProjectLinks(t *testing.T) {
	_, svc := newAPI(t)
	for i := 0; i < 30; i++ {
		if svc.PromoTick() != nil {
			t.Fatal("promo shown without projects")
		}
	}
	if err := svc.OpenURL("https://evil.example/"); err == nil {
		t.Fatal("foreign link opened")
	}
	if err := svc.OpenURL("http://github.com/M4elstr0m"); err == nil {
		t.Fatal("plain http opened")
	}
	var opened string
	svc.SetOpener(func(p string) error { opened = p; return nil })
	if err := svc.OpenURL("https://github.com/M4elstr0m"); err != nil || !strings.Contains(opened, "M4elstr0m") {
		t.Fatalf("%v %q", err, opened)
	}
}

func TestPromoAppearsAboutEveryTenStartsAndCanBeSilenced(t *testing.T) {
	_, svc := newAPI(t)
	svc.promoCfg = &PromoConfig{EveryStarts: 10, Projects: []PromoProject{{Name: "A", URL: "https://github.com/M4elstr0m/a"}}}
	shown := []int{}
	for i := 1; i <= 60; i++ {
		if p := svc.PromoTick(); p != nil {
			if p.Name != "A" {
				t.Fatal(p)
			}
			shown = append(shown, i)
		}
	}
	if len(shown) < 4 || len(shown) > 8 || shown[0] < 7 || shown[0] > 13 {
		t.Fatalf("%v", shown)
	}
	svc.UpdateSettings(map[string]any{"promoOff": true})
	for i := 0; i < 40; i++ {
		if svc.PromoTick() != nil {
			t.Fatal("shown although switched off")
		}
	}
}
