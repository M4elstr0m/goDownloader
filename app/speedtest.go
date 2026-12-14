package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"godownloader/engine"
	"godownloader/speedtest"
)

const keepSpeedtests = 200

type speedtestState struct {
	mu       sync.Mutex
	loaded   bool
	Accepted bool               `json:"accepted"`
	Results  []speedtest.Result `json:"results"`
	running  bool
	lastErr  string
	runner   speedtest.Runner
}

type SpeedtestStatus struct {
	Available bool               `json:"available"`
	Problem   string             `json:"problem,omitempty"`
	Accepted  bool               `json:"accepted"`
	Running   bool               `json:"running"`
	Error     string             `json:"error,omitempty"`
	Interface string             `json:"interface"`
	Results   []speedtest.Result `json:"results"`
}

func (s *Service) speedtestPath() string {
	return filepath.Join(filepath.Dir(s.themeDir), "speedtest.json")
}

func (s *Service) loadSpeedtest() {
	if s.speed.loaded {
		return
	}
	s.speed.loaded = true
	if b, err := os.ReadFile(s.speedtestPath()); err == nil {
		json.Unmarshal(b, &s.speed)
	}
}

func (s *Service) saveSpeedtest() {
	if b, err := json.Marshal(&s.speed); err == nil {
		os.MkdirAll(filepath.Dir(s.speedtestPath()), 0o755)
		os.WriteFile(s.speedtestPath(), b, 0o600)
	}
}

func (s *Service) SetSpeedtestRunner(r speedtest.Runner) {
	s.speed.mu.Lock()
	s.speed.runner = r
	s.speed.mu.Unlock()
}

func (s *Service) SpeedtestStatus() SpeedtestStatus {
	s.speed.mu.Lock()
	s.loadSpeedtest()
	st := SpeedtestStatus{Accepted: s.speed.Accepted, Running: s.speed.running, Error: s.speed.lastErr, Results: append([]speedtest.Result{}, s.speed.Results...), Interface: s.eng.Settings().BindInterface}
	runner := s.speed.runner
	s.speed.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := runner.Find(ctx); err != nil {
		st.Problem = err.Error()
	} else {
		st.Available = true
	}
	return st
}

// SpeedtestAccept records that the person agreed to Ookla's license and privacy policy, which the Speedtest CLI demands before its first run.
func (s *Service) SpeedtestAccept(accepted bool) {
	s.speed.mu.Lock()
	defer s.speed.mu.Unlock()
	s.loadSpeedtest()
	s.speed.Accepted = accepted
	s.saveSpeedtest()
}

func (s *Service) SpeedtestStart() error {
	s.speed.mu.Lock()
	s.loadSpeedtest()
	if !s.speed.Accepted {
		s.speed.mu.Unlock()
		return errors.New("accept Ookla's license and privacy policy first")
	}
	if s.speed.running {
		s.speed.mu.Unlock()
		return errors.New("a speed test is already running")
	}
	runner := s.speed.runner
	st := s.eng.Settings()
	s.speed.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	bin, err := runner.Find(ctx)
	cancel()
	if err != nil {
		return err
	}
	iface := st.BindInterface
	if iface != "" {
		if _, err := engine.InterfaceAddr(iface); err != nil {
			return errors.New("the selected network interface (" + iface + ") is not available, the test would leave through another connection")
		}
	}
	s.speed.mu.Lock()
	s.speed.running, s.speed.lastErr = true, ""
	s.speed.mu.Unlock()
	go func() {
		res, err := runner.Test(context.Background(), bin, iface)
		s.speed.mu.Lock()
		defer s.speed.mu.Unlock()
		s.speed.running = false
		if err != nil {
			s.speed.lastErr = err.Error()
			return
		}
		s.speed.Results = append(s.speed.Results, res)
		if len(s.speed.Results) > keepSpeedtests {
			s.speed.Results = s.speed.Results[len(s.speed.Results)-keepSpeedtests:]
		}
		s.saveSpeedtest()
	}()
	return nil
}

func (s *Service) SpeedtestClear() {
	s.speed.mu.Lock()
	defer s.speed.mu.Unlock()
	s.loadSpeedtest()
	s.speed.Results = nil
	s.saveSpeedtest()
}
