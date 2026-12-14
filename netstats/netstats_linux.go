package netstats

import "os"

func Read() (Counters, error) {
	route, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return Counters{}, ErrUnsupported
	}
	dev, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return Counters{}, ErrUnsupported
	}
	iface := defaultRouteIface(string(route))
	if iface == "" {
		var rx, tx uint64
		for _, line := range splitLines(string(dev)) {
			name := ifaceName(line)
			if name == "" || virtual(name) {
				continue
			}
			if r, t, ok := parseProcNetDev(string(dev), name); ok {
				rx += r
				tx += t
			}
		}
		return Counters{Rx: rx, Tx: tx}, nil
	}
	rx, tx, ok := parseProcNetDev(string(dev), iface)
	if !ok {
		return Counters{}, ErrUnsupported
	}
	return Counters{Rx: rx, Tx: tx, Iface: iface}, nil
}
