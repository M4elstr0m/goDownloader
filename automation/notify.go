package automation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	KindWebhook  = "webhook"
	KindDiscord  = "discord"
	KindTelegram = "telegram"
	KindNtfy     = "ntfy"

	maxTargets = 10
)

type Target struct {
	ID      string   `json:"id"`
	Enabled bool     `json:"enabled"`
	Kind    string   `json:"kind"`
	URL     string   `json:"url"`
	Chat    string   `json:"chat,omitempty"`
	Events  []string `json:"events"`
}

type NotifyConfig struct {
	Targets []Target `json:"targets"`
}

var Events = []string{"finish", "failed", "idle", "vpn"}

type Message struct {
	Event   string `json:"event"`
	Text    string `json:"message"`
	Name    string `json:"name,omitempty"`
	Package string `json:"package,omitempty"`
	Host    string `json:"host,omitempty"`
	Size    int64  `json:"size,omitempty"`
}

func privateHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func ValidateTarget(t Target) error {
	switch t.Kind {
	case KindWebhook, KindDiscord, KindNtfy:
		u, err := url.Parse(strings.TrimSpace(t.URL))
		if err != nil || u.Host == "" {
			return errors.New("enter the address of the target")
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && privateHost(u.Hostname())) {
			return errors.New("the address must use https (http is only allowed for this computer or your local network)")
		}
	case KindTelegram:
		if !strings.Contains(t.URL, ":") || strings.ContainsAny(t.URL, "/ ?#") {
			return errors.New("enter the bot token (like 123456:ABC...)")
		}
		if strings.TrimSpace(t.Chat) == "" {
			return errors.New("enter the chat id")
		}
	default:
		return errors.New("unknown kind")
	}
	for _, e := range t.Events {
		ok := false
		for _, k := range Events {
			ok = ok || e == k
		}
		if !ok {
			return fmt.Errorf("unknown event %q", e)
		}
	}
	return nil
}

func NewTargetID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (t Target) Wants(event string) bool {
	if !t.Enabled {
		return false
	}
	for _, e := range t.Events {
		if e == event {
			return true
		}
	}
	return false
}

// Masked hides the secret part of the address (webhook tokens, bot tokens) for display.
func (t Target) Masked() Target {
	out := t
	switch t.Kind {
	case KindTelegram:
		out.URL = "bot token hidden"
	default:
		if u, err := url.Parse(t.URL); err == nil {
			out.URL = u.Scheme + "://" + u.Host + "/..."
		} else {
			out.URL = "hidden"
		}
	}
	return out
}

func (t Target) request(ctx context.Context, m Message) (*http.Request, error) {
	var body []byte
	target := t.URL
	ctype := "application/json"
	switch t.Kind {
	case KindWebhook:
		body, _ = json.Marshal(m)
	case KindDiscord:
		body, _ = json.Marshal(map[string]string{"content": truncate(m.Text, 1900)})
	case KindTelegram:
		target = "https://api.telegram.org/bot" + t.URL + "/sendMessage"
		body, _ = json.Marshal(map[string]string{"chat_id": t.Chat, "text": truncate(m.Text, 3900)})
	case KindNtfy:
		body = []byte(m.Text)
		ctype = "text/plain"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", ctype)
	if t.Kind == KindNtfy {
		req.Header.Set("Title", "goDownloader")
	}
	return req, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func Send(ctx context.Context, c *http.Client, t Target, m Message) error {
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, err := t.request(cctx, m)
		if err != nil {
			cancel()
			return err
		}
		resp, err := c.Do(req)
		if err == nil {
			resp.Body.Close()
			cancel()
			if resp.StatusCode < 300 {
				return nil
			}
			last = fmt.Errorf("%s", resp.Status)
			if resp.StatusCode < 500 {
				return last
			}
		} else {
			cancel()
			last = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return last
}

func LoadNotify(path string) (NotifyConfig, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return NotifyConfig{}, nil
	}
	if err != nil {
		return NotifyConfig{}, err
	}
	var c NotifyConfig
	if err := json.Unmarshal(b, &c); err != nil {
		return NotifyConfig{}, err
	}
	return c, nil
}

func SaveNotify(path string, c NotifyConfig) error {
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
