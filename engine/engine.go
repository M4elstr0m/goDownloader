package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"godownloader/browser"
	"godownloader/captcha"
	"godownloader/captcha/services"
	"godownloader/extract"
	"godownloader/plugin"
	"godownloader/reconnect"
	"godownloader/transfer"
)

type State string

const (
	Grabbed     State = "grabbed"
	Queued      State = "queued"
	Downloading State = "downloading"
	Paused      State = "paused"
	Finished    State = "finished"
	Failed      State = "failed"
)

const (
	IfExistsRename    = "rename"
	IfExistsOverwrite = "overwrite"
	IfExistsSkip      = "skip"

	ProxySystem = "system"
	ProxyNone   = "none"
	ProxyCustom = "custom"

	AutostartNever       = "never"
	AutostartAlways      = "always"
	AutostartLastSession = "lastsession"

	RemoveNever       = "never"
	RemoveImmediately = "immediately"

	pausedSpeed = 10 << 10
	workerPool  = 32
)

type Link struct {
	ID          int         `json:"id"`
	URL         string      `json:"url"`
	Plugin      string      `json:"plugin"`
	Direct      string      `json:"direct"`
	Header      http.Header `json:"header,omitempty"`
	Name        string      `json:"name"`
	Package     string      `json:"package"`
	Comment     string      `json:"comment,omitempty"`
	Host        string      `json:"host"`
	Online      bool        `json:"online"`
	Connections int         `json:"connections"`
	Speed       int64       `json:"speed"`
	Dest        string      `json:"dest"`
	Size        int64       `json:"size"`
	Done        int64       `json:"done"`
	SHA256      string      `json:"sha256,omitempty"`
	Hash        string      `json:"hash,omitempty"`
	Kind        string      `json:"kind,omitempty"`
	State       State       `json:"state"`
	Error       string      `json:"error,omitempty"`
	Extracted   string      `json:"extracted,omitempty"`
	Priority    int         `json:"priority,omitempty"`
	Disabled    bool        `json:"disabled,omitempty"`
	Password    string      `json:"password,omitempty"`
	Group       string      `json:"group,omitempty"`
	Height      int         `json:"height,omitempty"`
	Merge       bool        `json:"merge,omitempty"`
	Encrypt     string      `json:"encrypt,omitempty"`
	Encrypted   string      `json:"encrypted,omitempty"`
}

type EventKind string

const (
	EventAdded    EventKind = "added"
	EventState    EventKind = "state"
	EventProgress EventKind = "progress"
	EventRemoved  EventKind = "removed"
	EventOrder    EventKind = "order"
	EventSettings EventKind = "settings"
	EventCaptcha  EventKind = "captcha"
)

type Event struct {
	Kind        EventKind
	Link        Link
	Settings    *Settings
	Captcha     *captcha.Challenge
	CaptchaDone bool
}

type Settings struct {
	DownloadDir       string           `json:"downloadDir"`
	MaxParallel       int              `json:"maxParallel"`
	MaxPerHostOn      bool             `json:"maxPerHostOn"`
	MaxPerHost        int              `json:"maxPerHost"`
	Chunks            int              `json:"chunks"`
	SpeedLimitOn      bool             `json:"speedLimitOn"`
	SpeedLimit        int64            `json:"speedLimit"`
	RemoveFinished    string           `json:"removeFinished"`
	IfExists          string           `json:"ifExists"`
	Autostart         string           `json:"autostart"`
	Theme             string           `json:"theme"`
	NotifyOff         bool             `json:"notifyOff"`
	AutoExtract       bool             `json:"autoExtract"`
	ExtractPasswords  string           `json:"extractPasswords"`
	DisabledPlugins   []string         `json:"disabledPlugins"`
	CaptchaTimeout    int              `json:"captchaTimeout"`
	ClickNLoad        bool             `json:"clickNLoad"`
	ClickNLoadPort    int              `json:"clickNLoadPort"`
	WatchDir          string           `json:"watchDir"`
	AfterDownloads    string           `json:"afterDownloads"`
	KeepAwake         bool             `json:"keepAwake"`
	CloseToTray       bool             `json:"closeToTray"`
	PromoOff          bool             `json:"promoOff"`
	AutoUpdate        bool             `json:"autoUpdate"`
	AutoInstall       bool             `json:"autoInstall"`
	CaptchaServices   []string         `json:"captchaServices"`
	Schedules         []ScheduleRule   `json:"schedules"`
	ClipboardMonitor  bool             `json:"clipboardMonitor"`
	ByteUnit          string           `json:"byteUnit"`
	LineSpeedMbit     int              `json:"lineSpeedMbit"`
	BindInterface     string           `json:"bindInterface"`
	VPNGuard          bool             `json:"vpnGuard"`
	DohURL            string           `json:"dohUrl"`
	ProxyRules        []ProxyRule      `json:"proxyRules"`
	UARules           []UARule         `json:"uaRules"`
	CookieRules       []CookieRule     `json:"cookieRules"`
	Feeds             []Feed           `json:"feeds"`
	RemoteAPI         bool             `json:"remoteApi"`
	RemotePort        int              `json:"remotePort"`
	RemoteLAN         bool             `json:"remoteLan"`
	RecheckHours      int              `json:"recheckHours"`
	MediaOneLink      bool             `json:"mediaOneLink"`
	SkipQualityPrompt bool             `json:"skipQualityPrompt"`
	Language          string           `json:"language"`
	UsenetHost        string           `json:"usenetHost"`
	UsenetPort        int              `json:"usenetPort"`
	UsenetTLS         bool             `json:"usenetTls"`
	UsenetConnections int              `json:"usenetConnections"`
	ReconnectMode     string           `json:"reconnectMode"`
	ReconnectCommand  string           `json:"reconnectCommand"`
	ReconnectDevice   string           `json:"reconnectDevice"`
	ReconnectIPCheck  string           `json:"reconnectIpCheck"`
	AutoReconnect     bool             `json:"autoReconnect"`
	Filters           []FilterRule     `json:"filters"`
	Packagizer        []PackagizerRule `json:"packagizer"`
	ProxyMode         string           `json:"proxyMode"`
	ProxyURL          string           `json:"proxyUrl"`
	ProxyBypass       string           `json:"proxyBypass"`
	Paused            bool             `json:"paused"`
	Rev               int              `json:"rev"`
}

