package netsearch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
)

// UserSource is declarative. Imported settings cannot supply headers, code, or selectors.
type UserSource struct {
	Profile string `json:"profile"`
	URL     string `json:"url"`
	API     string `json:"api,omitempty"`
}

func publicEndpoint(raw string) bool {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\t\r\n ") {
		return false
	}
	u, e := (&fetch.Fetcher{}).ValidateURL(raw, nil)
	return e == nil && u.Fragment == "" && !strings.ContainsAny(u.Host, "{}")
}

func ParseSource(line string) (UserSource, error) {
	var cfg UserSource
	fields := strings.Fields(strings.TrimSpace(line))
	switch len(fields) {
	case 1:
		cfg = UserSource{Profile: "html", URL: fields[0]}
		if !strings.Contains(cfg.URL, "://") {
			cfg.URL = "https://" + cfg.URL
		}
		if !strings.Contains(cfg.URL, "{q}") {
			sep := "?"
			if strings.Contains(cfg.URL, "?") {
				sep = "&"
			}
			cfg.URL += sep + "s={q}"
		}
	case 2, 3:
		cfg.Profile, cfg.URL = fields[0], fields[1]
		if len(fields) == 3 {
			cfg.API = fields[2]
		}
		if cfg.URL == "-" {
			cfg.URL = ""
		}
	default:
		return cfg, errors.New("请填写搜索网址或导入配置")
	}
	if cfg.Engine() == nil {
		return cfg, errors.New("请使用公开 HTTP(S) 网址或有效的搜索配置")
	}
	return cfg, nil
}

func (cfg UserSource) Engine() Engine {
	if cfg.Profile == "pansou" {
		u, err := url.Parse(cfg.URL)
		if err != nil || !publicEndpoint(cfg.URL) || u.Scheme != "https" || u.User != nil || u.EscapedPath() != "/api/search" || u.RawQuery != "" || u.ForceQuery || !publicChannel.MatchString(cfg.API) {
			return nil
		}
		return &panSouEngine{endpoint: cfg.URL, host: u.Hostname(), channel: strings.ToLower(cfg.API)}
	}
	if cfg.Profile == "html" {
		if strings.Count(cfg.URL, "{q}") != 1 || !publicEndpoint(cfg.URL) || cfg.API != "" {
			return nil
		}
		u, _ := url.Parse(cfg.URL)
		if strings.Contains(u.Host, "{q}") {
			return nil
		}
		return &htmlEngine{cfg.URL, u.Scheme + "://" + u.Host}
	}
	if cfg.Profile == "mediajson" {
		if !publicEndpoint(cfg.API) {
			return nil
		}
	} else if cfg.API != "" {
		return nil
	}
	switch cfg.Profile {
	case "origin", "publishers", "swarm", "torznab", "searxng":
		if cfg.URL != "" {
			return nil
		}
		if cfg.Profile == "torznab" || cfg.Profile == "searxng" {
			return catalog(cfg.Profile)
		}
	default:
		if !publicEndpoint(cfg.URL) {
			return nil
		}
	}
	return configured(cfg.Profile, cfg.URL, cfg.API)
}

type htmlEngine struct{ template, base string }

func (e *htmlEngine) ID() string   { return "custom-" + hashKey(e.template) }
func (e *htmlEngine) Name() string { return e.base }
func (e *htmlEngine) Home() string { return e.base }

func (e *htmlEngine) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	if strings.TrimSpace(kw) == "" {
		return nil, nil
	}
	raw := strings.Replace(e.template, "{q}", url.QueryEscape(kw), 1)
	if strings.Contains(strings.SplitN(e.template, "?", 2)[0], "{q}") {
		raw = strings.Replace(e.template, "{q}", url.PathEscape(kw), 1)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme+"://"+u.Host != e.base {
		return nil, errors.New("bad source")
	}
	gate := crawler.RobotsGate(c.Pool, c.Fetch)
	iv, err := gate(ctx, u, max(time.Second, c.Interval))
	if err != nil {
		return nil, err
	}
	local := *c
	local.host = u.Hostname()
	local.Interval = iv
	doc, _, err := local.Doc(ctx, raw, e.base)
	if err != nil {
		return nil, err
	}
	hits := htmlHits(doc, u, kw)
	if len(hits) > 0 {
		return hits, nil
	}
	// A plain result page can contain same-origin detail pages without inline links.
	seen := map[string]bool{}
	doc.Find("article h2 a[href], h3 a[href], .result a[href], .entry-title a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		if len(seen) >= 3 || ctx.Err() != nil {
			return false
		}
		title := squash(a.Text())
		next, err := u.Parse(a.AttrOr("href", ""))
		if err != nil || next.User != nil || next.Host != u.Host || next.Scheme != u.Scheme || next.String() == raw || seen[next.String()] || !titleMatches(title, kw) {
			return true
		}
		seen[next.String()] = true
		if local.Interval, err = gate(ctx, next, iv); err != nil {
			return true
		}
		detail, _, err := local.Doc(ctx, next.String(), e.base)
		if err != nil {
			return true
		}
		root := detail.Find("article,main,.entry-content").First()
		if links := LinksIn(root); len(links) > 0 {
			hits = append(hits, Hit{Title: title, Key: hashKey(next.String()), Links: links, PageURL: next.String()})
		}
		return true
	})
	return hits, nil
}

func htmlHits(doc *goquery.Document, u *url.URL, kw string) []Hit {
	var hits []Hit
	seen := map[string]bool{}
	doc.Find("a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		ref, err := u.Parse(a.AttrOr("href", ""))
		if err != nil || seen[ref.String()] {
			return true
		}
		l, ok := Link(ref.String(), "")
		if !ok {
			return true
		}
		title := squash(a.Text())
		if !titleMatches(title, kw) {
			title = squash(a.Closest("tr,li,article,.result,.item").Find("h2,h3,.title,a").First().Text())
		}
		if title == "" || !titleMatches(title, kw) {
			return true
		}
		seen[ref.String()] = true
		hits = append(hits, Hit{Title: cut(title, 240), PageURL: u.String(), Key: hashKey(ref.String()), Links: []ingest.CandidateLink{l}})
		return len(hits) < 32
	})
	return hits
}

func ParseSources(raw string) ([]UserSource, error) {
	var items []UserSource
	ids := map[string]bool{}
	for i, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cfg, err := ParseSource(line)
		if err != nil {
			return nil, fmt.Errorf("第 %d 行 %w", i+1, err)
		}
		id := cfg.Engine().ID()
		if ids[id] {
			continue
		}
		ids[id] = true
		items = append(items, cfg)
		if len(items) > 100 {
			return nil, errors.New("每次最多添加 100 个搜索来源")
		}
	}
	return items, nil
}
