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
	"time"
	"unicode"

	"golang.org/x/net/html"

	"github.com/chromedp/chromedp"
)

type Renderer struct {
	URL   string // DevTools endpoint, e.g. http://browser:9222
	slots chan struct{}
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

// ErrBusy lets a crawler release its lease and continue with a static page.
var ErrBusy = errors.New("browser slots busy")

// Render returns the settled DOM and final URL, or ErrBusy if all slots are in use.
func (r *Renderer) Render(ctx context.Context, pageURL string, timeout time.Duration) (string, string, error) {
	if r == nil {
		return "", "", errors.New("rendering disabled")
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return "", "", ctx.Err()
	default:
		return "", "", ErrBusy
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
	// The remote allocator opens a dedicated DevTools connection per job.
	// Dispose its isolated browser context on disconnect, even if a timeout
	// interrupts target.CloseTarget. This also reclaims popup tabs and workers.
	tctx, cancelT := chromedp.NewContext(actx, chromedp.WithNewBrowserContext())
	defer cancelT()
	tctx, cancel := context.WithTimeout(tctx, timeout)
	defer cancel()
	var html, final string
	err = chromedp.Run(tctx,
		chromedp.Navigate(pageURL),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.ActionFunc(settle),
		chromedp.Location(&final),
		chromedp.Evaluate(`(() => {const s=document.documentElement.outerHTML; return s.length<=3145728 ? s : ""})()`, &html),
	)
	if err != nil {
		return "", "", fmt.Errorf("render: %w", err)
	}
	if len(html) == 0 || len(html) > 3<<20 {
		return "", "", errors.New("empty or oversized rendered page")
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

// Poll actual content, not network-idle (long polling is common). Limit lazy
// loading to two scrolls and one six-second window, even on infinite feeds.
func settle(ctx context.Context) error {
	type state struct {
		Text, Links, Height int
		More, Busy          bool
	}
	var prev state
	start := time.Now()
	changed := start
	scrolls := 0
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		var current state
		if err := chromedp.Evaluate(`(() => {
			const d=document, b=d.body, h=d.documentElement.scrollHeight;
			return {Text:b ? b.innerText.trim().length : 0,
			 Links:d.querySelectorAll('a[href],[data-url],[data-href],[data-magnet],[data-download-url],[data-clipboard-text],[data-file-url],[data-share-url]').length,
			 Height:h,More:h>innerHeight+scrollY+10,Busy:!!d.querySelector('[aria-busy="true"],[role=progressbar]')};
		})()`, &current).Do(ctx); err != nil {
			return err
		}
		if current != prev {
			changed = time.Now()
			prev = current
		}
		if time.Since(start) >= 6*time.Second {
			return nil
		}
		if !current.Busy && time.Since(changed) >= 750*time.Millisecond && (current.Text >= 120 || current.Links > 0 || current.More && scrolls < 2) {
			if current.More && scrolls < 2 {
				if err := chromedp.Evaluate(`window.scrollTo(0,document.documentElement.scrollHeight)`, nil).Do(ctx); err != nil {
					return err
				}
				scrolls++
				changed = time.Now()
			} else if time.Since(start) >= 1500*time.Millisecond {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// LooksLikeShell counts visible characters, not bytes of script bundles,
// styles, disabled-JS fallback text or hidden templates.
func LooksLikeShell(body []byte) bool {
	if !bytes.Contains(bytes.ToLower(body), []byte("<script")) {
		return false
	}
	z := html.NewTokenizer(bytes.NewReader(body))
	hidden := ""
	script, root := false, false
	n, links := 0, 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return script && links < 6 && (n < 120 || root && n <= 400)
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, attrs := z.TagName()
			if hidden != "" {
				continue
			}
			switch string(tag) {
			case "script":
				script = true
				hidden = "script"
			case "style", "template", "noscript", "title", "svg":
				hidden = string(tag)
			default:
				for attrs {
					k, v, more := z.TagAttr()
					attrs = more
					if string(k) == "id" {
						switch strings.ToLower(string(v)) {
						case "root", "app", "__nuxt", "__next", "svelte", "app-root":
							root = true
						}
					}
					if string(tag) == "a" && string(k) == "href" && len(v) > 1 {
						links++
					}
				}
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			if string(tag) == hidden {
				hidden = ""
			}
		case html.TextToken:
			if hidden != "" {
				continue
			}
			for _, r := range string(z.Text()) {
				if !unicode.IsSpace(r) {
					n++
				}
				if n > 400 {
					return false
				}
			}
		}
	}
}
