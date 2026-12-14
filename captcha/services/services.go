package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"godownloader/captcha"
)

var ErrUnsupported = errors.New("this solver does not handle this kind of captcha")

type Config struct {
	Client   *http.Client
	Poll     time.Duration
	Deadline time.Duration
}

func (c Config) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c Config) poll() time.Duration {
	if c.Poll > 0 {
		return c.Poll
	}
	return 4 * time.Second
}

func (c Config) deadline() time.Duration {
	if c.Deadline > 0 {
		return c.Deadline
	}
	return 3 * time.Minute
}

func imageBase64(data string) (string, error) {
	i := strings.Index(data, "base64,")
	if i < 0 {
		return "", errors.New("the captcha image is not a data URL")
	}
	return data[i+7:], nil
}

type TwoCaptcha struct {
	Config
	Key  string
	Base string
}

func NewTwoCaptcha(key string) *TwoCaptcha {
	return &TwoCaptcha{Key: key, Base: "https://2captcha.com"}
}

func NewRuCaptcha(key string) *TwoCaptcha {
	return &TwoCaptcha{Key: key, Base: "https://rucaptcha.com"}
}

func (t *TwoCaptcha) Solve(ctx context.Context, ch captcha.Challenge) (string, error) {
	form := url.Values{"key": {t.Key}, "json": {"1"}}
	switch ch.Kind {
	case "image":
		b, err := imageBase64(ch.Image)
		if err != nil {
			return "", err
		}
		form.Set("method", "base64")
		form.Set("body", b)
	case "recaptcha2":
		form.Set("method", "userrecaptcha")
		form.Set("googlekey", ch.SiteKey)
		form.Set("pageurl", ch.Page)
	case "hcaptcha":
		form.Set("method", "hcaptcha")
		form.Set("sitekey", ch.SiteKey)
		form.Set("pageurl", ch.Page)
	default:
		return "", ErrUnsupported
	}
	var sub struct {
		Status  int    `json:"status"`
		Request string `json:"request"`
	}
	if err := postForm(ctx, t.client(), t.Base+"/in.php", form, &sub); err != nil {
		return "", err
	}
	if sub.Status != 1 {
		return "", fmt.Errorf("2captcha: %s", sub.Request)
	}
	end := time.Now().Add(t.deadline())
	for time.Now().Before(end) {
		if err := sleep(ctx, t.poll()); err != nil {
			return "", err
		}
		var res struct {
			Status  int    `json:"status"`
			Request string `json:"request"`
		}
		q := url.Values{"key": {t.Key}, "action": {"get"}, "id": {sub.Request}, "json": {"1"}}
		if err := getJSON(ctx, t.client(), t.Base+"/res.php?"+q.Encode(), &res); err != nil {
			return "", err
		}
		if res.Status == 1 {
			return res.Request, nil
		}
		if res.Request != "CAPCHA_NOT_READY" {
			return "", fmt.Errorf("2captcha: %s", res.Request)
		}
	}
	return "", errors.New("2captcha: timed out")
}

type AntiCaptcha struct {
	Config
	Key  string
	Base string
	Name string
}

func NewAntiCaptcha(key string) *AntiCaptcha {
	return &AntiCaptcha{Key: key, Base: "https://api.anti-captcha.com", Name: "anti-captcha"}
}

func NewCapMonster(key string) *AntiCaptcha {
	return &AntiCaptcha{Key: key, Base: "https://api.capmonster.cloud", Name: "capmonster"}
}

func (a *AntiCaptcha) Solve(ctx context.Context, ch captcha.Challenge) (string, error) {
	task := map[string]any{}
	switch ch.Kind {
	case "image":
		b, err := imageBase64(ch.Image)
		if err != nil {
			return "", err
		}
		task = map[string]any{"type": "ImageToTextTask", "body": b}
	case "recaptcha2":
		task = map[string]any{"type": "RecaptchaV2TaskProxyless", "websiteURL": ch.Page, "websiteKey": ch.SiteKey}
	case "hcaptcha":
		task = map[string]any{"type": "HCaptchaTaskProxyless", "websiteURL": ch.Page, "websiteKey": ch.SiteKey}
	default:
		return "", ErrUnsupported
	}
	var created struct {
		ErrorID   int    `json:"errorId"`
		ErrorCode string `json:"errorCode"`
		ErrorDesc string `json:"errorDescription"`
		TaskID    int64  `json:"taskId"`
	}
	if err := postJSON(ctx, a.client(), a.Base+"/createTask", map[string]any{"clientKey": a.Key, "task": task}, &created); err != nil {
		return "", err
	}
	if created.ErrorID != 0 {
		return "", fmt.Errorf("%s: %s %s", a.Name, created.ErrorCode, created.ErrorDesc)
	}
	end := time.Now().Add(a.deadline())
	for time.Now().Before(end) {
		if err := sleep(ctx, a.poll()); err != nil {
			return "", err
		}
		var res struct {
			ErrorID   int    `json:"errorId"`
			ErrorCode string `json:"errorCode"`
			Status    string `json:"status"`
			Solution  struct {
				Text  string `json:"text"`
				Token string `json:"gRecaptchaResponse"`
			} `json:"solution"`
		}
		if err := postJSON(ctx, a.client(), a.Base+"/getTaskResult", map[string]any{"clientKey": a.Key, "taskId": created.TaskID}, &res); err != nil {
			return "", err
		}
		if res.ErrorID != 0 {
			return "", fmt.Errorf("%s: %s", a.Name, res.ErrorCode)
		}
		if res.Status == "ready" {
			if res.Solution.Text != "" {
				return res.Solution.Text, nil
			}
			return res.Solution.Token, nil
		}
	}
	return "", fmt.Errorf("%s: timed out", a.Name)
}

type Tesseract struct {
	Binary string
}

func (t Tesseract) Solve(ctx context.Context, ch captcha.Challenge) (string, error) {
	if ch.Kind != "image" {
		return "", ErrUnsupported
	}
	b, err := imageBase64(ch.Image)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(b)
	if err != nil {
		return "", err
	}
	bin := t.Binary
	if bin == "" {
		bin = "tesseract"
	}
	cmd := exec.CommandContext(ctx, bin, "stdin", "stdout", "--psm", "7", "-c", "tessedit_char_whitelist=abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("tesseract: %w", err)
	}
	text := strings.Join(strings.Fields(string(out)), "")
	if len(text) < 3 {
		return "", errors.New("tesseract could not read the captcha")
	}
	return text, nil
}

type Chain struct {
	Solvers  []captcha.Solver
	Fallback captcha.Solver
	OnError  func(error)
}

func (c Chain) Solve(ctx context.Context, ch captcha.Challenge) (string, error) {
	for _, s := range c.Solvers {
		ans, err := s.Solve(ctx, ch)
		if err == nil && ans != "" {
			return ans, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil && !errors.Is(err, ErrUnsupported) && c.OnError != nil {
			c.OnError(err)
		}
	}
	if c.Fallback == nil {
		return "", captcha.ErrNoSolver
	}
	return c.Fallback.Solve(ctx, ch)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func do(client *http.Client, req *http.Request, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("unexpected answer (http %d)", resp.StatusCode)
	}
	return nil
}

func postForm(ctx context.Context, c *http.Client, target string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return do(c, req, out)
}

func getJSON(ctx context.Context, c *http.Client, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	return do(c, req, out)
}

func postJSON(ctx context.Context, c *http.Client, target string, body any, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return do(c, req, out)
}
