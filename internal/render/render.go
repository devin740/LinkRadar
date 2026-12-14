// Package render loads pages that only show their content after running JavaScript, in a
// headless Chrome reached over the DevTools protocol (LR_BROWSER_URL, the "browser" service in
// compose). The browser identifies itself normally and only executes what the page itself
// runs: no fingerprint spoofing, no challenge solving. It sits on its own network segment
// without access to the database or the web service.
//
// Callers validate the URL (SSRF rules) and robots.txt before rendering, exactly as for a
// plain fetch, and use rendering only when the static HTML looks like an empty JS shell.
package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

type Renderer struct {
	URL   string // DevTools endpoint, e.g. http://browser:9222
	slots chan struct{}
	once  sync.Once
}

// New returns nil when url is empty (rendering disabled).
func New(url string, concurrency int) *Renderer {
	if strings.TrimSpace(url) == "" {
		return nil
	}
	if concurrency <= 0 {
		concurrency = 2
	}
	return &Renderer{URL: strings.TrimRight(url, "/"), slots: make(chan struct{}, concurrency)}
}

// Render returns the DOM after the page settled, and the final URL.
func (r *Renderer) Render(ctx context.Context, pageURL string, timeout time.Duration) (string, string, error) {
	if r == nil {
		return "", "", errors.New("rendering disabled")
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	endpoint, err := r.endpoint(ctx)
	if err != nil {
		return "", "", err
	}
	actx, cancelA := chromedp.NewRemoteAllocator(ctx, endpoint)
	defer cancelA()
	tctx, cancelT := chromedp.NewContext(actx)
	defer cancelT()
	tctx, cancel := context.WithTimeout(tctx, timeout)
	defer cancel()
	var html, final string
	err = chromedp.Run(tctx,
		chromedp.Navigate(pageURL),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.Sleep(1500*time.Millisecond), // let client-side rendering and XHR settle
		chromedp.Location(&final),
		chromedp.OuterHTML("html", &html, chromedp.ByQuery),
	)
	if err != nil {
		return "", "", fmt.Errorf("render: %w", err)
	}
	return html, final, nil
}

// endpoint resolves the host name to an IP: Chrome refuses DevTools requests whose Host
// header is a name other than localhost.
func (r *Renderer) endpoint(ctx context.Context) (string, error) {
	u, err := url.Parse(r.URL)
	if err != nil {
		return "", err
	}
	h := u.Hostname()
	if net.ParseIP(h) == nil && h != "localhost" {
		ips, err := net.DefaultResolver.LookupHost(ctx, h)
		if err != nil || len(ips) == 0 {
			return "", fmt.Errorf("resolve %s: %v", h, err)
		}
		u.Host = net.JoinHostPort(ips[0], u.Port())
	}
	return u.String(), nil
}

// Healthy reports whether the DevTools endpoint answers.
func (r *Renderer) Healthy(ctx context.Context) error {
	if r == nil {
		return errors.New("rendering disabled")
	}
	ep, err := r.endpoint(ctx)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(ep, "/")+"/json/version", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// LooksLikeShell reports whether static HTML is probably an empty client-rendered shell
// (little visible text, scripts present, an empty app root), so rendering is worth it.
func LooksLikeShell(body []byte) bool {
	low := bytes.ToLower(body)
	if bytes.Count(low, []byte("<script")) == 0 {
		return false
	}
	text := visibleTextLen(low)
	if text > 400 {
		return false
	}
	for _, m := range []string{`id="app"></div>`, `id="root"></div>`, `id="__nuxt"`, `id="app"`, `id="root"`, "window.__initial_state__", "noscript>you need to enable javascript", "请开启javascript", "请启用javascript"} {
		if bytes.Contains(low, []byte(m)) {
			return true
		}
	}
	return text < 120
}

// visibleTextLen approximates the length of text outside tags, scripts and styles.
func visibleTextLen(low []byte) int {
	n := 0
	inTag, skip := false, false
	for i := 0; i < len(low); i++ {
		c := low[i]
		switch {
		case c == '<':
			inTag = true
			if bytes.HasPrefix(low[i:], []byte("<script")) || bytes.HasPrefix(low[i:], []byte("<style")) {
				skip = true
			} else if bytes.HasPrefix(low[i:], []byte("</script")) || bytes.HasPrefix(low[i:], []byte("</style")) {
				skip = false
			}
		case c == '>':
			inTag = false
		case !inTag && !skip && c > ' ':
			n++
		}
	}
	return n
}
