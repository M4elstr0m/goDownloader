package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"godownloader/speedtest"
)

const fakeSpeedtestOutput = `{"type":"result","timestamp":"2026-12-14T20:00:20Z","ping":{"jitter":0.4,"latency":11.5},"download":{"bandwidth":12500000},"upload":{"bandwidth":2500000},"isp":"ISP","interface":{"name":"eth0","isVpn":false},"server":{"name":"Paris Net","location":"Paris","country":"France"},"result":{"url":"https://www.speedtest.net/result/c/abc"}}`

func fakeRunner(args *[]string) speedtest.Runner {
	return speedtest.Runner{
		Lookup: func(string) (string, error) { return "/usr/bin/speedtest", nil },
		Exec: func(ctx context.Context, bin string, a ...string) ([]byte, error) {
			if len(a) == 1 && a[0] == "--version" {
				return []byte("Speedtest by Ookla 1.2.0"), nil
			}
			if args != nil {
				*args = a
			}
			time.Sleep(50 * time.Millisecond)
			return []byte(fakeSpeedtestOutput), nil
		},
	}
}

func waitSpeedtest(t *testing.T, svc *Service) SpeedtestStatus {
	t.Helper()
	for i := 0; i < 100; i++ {
		if st := svc.SpeedtestStatus(); !st.Running {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("speed test never finished")
	return SpeedtestStatus{}
}

func TestSpeedtestNeedsConsentRunsOnceAndKeepsResults(t *testing.T) {
	svc, cfg := newThemeService(t)
	var args []string
	svc.SetSpeedtestRunner(fakeRunner(&args))
	st := svc.SpeedtestStatus()
	if !st.Available || st.Accepted {
		t.Fatalf("%+v", st)
	}
	if err := svc.SpeedtestStart(); err == nil || !strings.Contains(err.Error(), "accept") {
		t.Fatalf("a test must not start before the license is accepted: %v", err)
	}
	svc.SpeedtestAccept(true)
	if err := svc.SpeedtestStart(); err != nil {
		t.Fatal(err)
	}
	if err := svc.SpeedtestStart(); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("%v", err)
	}
	st = waitSpeedtest(t, svc)
	if len(st.Results) != 1 || st.Results[0].Down != 100 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if strings.Contains(strings.Join(args, " "), "--interface") {
		t.Fatalf("no interface was chosen: %v", args)
	}
	if b, err := os.ReadFile(cfg + "/speedtest.json"); err != nil || !strings.Contains(string(b), `"accepted":true`) {
		t.Fatalf("%s %v", b, err)
	}
	svc.SpeedtestClear()
	if len(svc.SpeedtestStatus().Results) != 0 {
		t.Fatal("clear")
	}
}

func TestSpeedtestStaysOnTheChosenInterface(t *testing.T) {
	svc, _ := newThemeService(t)
	var args []string
	svc.SetSpeedtestRunner(fakeRunner(&args))
	svc.SpeedtestAccept(true)
	if _, err := svc.UpdateSettings(map[string]any{"bindInterface": "nonexistent0"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SpeedtestStart(); err == nil || !strings.Contains(err.Error(), "not available") || args != nil {
		t.Fatalf("a test must not leave through another connection: %v %v", err, args)
	}
}

func TestSpeedtestSetupIsNotReachableOverTheWeb(t *testing.T) {
	if !internalMethods["SetSpeedtestRunner"] {
		t.Fatal("the runner can run any program, it must stay internal")
	}
}

func TestSpeedtestReportsAMissingTool(t *testing.T) {
	svc, _ := newThemeService(t)
	svc.SetSpeedtestRunner(speedtest.Runner{Lookup: func(string) (string, error) { return "", os.ErrNotExist }})
	st := svc.SpeedtestStatus()
	if st.Available || !strings.Contains(st.Problem, "not installed") {
		t.Fatalf("%+v", st)
	}
}
