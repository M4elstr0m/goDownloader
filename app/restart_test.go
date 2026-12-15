package app

import "testing"

func TestRestartStartsTheProgramAgainAndClosesThisOne(t *testing.T) {
	_, svc := newAPI(t)
	var started string
	var closed bool
	svc.spawn = func(exe string, args []string) error { started = exe; return nil }
	svc.SetQuitter(func() { closed = true })
	if err := svc.Restart(); err == nil {
		t.Fatal("restarting is only for the desktop window")
	}
	svc.SetDesktop(true)
	svc.exePath = "/opt/godownloader"
	if err := svc.Restart(); err != nil || started != "/opt/godownloader" || !closed {
		t.Fatalf("%v %q %v", err, started, closed)
	}
}
