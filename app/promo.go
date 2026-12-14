package app

import (
	"encoding/json"
	"errors"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type PromoProject struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
}

type PromoConfig struct {
	Author struct {
		Name   string `json:"name"`
		GitHub string `json:"github"`
		Bio    string `json:"bio"`
	} `json:"author"`
	Sponsor struct {
		Enabled bool   `json:"enabled"`
		Text    string `json:"text"`
		URL     string `json:"url"`
	} `json:"sponsor"`
	Projects    []PromoProject `json:"projects"`
	EveryStarts int            `json:"everyStarts"`
}

type promoState struct {
	Starts int `json:"starts"`
	NextAt int `json:"nextAt"`
}

func (s *Service) loadPromo() PromoConfig {
	if s.promoCfg != nil {
		return *s.promoCfg
	}
	var c PromoConfig
	if b, err := Assets.ReadFile("frontend/promo.json"); err == nil {
		json.Unmarshal(b, &c)
	}
	if c.EveryStarts <= 0 {
		c.EveryStarts = 10
	}
	return c
}

func (s *Service) Promo() PromoConfig { return s.loadPromo() }

func (s *Service) allowedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	c := s.loadPromo()
	ok := func(prefix string) bool { return prefix != "" && strings.HasPrefix(raw, prefix) }
	if ok(c.Author.GitHub) || ok(c.Sponsor.URL) {
		return true
	}
	for _, p := range c.Projects {
		if raw == p.URL {
			return true
		}
	}
	return u.Host == "github.com" && strings.HasPrefix(u.Path, "/golang-samples/")
}

func (s *Service) OpenURL(raw string) error {
	if !s.allowedURL(raw) {
		return errors.New("this link is not one of the project links")
	}
	return s.open(raw)
}

func (s *Service) PromoTick() *PromoProject {
	c := s.loadPromo()
	if len(c.Projects) == 0 || s.eng.Settings().PromoOff {
		return nil
	}
	path := filepath.Join(filepath.Dir(s.settingsPath), "promo-state.json")
	var st promoState
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &st)
	}
	st.Starts++
	var out *PromoProject
	if st.NextAt == 0 {
		st.NextAt = c.EveryStarts - 3 + s.randIntn(7)
	}
	if st.Starts >= st.NextAt {
		p := c.Projects[s.randIntn(len(c.Projects))]
		out = &p
		st.NextAt = st.Starts + c.EveryStarts - 3 + s.randIntn(7)
	}
	if b, err := json.Marshal(st); err == nil {
		os.WriteFile(path, b, 0o600)
	}
	return out
}

func (s *Service) randIntn(n int) int {
	if s.rnd != nil {
		return s.rnd(n)
	}
	return rand.Intn(n)
}

func (s *Service) SetPromoConfig(c PromoConfig) { s.promoCfg = &c }

func (s *Service) SetRandom(f func(int) int) { s.rnd = f }
