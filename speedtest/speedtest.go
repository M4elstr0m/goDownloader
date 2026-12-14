package speedtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Result struct {
	Time       string  `json:"time"`
	Ping       float64 `json:"ping"`
	Jitter     float64 `json:"jitter"`
	Down       float64 `json:"down"`
	Up         float64 `json:"up"`
	PacketLoss float64 `json:"packetLoss"`
	Server     string  `json:"server"`
	Location   string  `json:"location"`
	ISP        string  `json:"isp"`
	Interface  string  `json:"interface"`
	VPN        bool    `json:"vpn"`
	URL        string  `json:"url"`
}

type Runner struct {
	Lookup func(name string) (string, error)
	Exec   func(ctx context.Context, bin string, args ...string) ([]byte, error)
}

var interfaceName = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,32}$`)

func (r Runner) lookup(name string) (string, error) {
	if r.Lookup != nil {
		return r.Lookup(name)
	}
	return exec.LookPath(name)
}

func (r Runner) run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if r.Exec != nil {
		return r.Exec(ctx, bin, args...)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LANG=C.UTF-8"}
	var out, errb bytes.Buffer
	cmd.Stdout = &limited{w: &out, max: 1 << 20}
	cmd.Stderr = &limited{w: &errb, max: 64 << 10}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return out.Bytes(), nil
}

type limited struct {
	w   *bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.w.Len()+len(p) > l.max {
		return 0, errors.New("output too large")
	}
	return l.w.Write(p)
}

// Find returns the path of Ookla's own command line tool. Other programs called speedtest (the Python speedtest-cli) take different options and are refused.
func (r Runner) Find(ctx context.Context) (string, error) {
	bin, err := r.lookup("speedtest")
	if err != nil {
		return "", errors.New("The Speedtest CLI from Ookla is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := r.run(ctx, bin, "--version")
	if err != nil || !strings.Contains(string(out), "Speedtest by Ookla") {
		return "", errors.New("The speedtest program found is not Ookla's Speedtest CLI")
	}
	return bin, nil
}

func (r Runner) Test(ctx context.Context, bin, iface string) (Result, error) {
	args := []string{"--accept-license", "--accept-gdpr", "--progress=no", "--format=json"}
	if iface != "" {
		if !interfaceName.MatchString(iface) {
			return Result{}, errors.New("invalid network interface name")
		}
		args = append(args, "--interface="+iface)
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	out, err := r.run(ctx, bin, args...)
	if err != nil {
		return Result{}, err
	}
	return Parse(out)
}

type wire struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Ping      struct {
		Jitter  float64 `json:"jitter"`
		Latency float64 `json:"latency"`
	} `json:"ping"`
	Download   struct{ Bandwidth float64 } `json:"download"`
	Upload     struct{ Bandwidth float64 } `json:"upload"`
	PacketLoss float64                     `json:"packetLoss"`
	ISP        string                      `json:"isp"`
	Interface  struct {
		Name  string `json:"name"`
		IsVpn bool   `json:"isVpn"`
	} `json:"interface"`
	Server struct {
		Name     string `json:"name"`
		Location string `json:"location"`
		Country  string `json:"country"`
	} `json:"server"`
	Result struct {
		URL string `json:"url"`
	} `json:"result"`
	Error string `json:"error"`
}

func Parse(raw []byte) (Result, error) {
	var last wire
	found := false
	for _, line := range bytes.Split(raw, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var w wire
		if json.Unmarshal(line, &w) != nil {
			continue
		}
		if w.Type == "log" || w.Error != "" {
			if w.Error != "" {
				return Result{}, errors.New(w.Error)
			}
			continue
		}
		if w.Type == "result" {
			last, found = w, true
		}
	}
	if !found {
		return Result{}, errors.New("the speedtest program gave no result")
	}
	mbit := func(bytesPerSec float64) float64 { return bytesPerSec * 8 / 1e6 }
	r := Result{
		Time: last.Timestamp, Ping: last.Ping.Latency, Jitter: last.Ping.Jitter,
		Down: mbit(last.Download.Bandwidth), Up: mbit(last.Upload.Bandwidth), PacketLoss: last.PacketLoss,
		Server: last.Server.Name, Location: strings.TrimSpace(last.Server.Location + ", " + last.Server.Country), ISP: last.ISP,
		Interface: last.Interface.Name, VPN: last.Interface.IsVpn,
	}
	r.Location = strings.Trim(r.Location, ", ")
	if strings.HasPrefix(last.Result.URL, "https://www.speedtest.net/") {
		r.URL = last.Result.URL
	}
	if r.Time == "" {
		r.Time = time.Now().UTC().Format(time.RFC3339)
	}
	if r.Down <= 0 && r.Up <= 0 {
		return Result{}, fmt.Errorf("the speedtest program reported no speed")
	}
	return r, nil
}
