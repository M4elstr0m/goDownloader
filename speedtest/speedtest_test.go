package speedtest

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const sample = `{"type":"log","timestamp":"2026-12-14T20:00:00Z","message":"Server list","level":"info"}
{"type":"result","timestamp":"2026-12-14T20:00:20Z","ping":{"jitter":0.4,"latency":11.5,"low":10,"high":13},"download":{"bandwidth":12500000,"bytes":100000000,"elapsed":8000},"upload":{"bandwidth":2500000,"bytes":20000000,"elapsed":8000},"packetLoss":0.5,"isp":"Some ISP","interface":{"internalIp":"192.168.1.2","name":"wg0","macAddr":"x","isVpn":true,"externalIp":"203.0.113.9"},"server":{"id":1,"host":"h","name":"Paris Net","location":"Paris","country":"France"},"result":{"id":"abc","url":"https://www.speedtest.net/result/c/abc","persisted":true}}`

func TestParseConvertsBytesPerSecondToMbit(t *testing.T) {
	r, err := Parse([]byte(sample))
	if err != nil || r.Down != 100 || r.Up != 20 || r.Ping != 11.5 || r.Jitter != 0.4 || r.PacketLoss != 0.5 || !r.VPN || r.Interface != "wg0" || r.Location != "Paris, France" || r.URL != "https://www.speedtest.net/result/c/abc" {
		t.Fatalf("%+v %v", r, err)
	}
	bad := strings.Replace(sample, "https://www.speedtest.net/", "https://evil.example/", 1)
	if r, _ := Parse([]byte(bad)); r.URL != "" {
		t.Fatalf("a foreign result address must be dropped: %q", r.URL)
	}
	if _, err := Parse([]byte(`{"type":"log","message":"x"}`)); err == nil {
		t.Fatal("no result")
	}
	if _, err := Parse([]byte(`{"error":"Configuration - Couldn't resolve host name","level":"error"}`)); err == nil || !strings.Contains(err.Error(), "resolve host") {
		t.Fatalf("%v", err)
	}
}

func TestOnlyOoklasToolIsUsedAndTheArgumentsAreFixed(t *testing.T) {
	var gotArgs []string
	r := Runner{
		Lookup: func(string) (string, error) { return "/usr/bin/speedtest", nil },
		Exec: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			if len(args) == 1 && args[0] == "--version" {
				return []byte("Speedtest by Ookla 1.2.0.84"), nil
			}
			gotArgs = args
			return []byte(sample), nil
		},
	}
	bin, err := r.Find(context.Background())
	if err != nil || bin != "/usr/bin/speedtest" {
		t.Fatal(bin, err)
	}
	if _, err := r.Test(context.Background(), bin, "wg0"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotArgs, " ") != "--accept-license --accept-gdpr --progress=no --format=json --interface=wg0" {
		t.Fatalf("%v", gotArgs)
	}
	for _, evil := range []string{"wg0; rm -rf /", "$(id)", "../x", ""} {
		gotArgs = nil
		_, err := r.Test(context.Background(), bin, evil)
		if evil == "" {
			if err != nil || strings.Contains(strings.Join(gotArgs, " "), "--interface") {
				t.Fatalf("no interface must mean no option: %v %v", gotArgs, err)
			}
			continue
		}
		if err == nil || gotArgs != nil {
			t.Fatalf("%q must be refused before running anything", evil)
		}
	}
	python := Runner{Lookup: r.Lookup, Exec: func(context.Context, string, ...string) ([]byte, error) { return []byte("speedtest-cli 2.1.3"), nil }}
	if _, err := python.Find(context.Background()); err == nil || !strings.Contains(err.Error(), "not Ookla") {
		t.Fatalf("%v", err)
	}
	missing := Runner{Lookup: func(string) (string, error) { return "", errors.New("nope") }}
	if _, err := missing.Find(context.Background()); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("%v", err)
	}
}
