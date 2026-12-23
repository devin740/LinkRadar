package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/language"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// ===================== Sitemap adapter (reusable) =====================

type SitemapConfig struct {
	SitemapURL      string   `json:"sitemap_url"`
	URLPattern      string   `json:"url_pattern"`
	TitleSelector   string   `json:"title_selector"`
	TitleStrip      []string `json:"title_strip"`
	ContentSelector string   `json:"content_selector"`
	CategoryHint    string   `json:"category_hint"`
	OverlapHours    int      `json:"overlap_hours"`
	Hosts           []string `json:"hosts"`
	NewestLast      bool     `json:"newest_last"`
	ChildPrefix     string   `json:"child_prefix"`
}

type sitemapAdapter struct {
	cfg SitemapConfig
	re  *regexp.Regexp
	id  string
}

func NewSitemapAdapter(src Source) (Adapter, error) {
	var cfg SitemapConfig
	if err := json.Unmarshal(src.Config, &cfg); err != nil {
		return nil, err
	}
	if cfg.SitemapURL == "" {
		return nil, fmt.Errorf("sitemap_url required")
	}
	a := &sitemapAdapter{cfg: cfg, id: src.ID}
	if cfg.URLPattern != "" {
		re, err := regexp.Compile(cfg.URLPattern)
		if err != nil {
			return nil, err
		}
		a.re = re
	}
	if cfg.OverlapHours <= 0 {
		a.cfg.OverlapHours = 24
	}
	return a, nil
}

func (a *sitemapAdapter) Capabilities() []string {
	return []string{CapSitemap, CapLatest, CapBackfill, CapDetail}
}

type smURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod"`
}

type smDoc struct {
	XMLName  xml.Name
	URLs     []smURL `xml:"url"`
	Sitemaps []smURL `xml:"sitemap"`
}

func parseSitemap(body []byte) (*smDoc, error) {
	var d smDoc
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	return &d, nil
}

