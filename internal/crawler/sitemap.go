package crawler

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
)

// Sitemaps (sitemaps.org protocol) list a site's pages, usually every detail page. Reading
// them lets the crawler reach a resource site's whole catalogue instead of only what its
// navigation links to within the depth budget.

type sitemapDoc struct {
	XMLName  xml.Name
	URLs     []sitemapLoc `xml:"url"`
	Sitemaps []sitemapLoc `xml:"sitemap"`
}

type sitemapLoc struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod"`
}

// ParseSitemap returns page URLs and child sitemap URLs from a sitemap or sitemap index
// (gzip accepted). Plain-text sitemaps (one URL per line) are supported too.
func ParseSitemap(body []byte) (pages, children []string) {
	if len(body) > 2 && body[0] == 0x1f && body[1] == 0x8b {
		if zr, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			if b, err := io.ReadAll(io.LimitReader(zr, 50<<20)); err == nil {
				body = b
			}
		}
	}
	trim := bytes.TrimSpace(body)
	if len(trim) > 0 && trim[0] != '<' {
		for _, l := range strings.Split(string(trim), "\n") {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
				pages = append(pages, l)
			}
		}
		return pages, nil
	}
	var d sitemapDoc
	dec := xml.NewDecoder(bytes.NewReader(trim))
	dec.Strict = false
	if err := dec.Decode(&d); err != nil {
		return nil, nil
	}
	for _, u := range d.URLs {
		if l := strings.TrimSpace(u.Loc); l != "" {
			pages = append(pages, l)
		}
	}
	for _, s := range d.Sitemaps {
		if l := strings.TrimSpace(s.Loc); l != "" {
			children = append(children, l)
		}
	}
	return pages, children
}

// sitemapPages reads up to maxFiles sitemap files of a host (robots.txt "Sitemap:" lines,
// else /sitemap.xml) and returns at most limit same-site page URLs allowed by robots.txt.
// Child sitemaps listed later in an index are usually the newest, so they are read first.
func (c *Crawler) sitemapPages(ctx context.Context, home *url.URL, rb *Robots, interval time.Duration, limit int) []string {
	queue := append([]string(nil), rb.Sitemaps...)
	if len(queue) == 0 {
		queue = []string{home.Scheme + "://" + home.Host + "/sitemap.xml"}
	}
	hostKey := HostKey(home)
	seen := map[string]bool{}
	var out []string
	files := 0
	for len(queue) > 0 && files < 6 && len(out) < limit && ctx.Err() == nil {
		sm := queue[0]
		queue = queue[1:]
		su, err := url.Parse(sm)
		if err != nil || seen[sm] || !strings.EqualFold(su.Host, home.Host) || !rb.Allowed(su.RequestURI()) {
			continue
		}
		seen[sm] = true
		files++
		resp, err := c.Fetch.Do(ctx, sm, fetch.Options{AllowedHosts: []string{home.Hostname()}, Timeout: 20 * time.Second, RequestInterval: interval, MaxWait: 10 * time.Second, MaxBytes: 20 << 20})
		if err != nil || resp.Status != 200 {
			continue
		}
		pages, children := ParseSitemap(resp.Body)
		for i := len(children) - 1; i >= 0; i-- {
			queue = append(queue, children[i])
		}
		for i := len(pages) - 1; i >= 0 && len(out) < limit; i-- { // newest entries are usually last
			n := Normalize(nil, pages[i])
			pu, err := url.Parse(n)
			if n == "" || err != nil || seen[n] || HostKey(pu) != hostKey || !c.crawlable(pu) || !rb.Allowed(pu.RequestURI()) {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

var (
	reRSSLink  = regexp.MustCompile(`(?is)<item\b.*?<link>\s*(?:<!\[CDATA\[)?\s*(https?://[^<\s\]]+)`)
	reAtomLink = regexp.MustCompile(`(?is)<entry\b.*?<link\b[^>]*href=["'](https?://[^"']+)["']`)
)

// ParseFeed returns the post URLs of an RSS or Atom feed, in feed order (newest first).
func ParseFeed(body []byte) []string {
	var out []string
	for _, m := range reRSSLink.FindAllSubmatch(body, 500) {
		out = append(out, string(m[1]))
	}
	if len(out) == 0 {
		for _, m := range reAtomLink.FindAllSubmatch(body, 500) {
			out = append(out, string(m[1]))
		}
	}
	return out
}

// feedPages reads a site's announced feeds and returns their same-site post URLs.
func (c *Crawler) feedPages(ctx context.Context, home *url.URL, feeds []string, rb *Robots, interval time.Duration, limit int) []string {
	hostKey := HostKey(home)
	seen := map[string]bool{}
	var out []string
	for i, f := range feeds {
		if i >= 2 || len(out) >= limit || ctx.Err() != nil {
			break
		}
		u, err := url.Parse(f)
		if err != nil || u.Host != home.Host || !rb.Allowed(u.RequestURI()) {
			continue
		}
		resp, err := c.Fetch.Do(ctx, f, fetch.Options{AllowedHosts: []string{home.Hostname()}, Timeout: 15 * time.Second, RequestInterval: interval, MaxWait: 10 * time.Second, MaxBytes: 5 << 20})
		if err != nil || resp.Status != 200 {
			continue
		}
		for _, p := range ParseFeed(resp.Body) {
			n := Normalize(nil, p)
			pu, err := url.Parse(n)
			if n == "" || err != nil || seen[n] || HostKey(pu) != hostKey || !c.crawlable(pu) || !rb.Allowed(pu.RequestURI()) {
				continue
			}
			seen[n] = true
			out = append(out, n)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// Feed endpoints intentionally end in .xml or /feed/ and cannot go through
// Normalize, which filters those paths from the HTML frontier.
func feedURL(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || len(href) > 1000 {
		return ""
	}
	u, err := base.Parse(href)
	if err != nil || u.User != nil || u.Host != base.Host || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.Fragment = ""
	return u.String()
}
