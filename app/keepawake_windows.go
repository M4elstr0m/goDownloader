//go:build windows

package app

import (
	"runtime"
	"syscall"
)

const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

func windowsInhibit() (func(), error) {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	done := make(chan struct{})
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		proc.Call(uintptr(esContinuous | esSystemRequired))
		close(ready)
		<-done
		proc.Call(uintptr(esContinuous))
	}()
	<-ready
	return func() { close(done) }, nil
}
