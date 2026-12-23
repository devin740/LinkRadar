package crawler

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/sources"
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
			defer zr.Close()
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
		su, err := home.Parse(sm)
		if err != nil || su.User != nil || su.Scheme != home.Scheme || !strings.EqualFold(su.Host, home.Host) || !rb.Allowed(su.RequestURI()) {
			continue
		}
		su.Fragment = ""
		sm = su.String()
		if seen[sm] {
			continue
		}
		seen[sm] = true
		files++
		resp, err := c.Fetch.Do(ctx, sm, fetch.Options{AllowedHosts: []string{home.Hostname()}, Timeout: 20 * time.Second, RequestInterval: interval, MaxWait: 10 * time.Second, MaxBytes: 20 << 20})
		if err != nil || resp.Status != 200 {
			continue
		}
		final, err := su.Parse(resp.FinalURL)
		if err != nil || !strings.EqualFold(final.Host, home.Host) || final.Scheme != home.Scheme || !rb.Allowed(final.RequestURI()) {
			continue
		}
		pages, children := ParseSitemap(resp.Body)
		if strings.HasPrefix(su.Path, "/sitemap_audiobook_") || strings.HasPrefix(su.Path, "/sitemap_ebook_") || len(children) > 0 && strings.Contains(children[0], "/sitemap_audiobook_") {
			turn := bookSitemapTurn()
			children = bookSitemapOrder(children, turn)
			// A bounded window moves through each shard, even if the
			// previously fetched end of the file is still unchanged.
			if len(pages) > 0 {
				at := int(turn * 503 % int64(len(pages)))
				pages = append(pages[at:], pages[:at]...)
			}
		}
		for i := len(children) - 1; i >= 0; i-- {
			if child, err := final.Parse(children[i]); err == nil {
				queue = append(queue, child.String())
			}
		}
		for i := len(pages) - 1; i >= 0 && len(out) < limit; i-- { // newest entries are usually last
			n := Normalize(final, pages[i])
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

// ParseFeed returns article URLs in feed order. Links may be relative.
func ParseFeed(body []byte) []string {
	links, _ := sources.FeedPostLinks(body)
	return links
}

func advertisesFeed(el *goquery.Selection, u *url.URL) bool {
	label := strings.ToLower(el.AttrOr("title", "") + " " + el.Text())
	p := strings.ToLower(u.Path)
	if strings.Contains(p, "/comments/") || strings.Contains(label, "comments") || strings.Contains(label, "评论") {
		return false
	}
	typ, _, _ := strings.Cut(strings.ToLower(el.AttrOr("type", "")), ";")
	switch strings.TrimSpace(typ) {
	case "application/rss+xml", "application/atom+xml", "application/rdf+xml":
		return true
	}
	switch path.Base(p) {
	case "rss", "rss.xml", "atom", "atom.xml", "feed", "feed.xml", "index.xml":
		return el.Is("a") && (strings.Contains(label, "rss") || strings.Contains(label, "atom") || strings.Contains(label, "订阅"))
	}
	return false
}

// Prefer explicit feed metadata over footer links. Limit requests to two
// distinct endpoints on the same origin, subject to the site's robots rules.
func announcedFeeds(base *url.URL, doc *goquery.Document, rb *Robots) []string {
	var feeds []string
	for _, selector := range []string{"link[rel][href]", "a[href]"} {
		doc.Find(selector).EachWithBreak(func(_ int, el *goquery.Selection) bool {
			rel := strings.ToLower(el.AttrOr("rel", ""))
			if strings.Contains(rel, "nofollow") || el.Is("link") && !strings.Contains(rel, "alternate") {
				return true
			}
			raw := feedURL(base, el.AttrOr("href", ""))
			if raw == "" || len(feeds) > 0 && raw == feeds[0] {
				return true
			}
			u, err := url.Parse(raw)
			if err == nil && u.Scheme == base.Scheme && advertisesFeed(el, u) && rb.Allowed(u.RequestURI()) {
				feeds = append(feeds, raw)
			}
			return len(feeds) < 2
		})
		if len(feeds) == 2 {
			break
		}
	}
	return feeds
}

// feedPages returns same-site articles and the first feed that actually contained entries.
func (c *Crawler) feedPages(ctx context.Context, home *url.URL, feeds []string, rb *Robots, interval time.Duration, limit int) ([]string, string, bool) {
	var attached bool
	var verified string
	hostKey := HostKey(home)
	seen := map[string]bool{}
	var out []string
	for i, f := range feeds {
		if i >= 2 || len(out) >= limit || ctx.Err() != nil {
			break
		}
		u, err := url.Parse(f)
		if err != nil || u.Host != home.Host || u.Scheme != home.Scheme || u.User != nil || !rb.Allowed(u.RequestURI()) {
			continue
		}
		resp, err := c.Fetch.Do(ctx, f, fetch.Options{AllowedHosts: []string{home.Hostname()}, Timeout: 15 * time.Second, RequestInterval: interval, MaxWait: 10 * time.Second, MaxBytes: 5 << 20})
		if err != nil || resp.Status != 200 {
			continue
		}
		final, err := u.Parse(resp.FinalURL)
		if err != nil || final.Host != home.Host || final.Scheme != home.Scheme || !rb.Allowed(final.RequestURI()) {
			continue
		}
		posts, valid, download := sources.InspectFeed(resp.Body)
		if valid && (verified == "" || download && !attached) {
			verified, attached = f, download
		}
		for _, p := range posts {
			n := Normalize(final, p)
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
	return out, verified, attached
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
