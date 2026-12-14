package automation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	EventFinish = "finish"
	EventIdle   = "idle"

	maxHooks      = 10
	maxArgs       = 20
	maxTimeout    = 600
	defaultTimout = 30
	maxOutput     = 2048
)

type Hook struct {
	Enabled bool     `json:"enabled"`
	Event   string   `json:"event"`
	Program string   `json:"program"`
	Args    []string `json:"args"`
	Match   string   `json:"match"`
	Timeout int      `json:"timeoutSec"`
	SHA256  string   `json:"sha256"`
}

type Config struct {
	Hooks []Hook `json:"hooks"`
}

type Values struct {
	File    string
	Dir     string
	Name    string
	Package string
	Host    string
	Size    int64
	Count   int
}

var placeholder = regexp.MustCompile(`\{(file|dir|name|package|host|size|count)\}`)

func (v Values) lookup(key string) string {
	switch key {
	case "file":
		return v.File
	case "dir":
		return v.Dir
	case "name":
		return v.Name
	case "package":
		return v.Package
	case "host":
		return v.Host
	case "size":
		return fmt.Sprint(v.Size)
	case "count":
		return fmt.Sprint(v.Count)
	}
	return ""
}

// Expand fills the placeholders of one argument. The result is always a single argument for the program,
// never text for a shell, and a value that starts with a dash gets "./" so it cannot become an option.
func Expand(arg string, v Values) string {
	return placeholder.ReplaceAllStringFunc(arg, func(m string) string {
		val := v.lookup(m[1 : len(m)-1])
		if strings.HasPrefix(val, "-") {
			val = "./" + val
		}
		return val
	})
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CheckProgram applies the rules that keep a hook from becoming a way to run something unexpected.
func CheckProgram(program, downloadDir string) (string, error) {
	if !filepath.IsAbs(program) {
		return "", errors.New("the program must be an absolute path, nothing is looked up in PATH")
	}
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		return "", errors.New("the program does not exist")
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.Mode().IsRegular() {
		return "", errors.New("the program is not a regular file")
	}
	if runtime.GOOS != "windows" {
		if fi.Mode().Perm()&0o111 == 0 {
			return "", errors.New("the program is not executable")
		}
		if fi.Mode().Perm()&0o002 != 0 {
			return "", errors.New("the program is writable by everyone, refusing to run it")
		}
	}
	if downloadDir != "" {
		if dd, err := filepath.EvalSymlinks(downloadDir); err == nil {
			if rel, err := filepath.Rel(dd, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", errors.New("the program is inside the download folder, downloaded files are never run")
			}
		}
	}
	return real, nil
}

func Validate(c Config, downloadDir string) error {
	if len(c.Hooks) > maxHooks {
		return fmt.Errorf("at most %d hooks", maxHooks)
	}
	for i, h := range c.Hooks {
		n := i + 1
		if h.Event != EventFinish && h.Event != EventIdle {
			return fmt.Errorf("hook %d: the event must be finish or idle", n)
		}
		if len(h.Args) > maxArgs {
			return fmt.Errorf("hook %d: at most %d arguments", n, maxArgs)
		}
		for _, a := range h.Args {
			if strings.ContainsRune(a, 0) || len(a) > 1000 {
				return fmt.Errorf("hook %d: invalid argument", n)
			}
		}
		if h.Timeout < 0 || h.Timeout > maxTimeout {
			return fmt.Errorf("hook %d: timeout up to %d seconds", n, maxTimeout)
		}
		if h.Match != "" {
			if _, err := regexp.Compile("(?i)" + h.Match); err != nil {
				return fmt.Errorf("hook %d: invalid pattern: %v", n, err)
			}
		}
		if _, err := CheckProgram(h.Program, downloadDir); err != nil {
			return fmt.Errorf("hook %d: %v", n, err)
		}
	}
	return nil
}

// Pin records the current checksum of every program, so a program replaced later is not run.
func Pin(c Config, downloadDir string) (Config, error) {
	out := Config{Hooks: make([]Hook, len(c.Hooks))}
	copy(out.Hooks, c.Hooks)
	for i, h := range out.Hooks {
		real, err := CheckProgram(h.Program, downloadDir)
		if err != nil {
			return c, err
		}
		sum, err := fileSHA256(real)
		if err != nil {
			return c, err
		}
		out.Hooks[i].SHA256 = sum
	}
	return out, nil
}

func cleanEnv() []string {
	env := []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	for _, k := range []string{"HOME", "USER", "DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "SYSTEMROOT"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type Result struct {
	Output string
	Err    error
}

// Run starts one hook. It never uses a shell, runs with a small environment, no input, a timeout and the
// arguments exactly as listed in the configuration.
func Run(ctx context.Context, h Hook, v Values, downloadDir string) Result {
	real, err := CheckProgram(h.Program, downloadDir)
	if err != nil {
		return Result{Err: err}
	}
	if h.SHA256 == "" {
		return Result{Err: errors.New("the program has no recorded checksum, save the hook again")}
	}
	if sum, err := fileSHA256(real); err != nil || !strings.EqualFold(sum, h.SHA256) {
		return Result{Err: errors.New("the program changed since it was saved, refusing to run it")}
	}
	if h.Match != "" && v.Name != "" {
		if re, err := regexp.Compile("(?i)" + h.Match); err == nil && !re.MatchString(v.Name) {
			return Result{Err: nil}
		}
	}
	timeout := time.Duration(h.Timeout) * time.Second
	if timeout <= 0 {
		timeout = defaultTimout * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := make([]string, len(h.Args))
	for i, a := range h.Args {
		args[i] = Expand(a, v)
	}
	cmd := exec.CommandContext(ctx, real, args...)
	cmd.Env = cleanEnv()
	cmd.Stdin = nil
	cmd.Dir = os.TempDir()
	var out bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &out, left: maxOutput}
	cmd.Stderr = &limitedWriter{w: &out, left: maxOutput}
	cmd.WaitDelay = 2 * time.Second
	setProcessGroup(cmd)
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("stopped after %s", timeout)
	}
	return Result{Output: strings.TrimSpace(out.String()), Err: err}
}

type limitedWriter struct {
	w    io.Writer
	left int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	n := len(p)
	if l.left <= 0 {
		return n, nil
	}
	if len(p) > l.left {
		p = p[:l.left]
	}
	l.left -= len(p)
	l.w.Write(p)
	return n, nil
}

func Load(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("hooks file: %w", err)
	}
	return c, nil
}

func Save(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