func parseLastMod(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

type sitemapCursor struct {
	MaxLastMod time.Time `json:"max_lastmod,omitempty"`
	Child      int       `json:"child"`
	Offset     int       `json:"offset"`
	Done       bool      `json:"done,omitempty"`
}

type smEntry struct {
	loc string
	mod time.Time
}

func (a *sitemapAdapter) collect(ctx context.Context, env *Env, res *Result, start, limitChildren int) ([]string, map[string][]smEntry, error) {
	resp, err := env.Get(ctx, a.cfg.SitemapURL, "")
	res.Stats.Requests++
	if err != nil {
		return nil, nil, err
	}
	d, err := parseSitemap(resp.Body)
	if err != nil {
		if env.SaveSample != nil {
			env.SaveSample(a.cfg.SitemapURL, resp.Status, resp.Body, ZeroParseError)
		}
		return nil, nil, fmt.Errorf("sitemap parse: %w", err)
	}
	res.Stats.ListPages++
	children := []string{}
	entries := map[string][]smEntry{}
	if len(d.Sitemaps) == 0 {
		children = append(children, a.cfg.SitemapURL)
		entries[a.cfg.SitemapURL] = a.filter(d.URLs)
		return children, entries, nil
	}
	for _, s := range d.Sitemaps {
		loc := strings.TrimSpace(s.Loc)
		if strings.HasPrefix(loc, a.cfg.ChildPrefix) {
			children = append(children, loc)
		}
	}
	sort.Strings(children) // stable order for the backfill cursor
	if a.cfg.NewestLast {
		// Numeric shard suffixes, e.g. disk-9.xml sorts before disk-10.xml.
		sort.SliceStable(children, func(i, j int) bool {
			if len(children[i]) != len(children[j]) {
				return len(children[i]) < len(children[j])
			}
			return children[i] < children[j]
		})
		if start < 0 {
			start = max(0, len(children)-limitChildren)
		}
	}
	start = max(start, 0)
	for i, ch := range children {
		if i < start {
			continue
		}
		if limitChildren > 0 && i >= start+limitChildren {
			break
		}
		r, err := env.Get(ctx, ch, "")
		res.Stats.Requests++
		if err != nil {
			return children, entries, err
		}
		cd, err := parseSitemap(r.Body)
		if err != nil {
			return children, entries, fmt.Errorf("child sitemap parse: %w", err)
		}
		res.Stats.ListPages++
		entries[ch] = a.filter(cd.URLs)
	}
	return children, entries, nil
}

func (a *sitemapAdapter) filter(urls []smURL) []smEntry {
	var out []smEntry
	for _, u := range urls {
		loc := strings.TrimSpace(u.Loc)
		if a.re != nil && !a.re.MatchString(loc) {
			continue
		}
		out = append(out, smEntry{loc: loc, mod: parseLastMod(u.LastMod)})
	}
	return out
}

func (a *sitemapAdapter) Discover(ctx context.Context, env *Env, mode string, raw json.RawMessage) (*Result, error) {
	var cur sitemapCursor
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cur)
	}
	res := &Result{}
	itemBudget := env.Source.ItemBudget
	if itemBudget <= 0 {
		itemBudget = 30
	}
	if mode == "backfill" && cur.Done {
		res.Done = true
		res.ZeroReason = ZeroNoUpdates
		res.Cursor, _ = json.Marshal(cur)
		return res, nil
	}
	start := -1
	if mode == "backfill" {
		start = max(0, cur.Child)
		cur.Child = start
		cur.Offset = max(cur.Offset, 0)
	}
	children, entries, err := a.collect(ctx, env, res, start, max(1, env.Source.PageBudget))
	if err != nil {
		res.ZeroReason = ZeroReasonFor(err)
		res.Cursor = raw
		return res, err
	}
	var work []smEntry
	var checkpoints []sitemapCursor
	if mode == "backfill" {
		// Store a checkpoint for each staged candidate rather than advancing
		// past unprocessed URLs when the detail budget runs out.
		for cur.Child < len(children) && len(work) < itemBudget*3 {
			list, loaded := entries[children[cur.Child]]
			if !loaded {
				break
			}
			if cur.Offset >= len(list) {
				cur.Child++
				cur.Offset = 0
				continue
			}
			checkpoints = append(checkpoints, cur)
			work = append(work, list[cur.Offset])
			cur.Offset++
		}
	} else {
		cutoff := cur.MaxLastMod.Add(-time.Duration(a.cfg.OverlapHours) * time.Hour)
		for _, list := range entries {
			for _, e := range list {
				if cur.MaxLastMod.IsZero() || e.mod.IsZero() || e.mod.After(cutoff) {
					work = append(work, e)
				}
			}
		}
		sort.Slice(work, func(i, j int) bool { return work[i].mod.After(work[j].mod) })
	}
	res.Stats.ListItems = len(work)
	processedAll := true
	var maxMod time.Time
	var stopErr error
	for i, e := range work {
		key := e.loc
		k, known := env.Known(ctx, key)
		if known && k.FetchState != "failed" && (e.mod.IsZero() || !k.LastFetched.Before(e.mod)) {
			res.Stats.Skipped++
			if e.mod.After(maxMod) {
				maxMod = e.mod
			}
			continue
		}
		if res.Stats.DetailPages+res.Stats.DetailErrors >= itemBudget {
			if mode == "backfill" {
				cur = checkpoints[i]
			}
			processedAll = false
			res.Partial = true
			break
		}
		if !known {
			res.Stats.NewItems++
		}
		d, err := a.detail(ctx, env, e.loc, res)
		if err != nil {
			res.Stats.DetailErrors++
			res.Items = append(res.Items, ItemFetch{ItemKey: key, PageURL: e.loc, State: "failed", Error: err.Error()})
			processedAll = false
			if fetchStop(err) || ctx.Err() != nil {
				stopErr = err
				if mode == "backfill" {
					cur = checkpoints[i]
				}
				res.Partial = true
				break
			}
			continue
		}
		if e.mod.After(maxMod) {
			maxMod = e.mod
		}
		if len(d.Links) == 0 {
			res.Items = append(res.Items, ItemFetch{ItemKey: key, PageURL: e.loc, Title: d.Title, State: "no_links"})
			continue
		}
		c := ingest.Candidate{SourceID: a.id, ItemKey: key, PageURL: e.loc, Title: d.Title, Description: d.Description,
			SourceCategory: joinHints(d.Category, a.cfg.CategoryHint), PublishedAt: d.PublishedAt}
		if c.PublishedAt == nil && !e.mod.IsZero() {
			m := e.mod
			c.PublishedAt = &m
		}
		for _, f := range d.Links {
			c.Links = append(c.Links, ingest.CandidateLink{URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: f.Evidence, Label: f.Label})
		}
		res.Candidates = append(res.Candidates, c)
		res.Items = append(res.Items, ItemFetch{ItemKey: key, PageURL: e.loc, Title: d.Title, State: "ok"})
		res.Stats.Links += len(c.Links)
	}
	if mode == "backfill" && cur.Child >= len(children) {
		cur.Done = true
		res.Done = true
	}
	if mode != "backfill" && processedAll && maxMod.After(cur.MaxLastMod) {
		cur.MaxLastMod = maxMod
	}
	res.Cursor, _ = json.Marshal(cur)
	res.Stats.Candidates = len(res.Candidates)
	if len(res.Candidates) == 0 {
		switch {
		case res.Stats.ListItems == 0 && mode != "backfill" && cur.MaxLastMod.IsZero():
			res.ZeroReason = ZeroStructureChanged
		case res.Stats.NewItems == 0 && res.Stats.DetailErrors == 0:
			res.ZeroReason = ZeroNoUpdates
		case res.Stats.DetailErrors > 0:
			res.ZeroReason = ZeroNetwork
		default:
			res.ZeroReason = ZeroNoLinks
		}
	}
	if stopErr != nil {
		res.ZeroReason = ZeroReasonFor(stopErr)
	}
	return res, stopErr
}