func ValidateProxy(s Settings) error {
	if s.ProxyMode != ProxyCustom {
		return nil
	}
	if strings.TrimSpace(s.ProxyURL) == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(s.ProxyURL))
	if err != nil || u.Host == "" {
		return errors.New("enter the proxy as scheme://host:port")
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return errors.New("proxy scheme must be http, https, socks5 or socks5h")
	}
	if _, has := u.User.Password(); has {
		return errors.New("do not put the proxy password in the URL, add an account for the proxy host in Account Manager")
	}
	return nil
}

func bypassed(host, list string) bool {
	host = strings.ToLower(host)
	for _, entry := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' }) {
		entry = strings.ToLower(strings.TrimPrefix(entry, "*"))
		if entry == "" {
			continue
		}
		if host == strings.TrimPrefix(entry, ".") || strings.HasSuffix(host, entry) && strings.HasPrefix(entry, ".") {
			return true
		}
	}
	return false
}

func (e *Engine) proxyFor(req *http.Request) (*url.URL, error) {
	e.mu.Lock()
	s := e.settings
	e.mu.Unlock()
	for _, r := range s.ProxyRules {
		if !hostMatches(req.URL.Hostname(), r.Host) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(r.Proxy), "direct") {
			return nil, nil
		}
		if u, err := url.Parse(strings.TrimSpace(r.Proxy)); err == nil && u.Host != "" {
			if e.cfg.Accounts != nil && u.User == nil {
				if user, pass, ok := e.cfg.Accounts.Credentials(u.Hostname()); ok {
					u.User = url.UserPassword(user, pass)
				}
			}
			return u, nil
		}
	}
	switch s.ProxyMode {
	case ProxyNone:
		return nil, nil
	case ProxyCustom:
		if bypassed(req.URL.Hostname(), s.ProxyBypass) {
			return nil, nil
		}
		u, err := url.Parse(strings.TrimSpace(s.ProxyURL))
		if err != nil || u.Host == "" {
			return nil, nil
		}
		if e.cfg.Accounts != nil && u.User == nil {
			if user, pass, ok := e.cfg.Accounts.Credentials(u.Hostname()); ok {
				u.User = url.UserPassword(user, pass)
			}
		}
		return u, nil
	}
	return http.ProxyFromEnvironment(req)
}

func (s *Settings) normalize() {
	s.UsenetHost = strings.TrimSpace(s.UsenetHost)
	if s.UsenetPort < 0 || s.UsenetPort > 65535 {
		s.UsenetPort = 0
	}
	if s.UsenetConnections < 1 {
		s.UsenetConnections = 4
	}
	if s.UsenetConnections > 30 {
		s.UsenetConnections = 30
	}
	if s.CaptchaTimeout == 0 {
		s.CaptchaTimeout = 120
	}
	if s.CaptchaTimeout < 10 {
		s.CaptchaTimeout = 10
	}
	if s.CaptchaTimeout > 3600 {
		s.CaptchaTimeout = 3600
	}
	switch s.ReconnectMode {
	case reconnect.ModeOff, reconnect.ModeUPnP, reconnect.ModeCommand:
	default:
		s.ReconnectMode = reconnect.ModeOff
	}
	if s.MaxParallel < 1 {
		s.MaxParallel = 3
	}
	if s.MaxParallel > workerPool {
		s.MaxParallel = workerPool
	}
	if s.MaxPerHost < 1 {
		s.MaxPerHost = 1
	}
	if s.MaxPerHost > workerPool {
		s.MaxPerHost = workerPool
	}
	if s.Chunks < 1 {
		s.Chunks = 1
	}
	if s.Chunks > 20 {
		s.Chunks = 20
	}
	if s.SpeedLimit < 0 {
		s.SpeedLimit = 0
	}
	switch s.RemoveFinished {
	case RemoveNever, RemoveImmediately:
	default:
		s.RemoveFinished = RemoveNever
	}
	switch s.ProxyMode {
	case ProxySystem, ProxyNone, ProxyCustom:
	default:
		s.ProxyMode = ProxySystem
	}
	switch s.Autostart {
	case AutostartNever, AutostartAlways, AutostartLastSession:
	default:
		s.Autostart = AutostartLastSession
	}
	if s.RecheckHours < 0 || s.RecheckHours > 168 {
		s.RecheckHours = 0
	}
	if s.RemotePort < 0 || s.RemotePort > 65535 {
		s.RemotePort = 0
	}
	if s.LineSpeedMbit < 0 {
		s.LineSpeedMbit = 0
	}
	s.BindInterface = strings.TrimSpace(s.BindInterface)
	s.DohURL = strings.TrimSpace(s.DohURL)
	if s.ByteUnit != "o" {
		s.ByteUnit = "B"
	}
	if !languageCode.MatchString(s.Language) {
		s.Language = ""
	}
	switch s.IfExists {
	case IfExistsRename, IfExistsOverwrite, IfExistsSkip:
	default:
		s.IfExists = IfExistsRename
	}
}

