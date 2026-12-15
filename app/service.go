package app

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"godownloader"
	"godownloader/accounts"
	"godownloader/captcha"
	"godownloader/engine"
	"godownloader/netstats"
	"godownloader/par2"
	"godownloader/plugin"
	"godownloader/plugins/all"
	"godownloader/plugins/nzb"
	"godownloader/reconnect"
	"godownloader/updater"
)

//go:embed all:frontend
var Assets embed.FS

type About struct {
	Unofficial string `json:"unofficial"`
	Credits    string `json:"credits"`
	Disclaimer string `json:"disclaimer"`
	Version    string `json:"version"`
}

type GrabOptions struct {
	Dir     string `json:"dir"`
	Package string `json:"package"`
	Comment string `json:"comment"`
}

type FolderPicker func(current string) (string, error)

type Capabilities struct {
	PickFolder bool `json:"pickFolder"`
	Frameless  bool `json:"frameless"`
	PickFile   bool `json:"pickFile"`
	Hooks      bool `json:"hooks"`
	FFmpeg     bool `json:"ffmpeg"`
}

type Service struct {
	Version              string
	themeDir             string
	filePicker           FilePicker
	clipRead             func() (string, bool)
	picker               FolderPicker
	upd                  *updater.Client
	notify               func(title, body string)
	notifyMu             sync.Mutex
	doneCount, failCount int
	lastName             string
	notifyTimer          *time.Timer
	NotifyDelay          time.Duration
	captchaScript        string
	speed                speedtestState
	updRel               *updater.Release
	pendingUpdate        *updater.Info
	vpnPaused            bool
	feedSt               feedState
	auto                 autoState
	exposeDesktopOnly    bool
	secrets              accounts.SecretStore
	remote               remoteState
	hist                 historyState
	health               struct{ last time.Time }

	eng          *engine.Engine
	accounts     *accounts.Manager
	settingsPath string
	emit         func(engine.Event)

	mu         sync.Mutex
	settingsMu sync.Mutex
	subs       map[chan engine.Event]struct{}

	schedMu   sync.Mutex
	schedLast map[int]string
	opener    func(string) error
	quitter   func()
	exePath   string
	spawn     func(exe string, args []string) error
	frameless bool
	cfgMu     sync.Mutex
	rnd       func(int) int
	promoCfg  *PromoConfig
	power     func(string) error
	inhibit   Inhibitor
	awake     awakeState
	quitOnce  sync.Once
	clipMu    sync.Mutex
	lastClip  string
	cnlMu     sync.Mutex
	cnlSrv    *http.Server
	cnlAddr   string
	cnlWant   string
	cnlListen string
	cnlAdded  atomic.Int64
}

type Paths struct {
	Config    string
	Downloads string
	Secrets   accounts.SecretStore
}

func DefaultPaths() (Paths, error) {
	p := Paths{Config: os.Getenv("GODL_CONFIG"), Downloads: os.Getenv("GODL_DIR")}
	if p.Config == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return p, err
		}
		p.Config = filepath.Join(dir, "godownloader")
	}
	if p.Downloads == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return p, err
		}
		p.Downloads = filepath.Join(home, "Downloads")
	}
	if os.Getenv("GODL_SECRETS") == "memory" {
		p.Secrets = &accounts.MemoryStore{}
	}
	return p, nil
}

func NewService(version string, p Paths) (*Service, error) {
	var eng *engine.Engine
	var acc *accounts.Manager
	reg := all.RegistryWith(func() nzb.Server {
		if eng == nil {
			return nzb.Server{}
		}
		st := eng.Settings()
		return nzb.Server{Host: st.UsenetHost, Port: st.UsenetPort, TLS: st.UsenetTLS, Connections: st.UsenetConnections}
	}, func(host string) bool {
		if acc == nil {
			return false
		}
		_, _, ok := acc.Credentials(host)
		return ok
	})
	svc, err := NewServiceWith(version, p, reg)
	if svc != nil {
		eng = svc.eng
		acc = svc.accounts
	}
	return svc, err
}

