package netstats

import (
	"os/exec"
	"strings"
)

func Read() (Counters, error) {
	out, err := exec.Command("route", "-n", "get", "default").Output()
	if err != nil {
		return Counters{}, ErrUnsupported
	}
	iface := ""
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "interface" {
			iface = strings.TrimSpace(v)
		}
	}
	if iface == "" {
		return Counters{}, ErrUnsupported
	}
	stats, err := exec.Command("netstat", "-ibn", "-I", iface).Output()
	if err != nil {
		return Counters{}, ErrUnsupported
	}
	rx, tx, ok := parseNetstatIB(string(stats), iface)
	if !ok {
		return Counters{}, ErrUnsupported
	}
	return Counters{Rx: rx, Tx: tx, Iface: iface}, nil
}