var interfaceName = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,32}$`)

var languageCode = regexp.MustCompile(`^([a-z]{2,3}(-[A-Za-z0-9]{2,8})?)?$`)

type FilterRule struct {
	Enabled bool   `json:"enabled"`
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
}

type PackagizerRule struct {
	Enabled bool   `json:"enabled"`
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
	Package string `json:"package"`
	Folder  string `json:"folder"`
}

func (r PackagizerRule) compile() (*regexp.Regexp, error) {
	if r.Package == "" && r.Folder == "" {
		return nil, errors.New("a rule needs a package name or a folder")
	}
	if !filepath.IsAbs(r.Folder) {
		for _, part := range strings.Split(filepath.ToSlash(r.Folder), "/") {
			if part == ".." {
				return nil, errors.New("relative folders must not contain '..'")
			}
		}
	}
	return FilterRule{Field: r.Field, Pattern: r.Pattern}.compile()
}

func ValidatePackagizer(rules []PackagizerRule) error {
	for i, r := range rules {
		if _, err := r.compile(); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return nil
}

func (e *Engine) packagizeLocked(l *Link, dir string, keepPackage bool) (string, string) {
	pkg := l.Package
	for _, r := range e.settings.Packagizer {
		if !r.Enabled {
			continue
		}
		re, err := r.compile()
		if err != nil {
			continue
		}
		subject := map[string]string{"url": l.URL, "host": l.Host, "name": l.Name}[r.Field]
		if !re.MatchString(subject) {
			continue
		}
		if r.Package != "" && !keepPackage {
			pkg = r.Package
		}
		if r.Folder != "" {
			if filepath.IsAbs(r.Folder) {
				dir = filepath.Clean(r.Folder)
			} else {
				dir = filepath.Join(dir, r.Folder)
			}
		}
		break
	}
	return pkg, dir
}

func (r FilterRule) compile() (*regexp.Regexp, error) {
	switch r.Field {
	case "name", "url", "host":
	default:
		return nil, fmt.Errorf("unknown filter field %q", r.Field)
	}
	return regexp.Compile("(?i)" + r.Pattern)
}

func ValidateFilters(rules []FilterRule) error {
	for i, r := range rules {
		if _, err := r.compile(); err != nil {
			return fmt.Errorf("filter %d: %w", i+1, err)
		}
	}
	return nil
}

func (e *Engine) filteredLocked(rawURL, host, name string) bool {
	for _, r := range e.settings.Filters {
		if !r.Enabled {
			continue
		}
		re, err := r.compile()
		if err != nil {
			continue
		}
		subject := map[string]string{"url": rawURL, "host": host, "name": name}[r.Field]
		if subject != "" && re.MatchString(subject) {
			return true
		}
	}
	return false
}

type Config struct {
	Settings          Settings
	Registry          *plugin.Registry
	Client            *http.Client
	StatePath         string
	Captcha           *captcha.Broker
	Accounts          plugin.CredentialSource
	Reconnector       Reconnector
	OnSettings        func(Settings)
	ReconnectCooldown time.Duration
	RetryDelays       []time.Duration
	DoHClient         *http.Client
}

type Options struct {
	SHA256  string
	Dir     string
	Package string
	Comment string
}

type Engine struct {
	cfg      Config
	limiter  *transfer.Limiter
	settings Settings

	mu            sync.Mutex
	cond          *sync.Cond
	running       bool
	wasRunning    bool
	logLines      []string
	ffmpeg        string
	vaultPass     map[string]string
	saveTimer     *time.Timer
	byID          map[int]*Link
	saveDirty     bool
	saveMu        sync.Mutex
	reconnecting  bool
	lastReconnect time.Time
	links         []*Link
	nextID        int
	active        int
	retries       map[int]int
	notBefore     map[int]time.Time
	cancels       map[int]context.CancelFunc
	paused        map[int]bool
	subs          map[int]chan Event
	dohMu         sync.Mutex
	dohc          *dohHolder
	nextSub       int
}

func New(cfg Config) *Engine {
	cfg.Settings.normalize()
	var e *Engine
	var ua *uaTransport
	if cfg.Client == nil {
		jar, _ := cookiejar.New(nil)
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = func(r *http.Request) (*url.URL, error) { return e.proxyFor(r) }
		tr.ResponseHeaderTimeout = 45 * time.Second
		tr.TLSHandshakeTimeout = 15 * time.Second
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) { return e.dial(ctx, network, addr) }
		browser.WrapTransport(tr)
		ua = &uaTransport{base: tr}
		cfg.Client = &http.Client{Jar: jar, Transport: ua}
	}
	if cfg.Registry == nil {
		cfg.Registry = &plugin.Registry{}
	}
	if cfg.RetryDelays == nil {
		cfg.RetryDelays = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second}
	}
	if cfg.Captcha == nil {
		cfg.Captcha = captcha.NewBroker()
	}
	e = &Engine{
		cfg:       cfg,
		limiter:   transfer.NewLimiter(),
		settings:  cfg.Settings,
		nextID:    1,
		cancels:   map[int]context.CancelFunc{},
		paused:    map[int]bool{},
		retries:   map[int]int{},
		notBefore: map[int]time.Time{},
		subs:      map[int]chan Event{},
	}
	if ua != nil {
		ua.e = e
	}
	e.cond = sync.NewCond(&e.mu)
	e.cfg.Registry.SetDisabled(cfg.Settings.DisabledPlugins)
	e.applyLimiterLocked()
	return e
}

const maxLogLines = 500

func (e *Engine) logLocked(format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + fmt.Sprintf(format, args...)
	e.logLines = append(e.logLines, line)
	if len(e.logLines) > maxLogLines {
		e.logLines = e.logLines[len(e.logLines)-maxLogLines:]
	}
}

func (e *Engine) Log() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.logLines...)
}

func (e *Engine) Plugins() []plugin.Info { return e.cfg.Registry.List() }

func (e *Engine) Captcha() *captcha.Broker { return e.cfg.Captcha }

func (e *Engine) Client() *http.Client { return e.cfg.Client }

func (e *Engine) Settings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.settings
}

func (e *Engine) SetSettings(s Settings) Settings {
	s.normalize()
	e.mu.Lock()
	defer e.mu.Unlock()
	s.Paused = e.settings.Paused
	s.Rev = e.settings.Rev
	e.settings = s
	e.cfg.Registry.SetDisabled(s.DisabledPlugins)
	e.applyLimiterLocked()
	if e.cfg.OnSettings != nil {
		e.cfg.OnSettings(e.settings)
	}
	e.publishSettingsLocked()
	e.cond.Broadcast()
	return e.settings
}

func (e *Engine) publishSettingsLocked() {
	e.settings.Rev++
	snap := e.settings
	e.publishLocked(Event{Kind: EventSettings, Settings: &snap})
}

func (e *Engine) applyLimiterLocked() {
	switch {
	case e.settings.Paused:
		e.limiter.SetRate(pausedSpeed)
	case e.settings.SpeedLimitOn && e.settings.SpeedLimit > 0:
		e.limiter.SetRate(e.settings.SpeedLimit)
	default:
		e.limiter.SetRate(0)
	}
}

func (e *Engine) Subscribe() (<-chan Event, func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id := e.nextSub
	e.nextSub++
	ch := make(chan Event, 512)
	e.subs[id] = ch
	return ch, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if c, ok := e.subs[id]; ok {
			delete(e.subs, id)
			close(c)
		}
	}
}

func (e *Engine) publishLocked(ev Event) {
	for _, ch := range e.subs {
		select {
		case ch <- ev:
		default:
			if ev.Kind != EventProgress {
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- ev:
				default:
				}
			}
		}
	}
}

func (e *Engine) emitLocked(kind EventKind, l *Link) {
	e.publishLocked(Event{Kind: kind, Link: *l})
}

type grabItem struct {
	raw string
	h   plugin.Hoster
	res *plugin.Resolved
	err error
}

type grabOutcome struct {
	items []grabItem
	pkg   string
}

const maxCrawlDepth = 2

func (e *Engine) resolveOne(ctx context.Context, raw string, depth int) grabOutcome {
	h, u, err := e.cfg.Registry.Find(raw)
	if err != nil {
		return grabOutcome{items: []grabItem{{raw: raw, err: err}}}
	}
	if ex, ok := h.(plugin.Expander); ok {
		exp, err := ex.Expand(ctx, e.cfg.Client, u)
		if err != nil {
			return grabOutcome{items: []grabItem{{raw: raw, h: h, err: err}}}
		}
		if exp != nil {
			o := grabOutcome{pkg: exp.Package}
			for _, r := range exp.Items {
				src := r.Source
				if src == "" {
					src = raw
				}
				o.items = append(o.items, grabItem{raw: src, h: h, res: r})
			}
			if depth < maxCrawlDepth {
				seen := map[string]bool{raw: true}
				for _, link := range exp.Links {
					if seen[link] {
						continue
					}
					seen[link] = true
					o.items = append(o.items, e.resolveOne(ctx, link, depth+1).items...)
				}
			}
			if depth < maxCrawlDepth {
				for _, link := range exp.Optional {
					if link == raw {
						continue
					}
					for _, it := range e.resolveOne(ctx, link, depth+1).items {
						if it.err == nil {
							o.items = append(o.items, it)
						}
					}
				}
			}
			if depth < maxCrawlDepth {
				for _, link := range exp.Hosted {
					if link == raw || !e.cfg.Registry.FindSpecific(link) {
						continue
					}
					for _, it := range e.resolveOne(ctx, link, depth+1).items {
						if it.err == nil {
							o.items = append(o.items, it)
						}
					}
				}
			}
			var unique []grabItem
			seenRaw := map[string]bool{}
			for _, it := range o.items {
				if seenRaw[it.raw] {
					continue
				}
				seenRaw[it.raw] = true
				unique = append(unique, it)
			}
			o.items = unique
			if len(o.items) == 0 {
				o.items = []grabItem{{raw: raw, h: h, err: errors.New("nothing downloadable found")}}
			}
			return o
		}
	}
	res, err := h.Resolve(ctx, e.cfg.Client, u)
	return grabOutcome{items: []grabItem{{raw: raw, h: h, res: res, err: err}}}
}

func (e *Engine) Grab(ctx context.Context, rawURLs []string, opts Options) []Link {
	ctx = plugin.WithCredentials(ctx, e.cfg.Accounts)
	if !e.Settings().MediaOneLink {
		ctx = plugin.WithOption(ctx, "media", "all")
	}
	ctx = e.withBind(ctx)
	var urls []string
	for _, u := range rawURLs {
		if u = strings.TrimSpace(u); u != "" {
			urls = append(urls, u)
		}
	}
	e.mu.Lock()
	known := map[string]bool{}
	for _, l := range e.links {
		known[l.URL] = true
	}
	e.mu.Unlock()
	var fresh []string
	seen := map[string]bool{}
	for _, u := range urls {
		if !known[u] && !seen[u] {
			fresh = append(fresh, u)
			seen[u] = true
		}
	}
	urls = fresh
	results := make([]grabOutcome, len(urls))
	forEachLimited(len(urls), resolveWorkers, func(i int) { results[i] = e.resolveOne(ctx, urls[i], 0) })
	e.fillSizes(ctx, results)

	e.mu.Lock()
	defer e.mu.Unlock()
	dir := opts.Dir
	if dir == "" {
		dir = e.settings.DownloadDir
	}
	var out []Link
	for _, o := range results {
		pkg := opts.Package
		if pkg == "" {
			pkg = o.pkg
		}
		if pkg == "" {
			pkg = "Various Package"
			if len(results) == 1 && len(o.items) == 1 && o.items[0].err == nil {
				n := plugin.Sanitize(o.items[0].res.Name)
				pkg = strings.TrimSuffix(n, filepath.Ext(n))
			}
		}
		for _, r := range o.items {
			host := ""
			if u, err := url.Parse(r.raw); err == nil {
				host = u.Hostname()
			}
			name := ""
			if r.err == nil {
				name = r.res.Name
			}
			if e.filteredLocked(r.raw, host, name) {
				continue
			}
			l := &Link{ID: e.nextID, URL: r.raw, Package: pkg, Comment: opts.Comment, SHA256: opts.SHA256, State: Grabbed}
			e.nextID++
			if u, err := url.Parse(r.raw); err == nil {
				l.Host = u.Hostname()
			}
			if r.err != nil {
				l.Name = plugin.FileName(http.Header{}, mustParse(r.raw))
				var ldir string
				l.Package, ldir = e.packagizeLocked(l, dir, opts.Package != "")
				l.Dest = filepath.Join(ldir, plugin.Sanitize(l.Name))
				l.Error = r.err.Error()
				e.logLocked("offline: %s (%s)", r.raw, l.Error)
			} else {
				name := plugin.Sanitize(r.res.Name)
				if name == "" {
					name = "download"
				}
				l.Plugin = r.h.Name()
				l.Hash = r.res.Hash
				l.Kind = r.res.Kind
				l.Group = r.res.Group
				l.Height = r.res.Height
				l.Disabled = r.res.Disabled
				l.Direct = r.res.URL
				l.Header = r.res.Header
				l.Name = name
				l.Size = r.res.Size
				l.Online = true
				var ldir string
				l.Package, ldir = e.packagizeLocked(l, dir, opts.Package != "")
				l.Dest = filepath.Join(ldir, name)
			}
			e.links = append(e.links, l)
			e.byID = nil
			e.emitLocked(EventAdded, l)
			out = append(out, *l)
		}
	}
	e.markDefaultMergesLocked(out)
	e.saveLocked()
	return out
}

func mustParse(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		return &url.URL{}
	}
	return u
}

func (e *Engine) Commit(ids []int, start bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		l := e.find(id)
		if l == nil {
			return fmt.Errorf("no link %d", id)
		}
		if l.State != Grabbed || !l.Online {
			continue
		}
		if e.settings.IfExists == IfExistsSkip && fileExists(l.Dest) {
			l.State = Finished
			l.Done = l.Size
			l.Error = "skipped, file already exists"
			e.emitLocked(EventState, l)
			continue
		}
		l.Dest = e.destLocked(l)
		l.State = Queued
		e.emitLocked(EventState, l)
	}
	if start {
		if !e.running {
			e.logLocked("downloads started")
		}
		e.running = true
	}
	e.pruneVariantsLocked()
	e.saveLocked()
	e.cond.Broadcast()
	return nil
}

func (e *Engine) Add(ctx context.Context, rawURL string, opts Options) (Link, error) {
	got := e.Grab(ctx, []string{rawURL}, opts)
	if len(got) == 0 {
		return Link{}, errors.New("empty url")
	}
	if !got[0].Online {
		id := got[0].ID
		e.Remove([]int{id})
		return Link{}, fmt.Errorf("%s: %s", rawURL, got[0].Error)
	}
	if err := e.Commit([]int{got[0].ID}, false); err != nil {
		return Link{}, err
	}
	for _, l := range e.Links() {
		if l.ID == got[0].ID {
			return l, nil
		}
	}
	return got[0], nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (e *Engine) destLocked(l *Link) string {
	dir := filepath.Dir(l.Dest)
	name := filepath.Base(l.Dest)
	if e.settings.IfExists == IfExistsOverwrite {
		return l.Dest
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 0; ; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		dest := filepath.Join(dir, cand)
		if !e.destTakenLocked(dest, l) {
			return dest
		}
	}
}

func (e *Engine) destTakenLocked(dest string, self *Link) bool {
	for _, l := range e.links {
		if l != self && l.State != Grabbed && l.Dest == dest {
			return true
		}
	}
	for _, p := range []string{dest, transfer.PartPath(dest)} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func (e *Engine) Start(ctx context.Context) {
	e.mu.Lock()
	e.running = true
	e.cond.Broadcast()
	e.mu.Unlock()
	e.Spawn(ctx)
}

func (e *Engine) Spawn(ctx context.Context) {
	events, unsub := e.cfg.Captcha.Subscribe()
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
				c := ev.Challenge
				e.mu.Lock()
				e.publishLocked(Event{Kind: EventCaptcha, Captcha: &c, CaptchaDone: ev.Kind == captcha.EventDone})
				e.mu.Unlock()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		e.mu.Lock()
		e.cond.Broadcast()
		e.mu.Unlock()
	}()
	for i := 0; i < workerPool; i++ {
		go e.worker(ctx)
	}
}

func (e *Engine) Running() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

func (e *Engine) StartAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.logLocked("downloads started")
	e.running = true
	e.settings.Paused = false
	e.applyLimiterLocked()
	e.saveLocked()
	e.cond.Broadcast()
	e.publishSettingsLocked()
}

func (e *Engine) StopAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.logLocked("downloads stopped")
	e.running = false
	e.saveLocked()
	for id, cancel := range e.cancels {
		e.paused[id] = false
		cancel()
	}
	e.publishSettingsLocked()
}

func (e *Engine) TogglePause() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settings.Paused = !e.settings.Paused
	e.applyLimiterLocked()
	e.cond.Broadcast()
	e.publishSettingsLocked()
	return e.settings.Paused
}

func (e *Engine) worker(ctx context.Context) {
	for {
		e.mu.Lock()
		var l *Link
		for {
			if ctx.Err() != nil {
				e.mu.Unlock()
				return
			}
			if e.running && e.active < e.settings.MaxParallel {
				if l = e.nextQueuedLocked(); l != nil {
					break
				}
			}
			e.cond.Wait()
		}
		e.active++
		lctx, cancel := context.WithCancel(plugin.WithCredentials(ctx, e.cfg.Accounts))
		e.cancels[l.ID] = cancel
		l.State = Downloading
		l.Error = ""
		l.Connections = e.settings.Chunks
		e.emitLocked(EventState, l)
		e.saveLocked()
		snapshot := *l
		chunks := e.settings.Chunks
		overwrite := e.settings.IfExists == IfExistsOverwrite
		e.mu.Unlock()

		if h, ok := e.cfg.Registry.ByName(snapshot.Plugin).(plugin.Linker); ok {
			src, _ := url.Parse(snapshot.URL)
			cctx := plugin.WithCredentials(captcha.WithLink(captcha.WithSolver(lctx, e.solverChain()), snapshot.Name), e.cfg.Accounts)
			res, err := h.Link(cctx, e.cfg.Client, src, &plugin.Resolved{Name: snapshot.Name, Size: snapshot.Size, URL: snapshot.Direct, Header: snapshot.Header})
			if err != nil {
				cancel()
				err = fmt.Errorf("could not get download link: %w", err)
				if !errors.Is(err, plugin.ErrTemporary) {
					err = permanentError{err}
				}
				e.finish(ctx, l, err)
				continue
			}
			snapshot.Direct, snapshot.Header = res.URL, res.Header
		}
		if overwrite {
			os.Remove(snapshot.Dest)
		}
		var lastT time.Time
		var lastDone int64
		onProgress := func(done, total int64) {
			e.mu.Lock()
			now := time.Now()
			if !lastT.IsZero() && now.After(lastT) {
				inst := float64(done-lastDone) / now.Sub(lastT).Seconds()
				if l.Speed == 0 {
					l.Speed = int64(inst)
				} else {
					l.Speed = int64(float64(l.Speed)*0.6 + inst*0.4)
				}
			}
			lastT, lastDone = now, done
			l.Done = done
			if total > 0 {
				l.Size = total
			}
			e.emitLocked(EventProgress, l)
			e.mu.Unlock()
		}
		var err error
		if d, ok := e.cfg.Registry.ByName(snapshot.Plugin).(plugin.Downloader); ok {
			lctx = e.withBind(lctx)
			err = d.Download(lctx, e.cfg.Client, &plugin.Resolved{Source: snapshot.URL, Name: snapshot.Name, Size: snapshot.Size, URL: snapshot.Direct, Header: snapshot.Header}, snapshot.Dest, e.limiter, onProgress)
			if err == nil {
				if _, serr := os.Stat(snapshot.Dest); serr != nil {
					err = serr
				}
			}
		} else {
			err = e.download(lctx, snapshot, chunks, onProgress)
		}
		cancel()
		e.finish(ctx, l, err)
	}
}

func (e *Engine) download(ctx context.Context, snapshot Link, chunks int, onProgress func(done, total int64)) error {
	return transfer.Download(ctx, e.cfg.Client, transfer.Request{
		URL:        snapshot.Direct,
		Header:     snapshot.Header,
		Dest:       snapshot.Dest,
		Chunks:     chunks,
		SHA256:     snapshot.SHA256,
		Hash:       snapshot.Hash,
		Limiter:    e.limiter,
		OnProgress: onProgress,
	})
}

func (e *Engine) nextQueuedLocked() *Link {
	if e.reconnecting {
		return nil
	}
	now := time.Now()
	perHost := map[string]int{}
	if e.settings.MaxPerHostOn {
		for _, l := range e.links {
			if l.State == Downloading {
				perHost[l.Host]++
			}
		}
	}
	var best *Link
	for _, l := range e.links {
		if l.State != Queued || l.Disabled || now.Before(e.notBefore[l.ID]) {
			continue
		}
		if e.settings.MaxPerHostOn && perHost[l.Host] >= e.settings.MaxPerHost {
			continue
		}
		if best == nil || l.Priority > best.Priority {
			best = l
		}
	}
	return best
}

type permanentError struct{ error }

func (p permanentError) Unwrap() error { return p.error }

func retryable(err error) bool {
	var se *transfer.StatusError
	var pe permanentError
	switch {
	case errors.As(err, &pe):
		return false
	case errors.Is(err, transfer.ErrChecksum), errors.Is(err, transfer.ErrSize), errors.Is(err, captcha.ErrSkipped), errors.Is(err, captcha.ErrNoSolver):
		return false
	case errors.As(err, &se):
		return se.Temporary()
	case errors.Is(err, context.Canceled):
		return false
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.EISDIR), errors.Is(err, syscall.EROFS), errors.Is(err, syscall.ENAMETOOLONG):
		return false
	}
	return true
}

func (e *Engine) finish(ctx context.Context, l *Link, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.active--
	delete(e.cancels, l.ID)
	l.Speed = 0
	l.Connections = 0
	removed := e.find(l.ID) == nil
	switch {
	case err == nil:
		l.State = Finished
		l.Done = l.Size
		e.logLocked("finished: %s", l.Name)
	case e.paused[l.ID]:
		l.State = Paused
	case errors.Is(err, context.Canceled) && (ctx.Err() != nil || !e.running):
		l.State = Queued
	case errors.Is(err, plugin.ErrIPBlocked) && e.settings.AutoReconnect && e.settings.ReconnectMode != reconnect.ModeOff:
		l.State = Queued
		l.Error = err.Error() + " (reconnecting)"
		e.notBefore[l.ID] = time.Now().Add(time.Hour)
		e.maybeAutoReconnectLocked()
	case retryable(err) && e.retries[l.ID] < len(e.cfg.RetryDelays):
		delay := e.cfg.RetryDelays[e.retries[l.ID]]
		e.retries[l.ID]++
		l.State = Queued
		l.Error = fmt.Sprintf("%v (retry %d of %d)", err, e.retries[l.ID], len(e.cfg.RetryDelays))
		e.logLocked("retry: %s: %s", l.Name, l.Error)
		e.notBefore[l.ID] = time.Now().Add(delay)
		time.AfterFunc(delay, func() {
			e.mu.Lock()
			e.cond.Broadcast()
			e.mu.Unlock()
		})
	default:
		l.State = Failed
		l.Error = err.Error()
		e.logLocked("failed: %s: %s", l.Name, l.Error)
	}
	if l.State == Finished || l.State == Failed {
		delete(e.retries, l.ID)
	}
	delete(e.paused, l.ID)
	if removed {
		e.cond.Broadcast()
		return
	}
	e.emitLocked(EventState, l)
	if l.State == Finished && e.settings.AutoExtract {
		if _, ok := extract.KindOf(l.Name); ok && extract.IsFirstVolume(l.Name) && !e.volumesPending(l) && e.settings.RemoveFinished != RemoveImmediately {
			id := l.ID
			go e.extractOne(context.Background(), id, "")
		}
	}
	if l.State == Finished && l.Merge {
		go e.mergeGroup(l.ID)
	}
	if l.State == Finished && l.Encrypt != "" {
		go e.encryptAfter(l.ID)
	}
	if l.State == Finished && e.settings.RemoveFinished == RemoveImmediately && !l.Merge && l.Encrypt == "" {
		e.removeLocked(l.ID)
	}
	e.saveLocked()
	e.cond.Broadcast()
}

func (e *Engine) find(id int) *Link {
	if e.byID == nil {
		e.byID = make(map[int]*Link, len(e.links))
		for _, l := range e.links {
			e.byID[l.ID] = l
		}
	}
	return e.byID[id]
}

func (e *Engine) Pause(id int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.find(id)
	if l == nil {
		return fmt.Errorf("no link %d", id)
	}
	switch l.State {
	case Queued:
		l.State = Paused
		e.emitLocked(EventState, l)
		e.saveLocked()
	case Downloading:
		e.paused[id] = true
		if cancel := e.cancels[id]; cancel != nil {
			cancel()
		}
	}
	return nil
}

func (e *Engine) Resume(id int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.find(id)
	if l == nil {
		return fmt.Errorf("no link %d", id)
	}
	if l.State == Paused || l.State == Failed {
		l.State = Queued
		l.Error = ""
		e.running = true
		e.emitLocked(EventState, l)
		e.saveLocked()
		e.cond.Broadcast()
	}
	return nil
}

func (e *Engine) Reset(id int) error {
	e.mu.Lock()
	l := e.find(id)
	if l == nil {
		e.mu.Unlock()
		return fmt.Errorf("no link %d", id)
	}
	if cancel := e.cancels[id]; cancel != nil {
		e.paused[id] = true
		cancel()
	}
	dest := l.Dest
	l.Done = 0
	l.Error = ""
	if l.State != Grabbed {
		l.State = Paused
	}
	e.emitLocked(EventState, l)
	e.saveLocked()
	e.mu.Unlock()
	os.Remove(transfer.PartPath(dest))
	os.Remove(transfer.PartPath(dest) + ".json")
	return nil
}

func (e *Engine) removeLocked(id int) *Link {
	for i, l := range e.links {
		if l.ID != id {
			continue
		}
		if cancel := e.cancels[id]; cancel != nil {
			e.paused[id] = true
			cancel()
		} else {
			delete(e.paused, id)
		}
		delete(e.retries, id)
		delete(e.notBefore, id)
		e.links = append(e.links[:i], e.links[i+1:]...)
		e.byID = nil
		e.scrubLogLocked(l)
		e.emitLocked(EventRemoved, l)
		return l
	}
	return nil
}

func (e *Engine) scrubLogLocked(l *Link) {
	needles := []string{l.URL}
	if l.Name != "" {
		needles = append(needles, l.Name)
	}
	kept := e.logLines[:0]
	for _, line := range e.logLines {
		hit := false
		for _, n := range needles {
			if n != "" && strings.Contains(line, n) {
				hit = true
				break
			}
		}
		if !hit {
			kept = append(kept, line)
		}
	}
	e.logLines = kept
}

func (e *Engine) cleanTraces(links []*Link, withFiles bool) {
	for _, l := range links {
		if l.Dest == "" {
			continue
		}
		os.Remove(transfer.PartPath(l.Dest))
		os.Remove(transfer.PartPath(l.Dest) + ".json")
		if withFiles {
			os.Remove(l.Dest)
		}
		e.removeEmptyDirs(filepath.Dir(l.Dest))
	}
}

func (e *Engine) removeEmptyDirs(dir string) {
	e.mu.Lock()
	root := filepath.Clean(e.settings.DownloadDir)
	e.mu.Unlock()
	if root == "" || root == "." {
		return
	}
	dir = filepath.Clean(dir)
	for dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)) {
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func (e *Engine) waitIdle(ids []int) {
	for i := 0; i < 100; i++ {
		e.mu.Lock()
		busy := false
		for _, id := range ids {
			if e.cancels[id] != nil {
				busy = true
			}
		}
		e.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (e *Engine) removeAll(ids []int, withFiles bool) int {
	e.mu.Lock()
	var gone []*Link
	var active []int
	for _, id := range ids {
		if e.cancels[id] != nil {
			active = append(active, id)
		}
		if l := e.removeLocked(id); l != nil {
			gone = append(gone, l)
		}
	}
	e.saveLocked()
	e.cond.Broadcast()
	e.mu.Unlock()
	e.waitIdle(active)
	var leftovers []*Link
	for _, l := range gone {
		if withFiles || l.State != Finished {
			leftovers = append(leftovers, l)
		} else {
			e.removeEmptyDirs(filepath.Dir(l.Dest))
		}
	}
	e.cleanTraces(leftovers, withFiles)
	return len(gone)
}

func (e *Engine) Remove(ids []int) int { return e.removeAll(ids, false) }

func (e *Engine) RemoveWithFiles(ids []int) int { return e.removeAll(ids, true) }

func (e *Engine) ClearFinished() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	var ids []int
	for _, l := range e.links {
		if l.State == Finished {
			ids = append(ids, l.ID)
		}
	}
	for _, id := range ids {
		e.removeLocked(id)
	}
	e.saveLocked()
	return len(ids)
}

func (e *Engine) Move(ids []int, where string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	sel := map[int]bool{}
	for _, id := range ids {
		sel[id] = true
	}
	var chosen, rest []*Link
	for _, l := range e.links {
		if sel[l.ID] {
			chosen = append(chosen, l)
		} else {
			rest = append(rest, l)
		}
	}
	switch where {
	case "top":
		e.links = append(chosen, rest...)
	case "bottom":
		e.links = append(rest, chosen...)
	case "up":
		for i := 1; i < len(e.links); i++ {
			if sel[e.links[i].ID] && !sel[e.links[i-1].ID] {
				e.links[i], e.links[i-1] = e.links[i-1], e.links[i]
			}
		}
	case "down":
		for i := len(e.links) - 2; i >= 0; i-- {
			if sel[e.links[i].ID] && !sel[e.links[i+1].ID] {
				e.links[i], e.links[i+1] = e.links[i+1], e.links[i]
			}
		}
	}
	e.saveLocked()
	e.publishLocked(Event{Kind: EventOrder})
}

func (e *Engine) Links() []Link {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Link, len(e.links))
	for i, l := range e.links {
		out[i] = *l
	}
	return out
}

func (e *Engine) WaitIdle(ctx context.Context) error {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		if e.idle() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

func (e *Engine) Idle() bool { return e.idle() }

func (e *Engine) idle() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range e.links {
		if l.State == Queued || l.State == Downloading {
			return false
		}
	}
	return true
}

func (e *Engine) Autostart() bool {
	e.mu.Lock()
	policy, was := e.settings.Autostart, e.wasRunning
	e.mu.Unlock()
	if policy == AutostartAlways || (policy == AutostartLastSession && was) {
		e.StartAll()
		return true
	}
	return false
}

const saveDelay = 250 * time.Millisecond

type savedState struct {
	Links   []*Link `json:"links"`
	Running bool    `json:"running"`
}

type stateSnapshot struct {
	Links   []Link `json:"links"`
	Running bool   `json:"running"`
}

// saveLocked asks for the queue to be written soon. Changes that arrive within a short window share one write,
// and the snapshot is encoded outside the lock so a long queue never stalls downloads or the window.
func (e *Engine) saveLocked() {
	if e.cfg.StatePath == "" {
		return
	}
	e.saveDirty = true
	if e.saveTimer == nil {
		e.saveTimer = time.AfterFunc(saveDelay, func() { e.writeState(false) })
	}
}

func (e *Engine) writeState(create bool) {
	e.mu.Lock()
	e.saveTimer = nil
	if !e.saveDirty {
		e.mu.Unlock()
		return
	}
	e.saveDirty = false
	snap := stateSnapshot{Links: make([]Link, len(e.links)), Running: e.running}
	for i, l := range e.links {
		snap.Links[i] = *l
	}
	e.mu.Unlock()

	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	e.saveMu.Lock()
	defer e.saveMu.Unlock()
	tmp := e.cfg.StatePath + ".tmp"
	if create {
		if os.MkdirAll(filepath.Dir(e.cfg.StatePath), 0o755) != nil {
			return
		}
	}
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, e.cfg.StatePath)
	}
}

// Flush writes any pending queue change now. Call it before the program exits.
func (e *Engine) Flush() {
	if e.cfg.StatePath == "" {
		return
	}
	e.mu.Lock()
	if e.saveTimer != nil {
		e.saveTimer.Stop()
		e.saveTimer = nil
	}
	e.mu.Unlock()
	e.writeState(true)
}

func (e *Engine) Load() error {
	if e.cfg.StatePath == "" {
		return nil
	}
	b, err := os.ReadFile(e.cfg.StatePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var links []*Link
	var st savedState
	if err := json.Unmarshal(b, &st); err == nil && st.Links != nil {
		links = st.Links
		e.wasRunning = st.Running
	} else if err := json.Unmarshal(b, &links); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", e.cfg.StatePath, time.Now().Unix())
		if os.Rename(e.cfg.StatePath, backup) != nil {
			return fmt.Errorf("read queue: %w", err)
		}
		e.mu.Lock()
		e.logLocked("the saved queue was unreadable and was moved to %s", filepath.Base(backup))
		e.mu.Unlock()
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range links {
		if l.State == Downloading {
			l.State = Queued
		}
		l.Speed, l.Connections = 0, 0
		if l.ID >= e.nextID {
			e.nextID = l.ID + 1
		}
	}
	e.links = links
	e.byID = nil
	e.cond.Broadcast()
	return nil
}

type ExtractResult struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Files int    `json:"files"`
	Error string `json:"error,omitempty"`
}

func (e *Engine) volumesPending(l *Link) bool {
	base := strings.ToLower(extract.BaseName(l.Name))
	for _, o := range e.links {
		if o == l || o.Package != l.Package || o.State == Finished {
			continue
		}
		if strings.HasPrefix(strings.ToLower(o.Name), base) {
			return true
		}
	}
	return false
}

func (e *Engine) extractOne(ctx context.Context, id int, password string) ExtractResult {
	e.mu.Lock()
	l := e.find(id)
	if l == nil {
		e.mu.Unlock()
		return ExtractResult{ID: id, Error: "no such link"}
	}
	name, dest, state := l.Name, l.Dest, l.State
	passwords := []string{""}
	if password != "" {
		passwords = []string{password}
	} else if l.Password != "" {
		passwords = []string{l.Password}
	}
	for _, p := range strings.Split(e.settings.ExtractPasswords, "\n") {
		if p = strings.TrimSpace(p); p != "" {
			passwords = append(passwords, p)
		}
	}
	e.mu.Unlock()
	res := ExtractResult{ID: id, Name: name}
	if _, ok := extract.KindOf(name); !ok {
		res.Error = "not an archive"
		return res
	}
	if state != Finished {
		res.Error = "the download is not finished"
		return res
	}
	if !extract.IsFirstVolume(name) {
		res.Error = "not the first part of a multi-part archive"
		return res
	}
	out := filepath.Join(filepath.Dir(dest), extract.BaseName(name))
	var files []string
	var err error
	for _, p := range passwords {
		files, err = extract.Extract(ctx, dest, out, p)
		if !errors.Is(err, extract.ErrPassword) {
			break
		}
	}
	e.mu.Lock()
	if l := e.find(id); l != nil {
		if err != nil {
			l.Extracted = "failed: " + err.Error()
			e.logLocked("extraction failed: %s: %v", name, err)
		} else {
			l.Extracted = fmt.Sprintf("%d files", len(files))
			e.logLocked("extracted %s (%d files)", name, len(files))
		}
		e.emitLocked(EventState, l)
		e.saveLocked()
	}
	e.mu.Unlock()
	res.Files = len(files)
	if err != nil {
		res.Error = err.Error()
	}
	return res
}

func (e *Engine) Extract(ctx context.Context, ids []int, password string) []ExtractResult {
	out := make([]ExtractResult, len(ids))
	// Archives that share a folder may be parts of one set, so they stay in order within their group.
	var groups [][]int
	byDir := map[string]int{}
	e.mu.Lock()
	for i, id := range ids {
		dir := ""
		if l := e.find(id); l != nil {
			dir = filepath.Dir(l.Dest)
		}
		g, ok := byDir[dir]
		if !ok || dir == "." || dir == "" {
			g = len(groups)
			groups = append(groups, nil)
			byDir[dir] = g
		}
		groups[g] = append(groups[g], i)
	}
	e.mu.Unlock()
	forEachLimited(len(groups), extractWorkers, func(g int) {
		for _, i := range groups[g] {
			out[i] = e.extractOne(ctx, ids[i], password)
		}
	})
	return out
}

const (
	resolveWorkers = 8
	extractWorkers = 3
)

type Reconnector interface {
	Reconnect(ctx context.Context, cfg reconnect.Config) (reconnect.Result, error)
}

func (e *Engine) reconnectConfig() reconnect.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return reconnect.Config{Mode: e.settings.ReconnectMode, Command: e.settings.ReconnectCommand, DeviceURL: e.settings.ReconnectDevice, IPCheckURL: e.settings.ReconnectIPCheck}
}

func (e *Engine) SetReconnector(r Reconnector) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg.Reconnector = r
}

func (e *Engine) ReconnectNow(ctx context.Context) (reconnect.Result, error) {
	e.mu.Lock()
	if e.reconnecting {
		e.mu.Unlock()
		return reconnect.Result{}, errors.New("a reconnect is already running")
	}
	e.reconnecting = true
	e.logLocked("reconnecting")
	e.mu.Unlock()
	cfg := e.reconnectConfig()
	e.mu.Lock()
	rc := e.cfg.Reconnector
	e.mu.Unlock()
	if rc == nil {
		rc = reconnect.New()
	}
	res, err := rc.Reconnect(ctx, cfg)
	e.mu.Lock()
	e.reconnecting = false
	e.lastReconnect = time.Now()
	if err != nil {
		e.logLocked("reconnect failed: %v", err)
	} else {
		e.logLocked("reconnected: %s -> %s", res.OldIP, res.NewIP)
		for id := range e.notBefore {
			delete(e.notBefore, id)
		}
	}
	e.cond.Broadcast()
	e.mu.Unlock()
	return res, err
}

func (e *Engine) maybeAutoReconnectLocked() {
	if !e.settings.AutoReconnect || e.settings.ReconnectMode == reconnect.ModeOff || e.reconnecting || time.Since(e.lastReconnect) < e.reconnectCooldown() {
		return
	}
	go e.ReconnectNow(context.Background())
}

func (e *Engine) reconnectCooldown() time.Duration {
	if e.cfg.ReconnectCooldown > 0 {
		return e.cfg.ReconnectCooldown
	}
	return time.Minute
}

func (e *Engine) Logf(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.logLocked(format, args...)
}

func (e *Engine) Supported(rawURL string) bool { return e.cfg.Registry.FindSpecific(rawURL) }

func (e *Engine) solverChain() captcha.Solver {
	human := captcha.WithTimeout(e.cfg.Captcha, time.Duration(e.Settings().CaptchaTimeout)*time.Second)
	var list []captcha.Solver
	for _, name := range e.Settings().CaptchaServices {
		host, make := "", func(key string) captcha.Solver { return nil }
		switch name {
		case "tesseract":
			list = append(list, services.Tesseract{})
			continue
		case "2captcha":
			host, make = "2captcha.com", func(k string) captcha.Solver { return services.NewTwoCaptcha(k) }
		case "rucaptcha":
			host, make = "rucaptcha.com", func(k string) captcha.Solver { return services.NewRuCaptcha(k) }
		case "anticaptcha":
			host, make = "anti-captcha.com", func(k string) captcha.Solver { return services.NewAntiCaptcha(k) }
		case "capmonster":
			host, make = "capmonster.cloud", func(k string) captcha.Solver { return services.NewCapMonster(k) }
		default:
			continue
		}
		if e.cfg.Accounts == nil {
			continue
		}
		if _, key, ok := e.cfg.Accounts.Credentials(host); ok && key != "" {
			list = append(list, make(key))
		}
	}
	if len(list) == 0 {
		return human
	}
	return services.Chain{Solvers: list, Fallback: human, OnError: func(err error) { e.Logf("captcha service: %v", err) }}
}
