package app

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"godownloader"
	"godownloader/engine"
	"godownloader/plugin"
	"godownloader/plugins/directhttp"
)

//go:embed all:frontend
var Assets embed.FS

type About struct {
	Unofficial string `json:"unofficial"`
	Disclaimer string `json:"disclaimer"`
	Version    string `json:"version"`
	Dir        string `json:"dir"`
}

type Service struct {
	Version string
	eng     *engine.Engine
	dir     string
}

func NewService(version string) (*Service, error) {
	dir := os.Getenv("GODL_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, "Downloads")
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	reg := &plugin.Registry{}
	reg.SetFallback(directhttp.Hoster{})
	e := engine.New(engine.Config{
		Dir:       dir,
		Registry:  reg,
		StatePath: filepath.Join(cfg, "godownloader", "queue.json"),
	})
	if err := e.Load(); err != nil {
		return nil, err
	}
	return &Service{Version: version, eng: e, dir: dir}, nil
}

func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	events, unsub := s.eng.Subscribe()
	s.eng.Start(ctx)
	go func() {
		defer unsub()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				application.Get().Event.Emit("link", ev)
			}
		}
	}()
	return nil
}

func (s *Service) Add(ctx context.Context, text string) []string {
	var failures []string
	for _, line := range strings.Fields(text) {
		if _, err := s.eng.Add(ctx, line, engine.Options{}); err != nil {
			failures = append(failures, err.Error())
		}
	}
	return failures
}

func (s *Service) Links() []engine.Link { return s.eng.Links() }

func (s *Service) Pause(id int) error { return s.eng.Pause(id) }

func (s *Service) Resume(id int) error { return s.eng.Resume(id) }

func (s *Service) Remove(id int) error { return s.eng.Remove(id) }

func (s *Service) About() About {
	return About{
		Unofficial: godownloader.Unofficial,
		Disclaimer: godownloader.Disclaimer,
		Version:    s.Version,
		Dir:        s.dir,
	}
}