func (a *sitemapAdapter) detail(ctx context.Context, env *Env, u string, res *Result) (Detail, error) {
	resp, err := env.Get(ctx, u, "")
	res.Stats.Requests++
	if err != nil {
		return Detail{}, err
	}
	res.Stats.DetailPages++
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(resp.Body))
	if err != nil {
		return Detail{}, err
	}
	d := ParseGenericDetail(doc, a.cfg.TitleSelector, a.cfg.ContentSelector, a.cfg.TitleStrip)
	if len(d.Links) == 0 && env.SaveSample != nil {
		env.SaveSample(u, resp.Status, resp.Body, ZeroNoLinks)
	}
	return d, nil
}

// ParseGenericDetail extracts title/description/links using configurable selectors.
func ParseGenericDetail(doc *goquery.Document, titleSel, contentSel string, strip []string) Detail {
	title := ""
	if titleSel != "" {
		title = cleanText(doc.Find(titleSel).First().Text())
	}
	if title == "" {
		title = cleanText(doc.Find("title").First().Text())
		for _, s := range strip {
			title = strings.TrimSpace(strings.TrimSuffix(title, s))
		}
	}
	content := doc.Find("body")
	if contentSel != "" {
		if c := doc.Find(contentSel); c.Length() > 0 {
			content = c
		}
	}
	return Detail{Title: title, Description: textOf(content.First(), 800), Links: linkid.ExtractHTML(content)}
}

// ===================== RSS / Atom adapter (reusable) =====================

type RSSConfig struct {
	FeedURL      string   `json:"feed_url"`
	CategoryHint string   `json:"category_hint"`
	Hosts        []string `json:"hosts"`
	KeepGUIDs    int      `json:"keep_guids"`
}

type rssAdapter struct {
	cfg RSSConfig
	id  string
}

func NewRSSAdapter(src Source) (Adapter, error) {
	var cfg RSSConfig
	if err := json.Unmarshal(src.Config, &cfg); err != nil {
		return nil, err
	}
	if cfg.FeedURL == "" {
		return nil, fmt.Errorf("feed_url required")
	}
	if cfg.KeepGUIDs <= 0 {
		cfg.KeepGUIDs = 500
	}
	return &rssAdapter{cfg: cfg, id: src.ID}, nil
}

func (a *rssAdapter) Capabilities() []string { return []string{CapRSS, CapLatest} }

