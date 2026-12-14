package netstats

import (
	"errors"
	"strconv"
	"strings"
)

type Counters struct {
	Rx    uint64 `json:"rx"`
	Tx    uint64 `json:"tx"`
	Iface string `json:"iface"`
}

var ErrUnsupported = errors.New("system network counters are not available on this system")

func parseProcNetDev(text, iface string) (rx, tx uint64, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		name, rest, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(name) != iface {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			return 0, 0, false
		}
		r, err1 := strconv.ParseUint(f[0], 10, 64)
		t, err2 := strconv.ParseUint(f[8], 10, 64)
		return r, t, err1 == nil && err2 == nil
	}
	return 0, 0, false
}

func defaultRouteIface(routeTable string) string {
	for _, line := range strings.Split(routeTable, "\n")[1:] {
		f := strings.Fields(line)
		if len(f) < 4 || f[1] != "00000000" {
			continue
		}
		if flags, err := strconv.ParseUint(f[3], 16, 32); err == nil && flags&0x2 != 0 {
			return f[0]
		}
	}
	return ""
}

func virtual(name string) bool {
	for _, p := range []string{"lo", "docker", "veth", "br-", "virbr", "vmnet", "vboxnet"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func parseNetstatIB(text, iface string) (rx, tx uint64, ok bool) {
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		return 0, 0, false
	}
	head := strings.Fields(lines[0])
	ib, ob := -1, -1
	for i, h := range head {
		switch h {
		case "Ibytes":
			ib = i
		case "Obytes":
			ob = i
		}
	}
	if ib < 0 || ob < 0 {
		return 0, 0, false
	}
	for _, line := range lines[1:] {
		f := strings.Fields(line)
		if len(f) <= ob || f[0] != iface || !strings.HasPrefix(f[2], "<Link#") {
			continue
		}
		r, err1 := strconv.ParseUint(f[ib+countGap(head, f)], 10, 64)
		t, err2 := strconv.ParseUint(f[ob+countGap(head, f)], 10, 64)
		return r, t, err1 == nil && err2 == nil
	}
	return 0, 0, false
}

func countGap(head, row []string) int { return len(row) - len(head) }

func splitLines(s string) []string { return strings.Split(s, "\n") }

func ifaceName(line string) string {
	name, _, ok := strings.Cut(line, ":")
	if !ok {
		return ""
	}
	return strings.TrimSpace(name)
}
