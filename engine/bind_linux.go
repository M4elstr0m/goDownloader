package engine

import "syscall"

// SO_BINDTODEVICE needs privileges on older kernels; the source address bind in dialer() still applies when it fails.
func bindDevice(name string) func(network, address string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		return c.Control(func(fd uintptr) {
			_ = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, name)
		})
	}
}