// feedItem holds the children of <item>/<entry> by local name (namespaces flattened).
type feedItem map[string]string

// FeedPostLinks uses the same article selection as scheduled subscriptions.
// The crawler resolves relative links against the final feed URL.
func FeedPostLinks(body []byte) ([]string, bool) {
	links, valid, _ := InspectFeed(body)
	return links, valid
}

// InspectFeed also recognizes a resource-bearing feed on a site where
// the HTML links to episode pages but no downloadable media.
func InspectFeed(body []byte) ([]string, bool, bool) {
	items, _ := decodeFeed(body, 500)
	download := false
	var links []string
	seen := make(map[string]bool)
	for _, it := range items {
		if !download && strings.TrimSpace(it["title"]) != "" && it["enclosure"] != "" {
			if _, err := linkid.Parse(it["enclosure"]); err == nil {
				download = true
			}
		}
		if link := it["link"]; link != "" && !seen[link] {
			seen[link] = true
			links = append(links, link)
		}
	}
	return links, len(items) > 0, download
}

func parseFeed(body []byte) ([]feedItem, error) {
	return decodeFeed(body, 0)
}

// Atom entries often have several links in arbitrary order. A self link
// identifies the XML entry itself. Only an alternate is an article.
func readFeedLink(cur feedItem, attrs []xml.Attr) {
	var href, rel, typ, length string
	for _, at := range attrs {
		switch at.Name.Local {
		case "href":
			href = strings.TrimSpace(at.Value)
		case "rel":
			rel = strings.ToLower(strings.TrimSpace(at.Value))
		case "type":
			typ, _, _ = strings.Cut(strings.ToLower(at.Value), ";")
		case "length":
			length = at.Value
		}
	}
	if href == "" {
		return
	}
	switch rel {
	case "alternate", "":
		if cur["link"] == "" && (typ == "" || typ == "text/html" || typ == "application/xhtml+xml") {
			cur["link"] = href
		}
	case "enclosure":
		if cur["enclosure"] == "" {
			cur["enclosure"], cur["length"], cur["media_type"] = href, length, typ
		}
	}
}

func decodeFeed(body []byte, limit int) ([]feedItem, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	dec.Strict = false
	var items []feedItem
	var cur feedItem
	var permalink bool
	var channelLanguage string
	var field string
	var buf strings.Builder
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(items) > 0 {
				break
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if cur == nil && name == "language" {
				var value string
				if err := dec.DecodeElement(&value, &t); err != nil {
					return nil, err
				}
				channelLanguage = strings.TrimSpace(value)
				continue
			}
			if cur == nil && (name == "item" || name == "entry") {
				cur = feedItem{"channel_language": channelLanguage}
				permalink = name == "item"
				depth = 0
				continue
			}
			if cur != nil {
				depth++
				if depth == 1 {
					field = name
					buf.Reset()
					if name == "link" {
						readFeedLink(cur, t.Attr)
					}
					if name == "guid" {
						for _, at := range t.Attr {
							if strings.EqualFold(at.Name.Local, "isPermaLink") && strings.EqualFold(at.Value, "false") {
								permalink = false
							}
						}
					}
					if name == "attr" {
						var k, v string
						for _, attr := range t.Attr {
							switch attr.Name.Local {
							case "name":
								k = strings.ToLower(attr.Value)
							case "value":
								v = attr.Value
							}
						}
						switch k {
						case "magneturl", "infohash", "seeders", "leechers", "size":
							cur[k] = v
						}
					}
					if name == "enclosure" {
						for _, at := range t.Attr {
							if at.Name.Local == "url" {
								cur["enclosure"] = at.Value
							} else if at.Name.Local == "type" {
								cur["media_type"] = at.Value
							} else if at.Name.Local == "length" {
								cur["length"] = at.Value
							}
						}
					}
				}
			}
		case xml.CharData:
			if cur != nil && depth >= 1 {
				buf.Write(t)
			}
		case xml.EndElement:
			if cur == nil {
				continue
			}
			if depth == 0 && (t.Name.Local == "item" || t.Name.Local == "entry") {
				if permalink && cur["link"] == "" && cur["guid"] != "" {
					if u, err := url.Parse(cur["guid"]); err == nil && u.Host != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
						cur["link"] = cur["guid"]
					}
				}
				items = append(items, cur)
				if limit > 0 && len(items) >= limit {
					return items, nil
				}
				cur = nil
				continue
			}
			if depth == 1 {
				v := strings.TrimSpace(buf.String())
				if v != "" {
					if _, exists := cur[field]; !exists || field == "description" || field == "encoded" || field == "content" {
						cur[field] = v
					}
				}
			}
			depth--
		}
	}
	return items, nil
}

