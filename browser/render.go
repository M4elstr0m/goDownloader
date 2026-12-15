package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// ErrNoBrowser is returned when no Chromium binary can be found on PATH.
var ErrNoBrowser = errors.New("no chromium browser found (install chromium or google-chrome)")

var chromiumNames = []string{
	"chromium", "chromium-browser",
	"google-chrome", "google-chrome-stable", "google-chrome-beta",
}

func findChromium() (string, bool) {
	for _, n := range chromiumNames {
		if p, err := exec.LookPath(n); err == nil {
			return p, true
		}
	}
	return "", false
}

// RenderResult is the output of a chromedp page fetch.
type RenderResult struct {
	HTML     string
	Cookies  []*http.Cookie
	FinalURL string
}

// RenderPage opens rawURL in a headless Chromium, waits up to timeout for the
// page (and any Cloudflare/JS challenge) to settle, then returns the rendered
// HTML and any cookies set during the visit.
//
// Returns ErrNoBrowser when no Chromium binary is on PATH.
func RenderPage(ctx context.Context, rawURL string, timeout time.Duration) (*RenderResult, error) {
	bin, ok := findChromium()
	if !ok {
		return nil, ErrNoBrowser
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(bin),
		chromedp.Flag("headless", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-blink-features", "AutomationControlled"),
		chromedp.UserAgent(ChromeUA),
	)

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelAlloc()

	tabCtx, cancelTab := chromedp.NewContext(allocCtx)
	defer cancelTab()

	tCtx, cancelTimeout := context.WithTimeout(tabCtx, timeout)
	defer cancelTimeout()

	// Navigate to the page.
	if err := chromedp.Do(tCtx, chromedp.Navigate(rawURL)); err != nil {
		return nil, fmt.Errorf("chromedp navigate: %w", err)
	}

	// Poll document.readyState, then add extra time for JS challenges.
	waitForPageReady(tCtx)

	// Retrieve the fully rendered HTML.
	html, err := chromedp.Run(tCtx, chromedp.OuterHTML("html"))
	if err != nil {
		return nil, fmt.Errorf("chromedp html: %w", err)
	}

	finalURL, err := chromedp.Run(tCtx, chromedp.Location())
	if err != nil {
		finalURL = rawURL
	}

	// Collect all cookies (including HttpOnly ones like cf_clearance).
	cookies, _ := harvestCookies(tCtx)

	return &RenderResult{
		HTML:     html,
		Cookies:  cookies,
		FinalURL: finalURL,
	}, nil
}

func waitForPageReady(ctx context.Context) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		state, err := chromedp.Run(ctx, chromedp.Evaluate[string]("document.readyState"))
		if err != nil || state == "complete" {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
	// Extra wait for client-side challenges (Cloudflare, hCaptcha, etc.).
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
}

func harvestCookies(ctx context.Context) ([]*http.Cookie, error) {
	res, err := chromedp.Call(ctx, network.GetCookies, network.GetCookiesParams{})
	if err != nil {
		return nil, err
	}
	out := make([]*http.Cookie, 0, len(res.Cookies))
	for _, c := range res.Cookies {
		if c.Name == "" {
			continue
		}
		out = append(out, &http.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			HttpOnly: c.HTTPOnly,
			Secure:   c.Secure,
		})
	}
	return out, nil
}
