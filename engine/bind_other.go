//go:build !linux

package engine

import "syscall"

func bindDevice(string) func(network, address string, c syscall.RawConn) error { return nil }
