package netsearch

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/sources"
)

type magnetSearch struct {
	id, name, home, query string
	spacing               time.Duration
}

func (m magnetSearch) ID() string   { return m.id }
func (m magnetSearch) Home() string { return m.home }
func (m magnetSearch) Name() string { return m.name }

func (m magnetSearch) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	base, err := url.Parse(m.home)
	if err != nil {
		return nil, err
	}
	check := crawler.RobotsGate(c.Pool, c.Fetch)
	get := func(raw string) (*goquery.Document, *url.URL, error) {
		u, err := c.Fetch.ValidateURL(raw, []string{base.Hostname()})
		if err != nil {
			return nil, nil, err
		}
		iv, err := check(ctx, u, max(m.spacing, c.Interval))
		if err != nil {
			return nil, nil, err
		}
		if !c.claim() {
			return nil, nil, errors.New("budget_exhausted")
		}
		resp, err := c.Fetch.Do(ctx, raw, fetch.Options{Header: c.headers(nil), RequestInterval: iv, Referer: m.home, AllowedHosts: []string{base.Hostname()}, Timeout: 15 * time.Second, MaxWait: 10 * time.Second, MaxBytes: 4 << 20})
		if err != nil {
			return nil, nil, err
		}
		return parseDoc(resp)
	}
	doc, final, err := get(m.home + m.query + url.QueryEscape(kw))
	if err != nil {
		return nil, err
	}
	if final == nil || final.Path == "/" && m.id != "hashrows" || strings.Contains(strings.ToLower(final.Path), "captcha") || doc.Find("form[action*='captcha'], .g-recaptcha").Length() > 0 {
		return nil, &fetch.Error{Kind: fetch.KindRestricted, Err: errors.New("search redirected to home or challenge")}
	}
	var items []sources.ListItem
	switch m.id {
	case "hashrows":
		items = sources.HashrowsList(doc, final.String())
	case "hashdetail":
		items = sources.HashdetailList(doc, final.String())
	case "hashcards":
		items = lemonList(doc, final)
	}
	if len(items) == 0 {
		body := strings.ToLower(doc.Find("body").Text())
		for _, empty := range []string{"没有找到", "暂无结果", "未找到", "没有搜索到", "no results", "no torrents", "no matches", "no records", "没有相关"} {
			if strings.Contains(body, empty) {
				return nil, nil
			}
		}
		return nil, errors.New("structure_changed: no recognizable search rows")
	}
	var hits []Hit
	details := 0
	var firstErr error
	for _, it := range items {
		if ctx.Err() != nil || len(hits) >= 40 {
			break
		}
		h := Hit{Key: it.Key, Title: it.Title, PageURL: it.URL, Category: it.Category, Meta: it.Meta}
		if it.PublishedAt != nil {
			h.Published = *it.PublishedAt
		}
		links := it.InlineLinks
		if len(links) == 0 {
			if details >= 4 {
				break
			}
			details++
			detail, _, err := get(it.URL)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if k := fetch.KindOf(err); k == fetch.KindRestricted || k == fetch.KindRateLimited || k == fetch.KindThrottled {
					break
				}
				continue
			}
			if m.id == "hashdetail" {
				d := sources.HashdetailDetail(detail, it.URL)
				links, h.Meta, h.Category = d.Links, d.Meta, d.Category
				if d.PublishedAt != nil {
					h.Published = *d.PublishedAt
				}
			} else {
				links = linkid.ExtractHTML(detail.Find("body"))
			}
		}
		for _, f := range links {
			if f.Link.Provider == linkid.Direct {
				continue
			}
			h.Links = append(h.Links, ingest.CandidateLink{URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: "search_" + f.Evidence})
			if f.Link.Provider == linkid.Magnet {
				break
			}
		}
		if len(h.Links) > 0 {
			hits = append(hits, h)
		}
	}
	if len(hits) == 0 && firstErr == nil && details > 0 {
		firstErr = errors.New("no_links_in_details")
	}
	return hits, firstErr
}

// Hashcards currently sometimes returns a challenge. Only parse ordinary public
// result rows and same-origin detail links, never challenge or redirect URLs.
func lemonList(doc *goquery.Document, base *url.URL) []sources.ListItem {
	var out []sources.ListItem
	seen := map[string]bool{}
	const rowSelector = "li, tr, article, .result, .search-item, .panel, .list-group-item"
	doc.Find("a[href], [data-magnet], [data-clipboard-text], [data-url], input[value]").Each(func(_ int, a *goquery.Selection) {
		href := a.AttrOr("href", "")
		for _, attr := range []string{"href", "data-magnet", "data-clipboard-text", "data-url", "value"} {
			raw := a.AttrOr(attr, "")
			if raw == "" {
				continue
			}
			l, err := linkid.Parse(raw)
			if err != nil || l.Provider == linkid.Direct {
				continue
			}
			row := a.Closest(rowSelector)
			if row.Length() == 0 {
				row = a.Parent()
			}
			title := squash(row.Find("h2,h3,h4,.title").First().Text())
			if title == "" && l.Magnet != nil {
				title = l.Magnet.DisplayName
			}
			key := l.Provider + "|" + l.Identity
			if seen[key] || title == "" {
				return
			}
			for _, f := range linkid.ExtractHTML(row) {
				if f.Link.Provider == l.Provider && f.Link.Identity == l.Identity {
					seen[key] = true
					out = append(out, sources.ListItem{Title: title, Key: key, URL: base.String(), InlineLinks: []linkid.Found{f}})
					return
				}
			}
		}
		if href == "" {
			return
		}
		u, err := base.Parse(href)
		if err != nil || u.Host != base.Host || u.Scheme != base.Scheme || u.User != nil {
			return
		}
		for _, prefix := range []string{"/detail/", "/magnet/", "/hash/", "/resource/", "/torrent/", "/info/", "/file/"} {
			if strings.HasPrefix(u.Path, prefix) && len(u.Path) > len(prefix) && !seen[u.String()] {
				title := squash(a.Text())
				if title == "" {
					return
				}
				seen[u.String()] = true
				out = append(out, sources.ListItem{Title: title, Key: u.String(), URL: u.String()})
				return
			}
		}
	})
	return out
}