func NewServiceWith(version string, p Paths, reg *plugin.Registry) (*Service, error) {
	settings := engine.Settings{DownloadDir: p.Downloads, MaxParallel: 3, Chunks: 1, CloseToTray: true, AutoUpdate: true, KeepAwake: true}
	settingsPath := filepath.Join(p.Config, "settings.json")
	if b, err := os.ReadFile(settingsPath); err == nil {
		json.Unmarshal(b, &settings)
	}
	if settings.DownloadDir == "" {
		settings.DownloadDir = p.Downloads
	}
	secrets := p.Secrets
	if secrets == nil {
		secrets = accounts.KeyringStore{}
	}
	acc, err := accounts.NewManager(filepath.Join(p.Config, "accounts.json"), secrets)
	if err != nil {
		return nil, err
	}
	e := engine.New(engine.Config{
		OnSettings: func(st engine.Settings) {
			if b, err := json.MarshalIndent(st, "", "  "); err == nil {
				os.MkdirAll(filepath.Dir(settingsPath), 0o755)
				os.WriteFile(settingsPath, b, 0o600)
			}
		},
		Accounts:  acc,
		Settings:  settings,
		Registry:  reg,
		StatePath: filepath.Join(p.Config, "queue.json"),
	})
	if err := e.Load(); err != nil {
		return nil, err
	}
	return &Service{exePath: currentExe(), Version: version, upd: updater.New(version), themeDir: filepath.Join(p.Config, "themes"), eng: e, accounts: acc, secrets: secrets, settingsPath: settingsPath, subs: map[chan engine.Event]struct{}{}}, nil
}

func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.Run(ctx, func(ev engine.Event) { application.Get().Event.Emit("link", ev) })
	return nil
}

func (s *Service) Run(ctx context.Context, emit func(engine.Event)) {
	s.emit = emit
	events, unsub := s.eng.Subscribe()
	s.eng.Spawn(ctx)
	s.eng.Autostart()
	if err := s.ApplyClickNLoad(); err != nil {
		s.eng.Logf("Click'n'Load could not start: %v", err)
	}
	if err := s.ApplyRemote(); err != nil {
		s.eng.Logf("remote access could not start: %v", err)
	}
	s.runWatchFolder(ctx, 2*time.Second)
	go s.updateLoop(ctx, 6*time.Hour)
	go s.runVPNGuard(ctx, 2*time.Second)
	go s.runFeeds(ctx, 30*time.Second)
	go s.runHealth(ctx, 10*time.Minute)
	s.RunScheduler(ctx, time.Now, 5*time.Second)
	go func() {
		defer unsub()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				if s.emit != nil {
					s.emit(ev)
				}
				if ev.Kind == engine.EventProgress {
					s.broadcast(ev)
					continue
				}
				s.trackCompletions(ev)
				s.automate(ev)
				s.checkAfterDownloads(ev)
				s.updateKeepAwake()
				s.broadcast(ev)
			}
		}
	}()
}

func (s *Service) trackCompletions(ev engine.Event) {
	if ev.Kind != engine.EventState || !s.hasNotifier() {
		return
	}
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	switch ev.Link.State {
	case engine.Finished:
		s.doneCount++
		s.lastName = ev.Link.Name
	case engine.Failed:
		s.failCount++
	default:
		return
	}
	if s.notifyTimer != nil {
		s.notifyTimer.Stop()
	}
	s.notifyTimer = time.AfterFunc(s.notifyDelay(), s.flushNotification)
}

func (s *Service) notifyDelay() time.Duration {
	if s.NotifyDelay > 0 {
		return s.NotifyDelay
	}
	return 600 * time.Millisecond
}

func (s *Service) flushNotification() {
	if !s.eng.Idle() {
		s.notifyMu.Lock()
		s.notifyTimer = time.AfterFunc(s.notifyDelay(), s.flushNotification)
		s.notifyMu.Unlock()
		return
	}
	s.notifyMu.Lock()
	done, failed, name := s.doneCount, s.failCount, s.lastName
	s.doneCount, s.failCount = 0, 0
	s.notifyMu.Unlock()
	if done+failed == 0 || s.eng.Settings().NotifyOff {
		return
	}
	switch {
	case failed == 0 && done == 1:
		s.notifyUpdate("Download finished", name)
	case failed == 0:
		s.notifyUpdate("Downloads finished", fmt.Sprintf("%d downloads finished", done))
	default:
		s.notifyUpdate("Downloads finished with errors", fmt.Sprintf("%d finished, %d failed", done, failed))
	}
}

