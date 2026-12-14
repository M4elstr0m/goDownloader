//go:build !linux && !darwin && !windows

package netstats

func Read() (Counters, error) { return Counters{}, ErrUnsupported }
