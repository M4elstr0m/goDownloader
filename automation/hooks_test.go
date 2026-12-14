package automation

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func script(t *testing.T, dir, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	p := filepath.Join(dir, "hook.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func pinned(t *testing.T, h Hook, dl string) Hook {
	t.Helper()
	c, err := Pin(Config{Hooks: []Hook{h}}, dl)
	if err != nil {
		t.Fatal(err)
	}
	return c.Hooks[0]
}

func TestArgumentsAreNeverInterpretedByAShell(t *testing.T) {
	tools, dl := t.TempDir(), t.TempDir()
	out := filepath.Join(t.TempDir(), "out.txt")
	p := script(t, tools, `for a in "$@"; do printf '[%s]\n' "$a"; done > `+out)
	h := pinned(t, Hook{Enabled: true, Event: EventFinish, Program: p, Args: []string{"{name}", "{package}", "{file}"}}, dl)
	v := Values{Name: "a b; touch pwned $(id) `id`.mkv", Package: "-rf", File: filepath.Join(dl, "x.mkv")}
	if r := Run(context.Background(), h, v, dl); r.Err != nil {
		t.Fatal(r.Err)
	}
	got, _ := os.ReadFile(out)
	want := "[a b; touch pwned $(id) `id`.mkv]\n[./-rf]\n[" + v.File + "]\n"
	if string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(os.TempDir(), "pwned")); err == nil {
		t.Fatal("shell metacharacters were executed")
	}
}

func TestProgramRules(t *testing.T) {
	tools, dl := t.TempDir(), t.TempDir()
	ok := script(t, tools, "exit 0")
	if _, err := CheckProgram(ok, dl); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckProgram("hook.sh", dl); err == nil {
		t.Fatal("a relative program was accepted")
	}
	if _, err := CheckProgram(filepath.Join(tools, "missing"), dl); err == nil {
		t.Fatal("a missing program was accepted")
	}
	inDl := script(t, dl, "exit 0")
	if _, err := CheckProgram(inDl, dl); err == nil || !strings.Contains(err.Error(), "download folder") {
		t.Fatalf("a program inside the download folder must be refused: %v", err)
	}
	link := filepath.Join(tools, "link")
	os.Symlink(inDl, link)
	if _, err := CheckProgram(link, dl); err == nil {
		t.Fatal("a symlink into the download folder was accepted")
	}
	os.Chmod(ok, 0o777)
	if _, err := CheckProgram(ok, dl); err == nil || !strings.Contains(err.Error(), "writable by everyone") {
		t.Fatalf("%v", err)
	}
	os.Chmod(ok, 0o644)
	if _, err := CheckProgram(ok, dl); err == nil {
		t.Fatal("a non executable file was accepted")
	}
	if _, err := CheckProgram(tools, dl); err == nil {
		t.Fatal("a directory was accepted")
	}
}

func TestChangedProgramIsNotRun(t *testing.T) {
	tools, dl := t.TempDir(), t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	p := script(t, tools, "touch "+marker)
	h := pinned(t, Hook{Enabled: true, Event: EventFinish, Program: p}, dl)
	if r := Run(context.Background(), h, Values{}, dl); r.Err != nil {
		t.Fatal(r.Err)
	}
	os.Remove(marker)
	script(t, tools, "touch "+marker+"; echo tampered")
	if r := Run(context.Background(), h, Values{}, dl); r.Err == nil || !strings.Contains(r.Err.Error(), "changed") {
		t.Fatalf("%v", r.Err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the modified program ran")
	}
	h.SHA256 = ""
	if r := Run(context.Background(), h, Values{}, dl); r.Err == nil {
		t.Fatal("an unpinned hook ran")
	}
}

func TestTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	tools, dl := t.TempDir(), t.TempDir()
	marker := filepath.Join(t.TempDir(), "late")
	p := script(t, tools, "(sleep 3; touch "+marker+") & sleep 30")
	h := pinned(t, Hook{Enabled: true, Event: EventIdle, Program: p, Timeout: 1}, dl)
	start := time.Now()
	r := Run(context.Background(), h, Values{}, dl)
	if r.Err == nil || !strings.Contains(r.Err.Error(), "stopped after") || time.Since(start) > 8*time.Second {
		t.Fatalf("%v after %v", r.Err, time.Since(start))
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a child process survived the timeout")
	}
}

func TestEnvironmentIsSmallAndOutputIsCapped(t *testing.T) {
	tools, dl := t.TempDir(), t.TempDir()
	t.Setenv("GODL_SECRET_TOKEN", "hunter2")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "xyz")
	p := script(t, tools, `env; head -c 100000 /dev/zero | tr '\0' x`)
	h := pinned(t, Hook{Enabled: true, Event: EventIdle, Program: p}, dl)
	r := Run(context.Background(), h, Values{}, dl)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if strings.Contains(r.Output, "hunter2") || strings.Contains(r.Output, "AWS_SECRET") {
		t.Fatal("secrets from the environment reached the hook")
	}
	if len(r.Output) > maxOutput {
		t.Fatalf("output not capped: %d", len(r.Output))
	}
}

func TestMatchFilterAndValidation(t *testing.T) {
	tools, dl := t.TempDir(), t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	p := script(t, tools, "touch "+marker)
	h := pinned(t, Hook{Enabled: true, Event: EventFinish, Program: p, Match: `\.mkv$`}, dl)
	Run(context.Background(), h, Values{Name: "doc.pdf"}, dl)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a non matching file started the hook")
	}
	Run(context.Background(), h, Values{Name: "movie.MKV"}, dl)
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("a matching file did not start the hook")
	}
	for name, c := range map[string]Config{
		"event":   {Hooks: []Hook{{Event: "boot", Program: p}}},
		"timeout": {Hooks: []Hook{{Event: EventIdle, Program: p, Timeout: 9999}}},
		"pattern": {Hooks: []Hook{{Event: EventIdle, Program: p, Match: "("}}},
		"nul":     {Hooks: []Hook{{Event: EventIdle, Program: p, Args: []string{"a\x00b"}}}},
	} {
		if Validate(c, dl) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := Validate(Config{Hooks: []Hook{{Event: EventIdle, Program: p, Args: []string{"{count}"}}}}, dl); err != nil {
		t.Fatal(err)
	}
}

func TestConfigRoundTripUsesPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "hooks.json")
	if err := Save(path, Config{Hooks: []Hook{{Event: EventIdle, Program: "/bin/true"}}}); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(path)
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("hooks file mode %v", fi.Mode().Perm())
	}
	c, err := Load(path)
	if err != nil || len(c.Hooks) != 1 {
		t.Fatalf("%v %+v", err, c)
	}
	if c, err := Load(filepath.Join(t.TempDir(), "none.json")); err != nil || len(c.Hooks) != 0 {
		t.Fatal("a missing file must be an empty configuration")
	}
}
