package main

import (
	"os"
	"syscall"
)

func attachConsole() {
	attach := syscall.NewLazyDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := attach.Call(^uintptr(0)); r == 0 {
		return
	}
	for _, f := range []**os.File{&os.Stdout, &os.Stderr} {
		if _, err := (*f).Stat(); err == nil {
			continue
		}
		if out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			*f = out
		}
	}
}