func (s *Service) broadcast(ev engine.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Service) subscribeWeb() (chan engine.Event, func()) {
	ch := make(chan engine.Event, 512)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

func (s *Service) Grab(ctx context.Context, text string, opts GrabOptions) []engine.Link {
	return s.eng.Grab(ctx, engine.ExtractLinks(text), engine.Options{Dir: opts.Dir, Package: opts.Package, Comment: opts.Comment})
}

func (s *Service) Commit(ids []int, start bool) error { return s.eng.Commit(ids, start) }

func (s *Service) Links() []engine.Link { return s.eng.Links() }

func (s *Service) Start() { s.eng.StartAll() }

func (s *Service) Stop() { s.eng.StopAll() }

func (s *Service) Flush() {
	s.eng.Flush()
}

func (s *Service) TogglePause() bool { return s.eng.TogglePause() }

func (s *Service) Pause(id int) error { return s.eng.Pause(id) }

func (s *Service) Resume(id int) error { return s.eng.Resume(id) }

func (s *Service) Reset(id int) error { return s.eng.Reset(id) }

func (s *Service) Remove(ids []int) int { return s.eng.Remove(ids) }

func (s *Service) SetMediaMode(ids []int, mode string) (int, error) {
	return s.eng.SetMediaMode(ids, mode)
}

func (s *Service) SetEncryption(ids []int, mode, password string) error {
	return s.eng.SetEncryption(ids, mode, password)
}

func (s *Service) Decrypt(ids []int, password string) ([]string, error) {
	return s.eng.Decrypt(ids, password)
}

func (s *Service) SetMediaQuality(ids []int, quality string) (int, error) {
	return s.eng.SetMediaQuality(ids, quality)
}

func (s *Service) ChooseVariant(id int) error { return s.eng.ChooseVariant(id) }

func (s *Service) RemoveWithFiles(ids []int) int { return s.eng.RemoveWithFiles(ids) }

func (s *Service) ClearFinished() int { return s.eng.ClearFinished() }

func (s *Service) Move(ids []int, where string) { s.eng.Move(ids, where) }

func (s *Service) Extract(ctx context.Context, ids []int, password string) []engine.ExtractResult {
	return s.eng.Extract(ctx, ids, password)
}

func (s *Service) ReconnectNow(ctx context.Context) (reconnect.Result, error) {
	return s.eng.ReconnectNow(ctx)
}

func (s *Service) Plugins() []plugin.Info { return s.eng.Plugins() }

func (s *Service) Running() bool { return s.eng.Running() }

func (s *Service) Settings() engine.Settings { return s.eng.Settings() }

func (s *Service) UpdateSettings(patch map[string]any) (engine.Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	cur, err := json.Marshal(s.eng.Settings())
	if err != nil {
		return engine.Settings{}, err
	}
	merged := map[string]any{}
	json.Unmarshal(cur, &merged)
	for k, v := range patch {
		merged[k] = v
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return engine.Settings{}, err
	}
	var next engine.Settings
	if err := json.Unmarshal(b, &next); err != nil {
		return engine.Settings{}, err
	}
	if err := engine.ValidateFilters(next.Filters); err != nil {
		return engine.Settings{}, err
	}
	if err := engine.ValidatePackagizer(next.Packagizer); err != nil {
		return engine.Settings{}, err
	}
	if err := engine.ValidateSchedules(next.Schedules); err != nil {
		return engine.Settings{}, err
	}
	if next.RemoteAPI && !s.hasRemoteToken() {
		return engine.Settings{}, errors.New("create an access token first")
	}
	if err := engine.ValidateFeeds(next.Feeds); err != nil {
		return engine.Settings{}, err
	}
	if err := engine.ValidatePrivacy(next); err != nil {
		return engine.Settings{}, err
	}
	if err := engine.ValidateProxy(next); err != nil {
		return engine.Settings{}, err
	}
	if err := reconnect.ValidateCommand(reconnect.Config{Mode: next.ReconnectMode, Command: next.ReconnectCommand}); err != nil {
		return engine.Settings{}, err
	}
	return s.SetSettings(next), nil
}

func (s *Service) SetSettings(in engine.Settings) engine.Settings {
	out := s.eng.SetSettings(in)
	if err := s.ApplyClickNLoad(); err != nil {
		s.eng.Logf("Click'n'Load could not start: %v", err)
	}
	if err := s.ApplyRemote(); err != nil {
		s.eng.Logf("remote access could not start: %v", err)
	}
	return out
}

func (s *Service) SetNotifier(f func(title, body string)) {
	s.cfgMu.Lock()
	s.notify = f
	s.cfgMu.Unlock()
}

func (s *Service) SetFolderPicker(p FolderPicker) { s.picker = p }

func (s *Service) SetFrameless(v bool) {
	s.cfgMu.Lock()
	s.frameless = v
	s.cfgMu.Unlock()
}

func (s *Service) Capabilities() Capabilities {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return Capabilities{PickFolder: s.picker != nil, PickFile: s.filePicker != nil, Frameless: s.frameless, Hooks: s.isDesktop(), FFmpeg: s.eng.HasFFmpeg()}
}

func (s *Service) PickFolder(current string) (string, error) {
	if s.picker == nil {
		return "", errors.New("choosing a folder is not available here")
	}
	return s.picker(current)
}

func (s *Service) SetUpdater(c *updater.Client) {
	s.cfgMu.Lock()
	s.upd = c
	s.cfgMu.Unlock()
}

func (s *Service) updater() *updater.Client {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return s.upd
}

func (s *Service) CheckUpdate(ctx context.Context) (updater.Info, error) {
	info, rel, err := s.updater().Check(ctx)
	if err != nil {
		return info, err
	}
	s.cfgMu.Lock()
	s.updRel = rel
	s.cfgMu.Unlock()
	return info, nil
}

func (s *Service) ApplyUpdate(ctx context.Context) ([]string, error) {
	s.cfgMu.Lock()
	rel := s.updRel
	s.cfgMu.Unlock()
	if rel == nil {
		return nil, errors.New("check for updates first")
	}
	return s.updater().Apply(ctx, rel)
}

func (s *Service) Log() []string { return s.eng.Log() }

func (s *Service) Captchas() []captcha.Challenge { return s.eng.Captcha().Pending() }

func (s *Service) AnswerCaptcha(id int, answer string) error {
	return s.eng.Captcha().Answer(id, answer)
}

func (s *Service) SkipCaptcha(id int) error { return s.eng.Captcha().Skip(id) }

func (s *Service) Accounts() []accounts.Account { return s.accounts.List() }

func (s *Service) AddAccount(host, username, password string) (accounts.Account, error) {
	return s.accounts.Add(host, username, password)
}

func (s *Service) RemoveAccount(id string) error { return s.accounts.Remove(id) }

func (s *Service) Engine() *engine.Engine { return s.eng }

func (s *Service) About() About {
	return About{Unofficial: godownloader.Unofficial, Credits: godownloader.Credits, Disclaimer: godownloader.Disclaimer, Version: s.Version}
}

func (s *Service) SetPriority(ids []int, priority int) { s.eng.SetPriority(ids, priority) }

func (s *Service) SetEnabled(ids []int, enabled bool) { s.eng.SetEnabled(ids, enabled) }

func (s *Service) SetPassword(ids []int, password string) { s.eng.SetPassword(ids, password) }

func (s *Service) Rename(id int, name string) error { return s.eng.Rename(id, name) }

func (s *Service) SetPackage(ids []int, name string) error { return s.eng.SetPackage(ids, name) }

func (s *Service) SetFolder(ids []int, dir string) error { return s.eng.SetFolder(ids, dir) }

func (s *Service) Recheck(ctx context.Context, ids []int) int { return s.eng.Recheck(ctx, ids) }

func (s *Service) SetComment(ids []int, comment string) { s.eng.SetComment(ids, comment) }

type NetSample struct {
	Supported bool   `json:"supported"`
	Rx        uint64 `json:"rx"`
	Tx        uint64 `json:"tx"`
	Iface     string `json:"iface"`
}

func (s *Service) NetStats() NetSample {
	c, err := netstats.Read()
	if err != nil {
		return NetSample{}
	}
	return NetSample{Supported: true, Rx: c.Rx, Tx: c.Tx, Iface: c.Iface}
}

func (s *Service) Backup() (string, error) {
	st := s.eng.Settings()
	st.Rev = 0
	b, err := json.MarshalIndent(map[string]any{"settings": st, "links": s.eng.Links()}, "", "  ")
	return string(b), err
}

func (s *Service) VerifyPar2(id int) (string, error) {
	dest, err := s.linkByID(id)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(dest), ".par2") {
		return "", errors.New("select a .par2 file")
	}
	r, err := par2.Verify(dest)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, f := range r.Files {
		fmt.Fprintf(&b, "%s: %s", f.Name, f.Status)
		if f.Status == "damaged" {
			fmt.Fprintf(&b, " (%d of %d blocks bad)", f.Damaged, f.Total)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Recovery blocks available: %d", r.Recovery)
	return b.String(), nil
}

func (s *Service) hasNotifier() bool {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return s.notify != nil
}