type rssCursor struct {
	GUIDs     []string  `json:"guids,omitempty"`
	LastRunAt time.Time `json:"last_run_at,omitempty"`
}

var reHumanSize = regexp.MustCompile(`(?i)^\s*([0-9.]+)\s*([KMGT]?i?B)\s*$`)

func parseHumanSize(s string) int64 {
	if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && n > 0 {
		return n
	}
	m := reHumanSize.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	f, _ := strconv.ParseFloat(m[1], 64)
	mult := map[string]float64{"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30, "TIB": 1 << 40}[strings.ToUpper(m[2])]
	return int64(f * mult)
}

func (a *rssAdapter) Discover(ctx context.Context, env *Env, mode string, raw json.RawMessage) (*Result, error) {
	res := &Result{}
	var cur rssCursor
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cur)
	}
	if mode == "backfill" {
		res.Done = true
		res.ZeroReason = ZeroNoUpdates
		res.Cursor = raw
		return res, nil
	}
	resp, err := env.Get(ctx, a.cfg.FeedURL, "")
	res.Stats.Requests++
	if err != nil {
		res.ZeroReason = ZeroReasonFor(err)
		res.Cursor = raw
		return res, err
	}
	items, err := parseFeed(resp.Body)
	if err != nil || len(items) == 0 {
		if env.SaveSample != nil {
			env.SaveSample(a.cfg.FeedURL, resp.Status, resp.Body, ZeroStructureChanged)
		}
		res.ZeroReason = ZeroStructureChanged
		res.Cursor = raw
		if err == nil {
			err = fmt.Errorf("feed has no items")
		}
		return res, err
	}
	res.Stats.ListPages = 1
	res.Stats.ListItems = len(items)
	seen := map[string]bool{}
	for _, g := range cur.GUIDs {
		seen[g] = true
	}
	var newGUIDs []string
	base, _ := url.Parse(firstNonEmpty(resp.FinalURL, a.cfg.FeedURL))
	for _, it := range items {
		for _, k := range []string{"link", "enclosure"} {
			if v := it[k]; base != nil && v != "" {
				if u, err := base.Parse(v); err == nil && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
					it[k] = u.String()
				}
			}
		}
		guid := firstNonEmpty(it["guid"], it["id"], it["link"], it["enclosure"])
		if guid == "" {
			continue
		}
		if a.id == "episode-rss" && it["link"] != "" {
			guid = it["link"]
		}
		newGUIDs = append(newGUIDs, guid)
		if seen[guid] {
			res.Stats.Skipped++
			continue
		}
		seen[guid] = true
		res.Stats.NewItems++
		c := ingest.Candidate{SourceID: a.id, ItemKey: guid, PageURL: it["link"], Title: it["title"],
			SourceCategory: joinHints(firstNonEmpty(it["category"]), a.cfg.CategoryHint)}
		if u, err := url.Parse(c.PageURL); err != nil || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			c.PageURL = a.cfg.FeedURL + "#" + guid
		}
		if t := parseFeedTime(firstNonEmpty(it["pubDate"], it["published"], it["updated"])); t != nil {
			c.PublishedAt = t
		}
		body := firstNonEmpty(it["encoded"], it["content"], it["description"], it["summary"])
		if body != "" {
			if doc, err := goquery.NewDocumentFromReader(strings.NewReader("<div>" + body + "</div>")); err == nil {
				sel := doc.Find("div").First()
				c.Description = textOf(sel, 800)
				for _, f := range linkid.ExtractHTML(sel) {
					c.Links = append(c.Links, ingest.CandidateLink{URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: "rss_body"})
				}
			}
		}
		// Episode's episode path and enclosure agree on the BTIH. Never
		// infer a magnet from an arbitrary 40-character URL on other hosts.
		if a.id == "episode-rss" {
			if h, ok := linkid.NormalizeBTIH(strings.TrimPrefix(it["link"], base.Scheme+"://"+base.Host+"/Home/Episode/")); ok &&
				strings.HasPrefix(it["enclosure"], base.Scheme+"://"+base.Host+"/Download/") && strings.HasSuffix(it["enclosure"], "/"+h+".torrent") {
				it["infohash"] = h
			}
		}
		if a.id == "academic-rss" {
			switch it["category"] {
			case "Course":
				c.SourceCategory = "课程"
			case "Dataset":
				c.SourceCategory = "数据集"
			}
		}
		for _, k := range []string{"magnetURI", "magnetUri", "magneturl", "link", "enclosure"} {
			v := it[k]
			if parsed, err := linkid.Parse(v); err == nil && !(parsed.Provider == linkid.Direct && (it["infohash"] != "" || it["infoHash"] != "")) {
				c.Links = append(c.Links, ingest.CandidateLink{URI: v, Evidence: "rss_" + k})
				if k == "enclosure" && parsed.Provider == linkid.Direct && strings.HasPrefix(strings.ToLower(it["media_type"]), "audio/") {
					raw := firstNonEmpty(it["language"], it["channel_language"])
					if tag, err := language.Parse(raw); err == nil {
						base, _, _ := tag.Raw()
						if code := base.String(); len(code) == 2 {
							c.Meta.Languages = append(c.Meta.Languages, ingest.LanguageEvidence{Aspect: "audio", Language: code, Source: "rss_audio", Confidence: 85})
						}
					}
				}
			}
		}
		if h := firstNonEmpty(it["infoHash"], it["infohash"]); h != "" {
			if hx, ok := linkid.NormalizeBTIH(h); ok {
				c.Links = append(c.Links, ingest.CandidateLink{URI: "magnet:?xt=urn:btih:" + hx + "&dn=" + url.QueryEscape(it["title"]), Evidence: "rss_infohash"})
			}
		}
		if sz := parseHumanSize(firstNonEmpty(it["size"], it["length"])); sz > 0 {
			c.Meta.Size = sz
		}
		if s, err := strconv.Atoi(it["seeders"]); err == nil && it["seeders"] != "" {
			l, _ := strconv.Atoi(it["leechers"])
			now := time.Now().UTC()
			c.Meta.Seeders, c.Meta.Leechers, c.Meta.PeersObservedAt = &s, &l, &now
			c.Meta.Upstream = a.id // reported by the feed, not observed by us
		}
		if len(c.Links) == 0 {
			res.Items = append(res.Items, ItemFetch{ItemKey: guid, PageURL: c.PageURL, Title: c.Title, State: "no_links"})
			continue
		}
		res.Stats.Links += len(c.Links)
		res.Candidates = append(res.Candidates, c)
		res.Items = append(res.Items, ItemFetch{ItemKey: guid, PageURL: c.PageURL, Title: c.Title, State: "ok"})
	}
	// keep a bounded window of guids (newest first)
	for _, g := range cur.GUIDs {
		if len(newGUIDs) >= a.cfg.KeepGUIDs {
			break
		}
		if !contains(newGUIDs, g) {
			newGUIDs = append(newGUIDs, g)
		}
	}
	cur.GUIDs = newGUIDs[:min(len(newGUIDs), a.cfg.KeepGUIDs)]
	cur.LastRunAt = time.Now().UTC()
	res.Cursor, _ = json.Marshal(cur)
	res.Stats.Candidates = len(res.Candidates)
	if len(res.Candidates) == 0 {
		if res.Stats.NewItems == 0 {
			res.ZeroReason = ZeroNoUpdates
		} else {
			res.ZeroReason = ZeroNoLinks
		}
	}
	return res, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func parseFeedTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	for _, l := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 02 Jan 2006 15:04:05 MST"} {
		if t, err := time.Parse(l, s); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}
