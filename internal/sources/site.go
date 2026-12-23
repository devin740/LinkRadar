package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
)

// ListItem is one entry on a list page.
type ListItem struct {
	Key         string
	URL         string
	Title       string
	Category    string
	PublishedAt *time.Time
	// InlineLinks: some sites list share links directly in the list; then no detail fetch.
	InlineLinks []linkid.Found
	Meta        ingest.Meta
}

// Detail is the parsed detail page.
type Detail struct {
	Title       string
	Description string
	Category    string
	PublishedAt *time.Time
	Links       []linkid.Found
	Cover       string
	Meta        ingest.Meta
}

// SiteProfile describes one website. Each profile is a real, tested adapter
// (see docs/SOURCES.md and testdata/fixtures).
type SiteProfile struct {
	ID      string
	Name    string
	BaseURL string
	Hosts   []string
	Caps    []string
	// LatestURLs are crawled every incremental run (newest first).
	LatestURLs []string
	// CatchUp follows the next listing when a fast feed has rolled entirely past our previous run.
	CatchUp bool
	// BackfillEntries are walked page by page by the backfill lane.
	BackfillEntries []string
	// PageURL builds page n (n>=2) of an entry URL.
	PageURL     func(entry string, n int) string
	ParseList   func(doc *goquery.Document, pageURL string) []ListItem
	ParseDetail func(doc *goquery.Document, pageURL string) Detail
	DefaultHint string // site-wide category hint
}

var profiles = map[string]*SiteProfile{}

func registerProfile(p *SiteProfile) { profiles[p.ID] = p }

// RegisterProfile registers an additional site profile (used by tests and extensions).
func RegisterProfile(p *SiteProfile) { registerProfile(p) }

// Profile returns a registered site profile.
func Profile(id string) (*SiteProfile, bool) { p, ok := profiles[id]; return p, ok }

// Profiles lists all registered site profiles.
func Profiles() []*SiteProfile {
	var out []*SiteProfile
	for _, p := range profiles {
		out = append(out, p)
	}
	return out
}

// SiteConfig is the per-source tunable part (stored in sources.config).
type SiteConfig struct {
	Profile          string `json:"profile"`
	RefreshHours     int    `json:"refresh_hours"` // re-fetch a known detail page after this long (overlap for late edits)
	OverlapPages     int    `json:"overlap_pages"` // always scan this many latest pages even if caught up
	MaxPagesBackfill int    `json:"max_pages_backfill"`
}

type siteAdapter struct {
	p   *SiteProfile
	cfg SiteConfig
}

func NewSiteAdapter(src Source) (Adapter, error) {
	var cfg SiteConfig
	_ = json.Unmarshal(src.Config, &cfg)
	if cfg.Profile == "" {
		cfg.Profile = src.ID
	}
	p, ok := profiles[cfg.Profile]
	if !ok {
		p, ok = siteTemplate(cfg.Profile, src.BaseURL)
	}
	if !ok {
		return nil, fmt.Errorf("unknown site profile %q", cfg.Profile)
	}
	if cfg.RefreshHours <= 0 {
		cfg.RefreshHours = 72
	}
	if cfg.OverlapPages <= 0 {
		cfg.OverlapPages = 1
	}
	return &siteAdapter{p: p, cfg: cfg}, nil
}

func (a *siteAdapter) Capabilities() []string { return a.p.Caps }

type siteCursor struct {
	// incremental
	LastRunAt  time.Time `json:"last_run_at,omitempty"`
	NewestKeys []string  `json:"newest_keys,omitempty"`
	// backfill
	Entry int  `json:"entry"`
	Page  int  `json:"page"`
	Done  bool `json:"done,omitempty"`
}

func parseDoc(body []byte) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(bytes.NewReader(body))
}

func (a *siteAdapter) Discover(ctx context.Context, env *Env, mode string, raw json.RawMessage) (*Result, error) {
	var cur siteCursor
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cur)
	}
	res := &Result{}
	pageBudget := env.Source.PageBudget
	if pageBudget <= 0 {
		pageBudget = 3
	}
	itemBudget := env.Source.ItemBudget
	if itemBudget <= 0 {
		itemBudget = 40
	}
	var pages []string
	if mode == "backfill" {
		if cur.Done || len(a.p.BackfillEntries) == 0 || a.p.PageURL == nil {
			res.Done = true
			res.ZeroReason = ZeroNoUpdates
			res.Cursor, _ = json.Marshal(cur)
			return res, nil
		}
		if cur.Page < 2 {
			cur.Page = 2 // page 1 is covered by the incremental lane
		}
	} else {
		pages = append(pages, a.p.LatestURLs...)
	}

	var firstErr error
	listedOK := 0
	pagesWithItems := 0
	prior := make(map[string]bool, len(cur.NewestKeys))
	for _, key := range cur.NewestKeys {
		prior[key] = true
	}
	var newestKeys []string
	for i := 0; i < pageBudget; i++ {
		var pageURL string
		if mode == "backfill" {
			if cur.Entry >= len(a.p.BackfillEntries) {
				res.Done = true
				cur.Done = true
				break
			}
			pageURL = a.p.PageURL(a.p.BackfillEntries[cur.Entry], cur.Page)
		} else {
			if i >= len(pages) {
				break
			}
			pageURL = pages[i]
		}
		resp, err := env.Get(ctx, pageURL, a.p.BaseURL+"/")
		res.Stats.Requests++
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			if resp != nil && env.SaveSample != nil {
				env.SaveSample(pageURL, resp.Status, resp.Body, ZeroReasonFor(err))
			}
			if mode == "backfill" && ZeroReasonFor(err) == ZeroStructureChanged {
				// 404 past the last page: move to next entry
				cur.Entry++
				cur.Page = 2
				continue
			}
			res.Partial = true
			break
		}
		res.Stats.ListPages++
		listedOK++
		doc, err := parseDoc(resp.Body)
		if err != nil {
			firstErr = fmt.Errorf("parse list: %w", err)
			continue
		}
		items := a.p.ParseList(doc, resp.FinalURL)
		res.Stats.ListItems += len(items)
		if len(items) == 0 {
			if mode == "backfill" {
				cur.Entry++
				cur.Page = 2
				continue
			}
			if env.SaveSample != nil {
				env.SaveSample(pageURL, resp.Status, resp.Body, ZeroStructureChanged)
			}
			continue
		}
		pagesWithItems++
		overlap := false
		unknown := 0
		for _, it := range items {
			if prior[it.Key] {
				overlap = true
			}
			if len(newestKeys) < 20 && mode != "backfill" && i == 0 {
				newestKeys = append(newestKeys, it.Key)
			}
			k, known := env.Known(ctx, it.Key)
			fresh := known && time.Since(k.LastFetched) < time.Duration(a.cfg.RefreshHours)*time.Hour && k.FetchState != "failed"
			if fresh {
				res.Stats.Skipped++
				continue
			}
			unknown++
			if !known {
				res.Stats.NewItems++
			}
			if len(it.InlineLinks) > 0 {
				cand := a.candidate(it, Detail{Title: it.Title, Meta: it.Meta, Links: it.InlineLinks, PublishedAt: it.PublishedAt, Category: it.Category})
				res.Candidates = append(res.Candidates, cand)
				res.Items = append(res.Items, ItemFetch{ItemKey: it.Key, PageURL: it.URL, Title: it.Title, State: "ok"})
				continue
			}
			if res.Stats.Requests-res.Stats.ListPages >= itemBudget {
				res.Partial = true
				break
			}
			d, err := a.fetchDetail(ctx, env, it, res)
			if err != nil {
				res.Stats.DetailErrors++
				res.Items = append(res.Items, ItemFetch{ItemKey: it.Key, PageURL: it.URL, Title: it.Title, State: "failed", Error: err.Error()})
				if fetchStop(err) || ctx.Err() != nil {
					res.Partial = true
					firstErr = err
					break
				}
				continue
			}
			if len(d.Links) == 0 {
				res.Items = append(res.Items, ItemFetch{ItemKey: it.Key, PageURL: it.URL, Title: it.Title, State: "no_links"})
				continue
			}
			res.Candidates = append(res.Candidates, a.candidate(it, d))
			res.Items = append(res.Items, ItemFetch{ItemKey: it.Key, PageURL: it.URL, Title: firstNonEmpty(d.Title, it.Title), State: "ok"})
		}
		// Leave an unfinished page in place. Known items on that page will
		// be skipped next time, without relying on row numbers staying fixed.
		if res.Partial {
			break
		}
		if mode == "backfill" {
			cur.Page++
			if a.cfg.MaxPagesBackfill > 0 && cur.Page > a.cfg.MaxPagesBackfill {
				cur.Entry++
				cur.Page = 2
			}
		} else if a.p.CatchUp && a.p.PageURL != nil && len(prior) > 0 && len(a.p.LatestURLs) == 1 && !overlap && unknown > 0 && i+1 < pageBudget {
			pages = append(pages, a.p.PageURL(a.p.LatestURLs[0], i+2))
		}
	}
	if mode != "backfill" {
		cur.LastRunAt = time.Now().UTC()
		if len(newestKeys) > 0 && !res.Partial {
			cur.NewestKeys = newestKeys
		}
	}
	res.Cursor, _ = json.Marshal(cur)
	for _, c := range res.Candidates {
		res.Stats.Links += len(c.Links)
	}
	res.Stats.Candidates = len(res.Candidates)
	if len(res.Candidates) == 0 {
		switch {
		case listedOK == 0 && firstErr != nil:
			res.ZeroReason = ZeroReasonFor(firstErr)
		case listedOK > 0 && pagesWithItems == 0:
			res.ZeroReason = ZeroStructureChanged
		case res.Stats.NewItems == 0 && res.Stats.DetailErrors == 0:
			res.ZeroReason = ZeroNoUpdates
		case res.Stats.DetailErrors > 0 && firstErr != nil:
			res.ZeroReason = ZeroReasonFor(firstErr)
		default:
			res.ZeroReason = ZeroNoLinks
		}
	}
	if firstErr != nil && fetchStop(firstErr) {
		res.ZeroReason = ZeroReasonFor(firstErr)
		return res, firstErr
	}
	if firstErr != nil && len(res.Candidates) == 0 && res.ZeroReason != ZeroNoUpdates {
		return res, firstErr
	}
	return res, nil
}

func fetchStop(err error) bool {
	r := ZeroReasonFor(err)
	return r == ZeroRateLimited || r == ZeroRestricted || r == ZeroLoginRequired
}

func (a *siteAdapter) fetchDetail(ctx context.Context, env *Env, it ListItem, res *Result) (Detail, error) {
	resp, err := env.Get(ctx, it.URL, a.p.BaseURL+"/")
	res.Stats.Requests++
	if err != nil {
		return Detail{}, err
	}
	res.Stats.DetailPages++
	doc, err := parseDoc(resp.Body)
	if err != nil {
		return Detail{}, err
	}
	d := a.p.ParseDetail(doc, resp.FinalURL)
	if len(d.Links) == 0 && env.SaveSample != nil {
		env.SaveSample(it.URL, resp.Status, resp.Body, ZeroNoLinks)
	}
	return d, nil
}

func (a *siteAdapter) candidate(it ListItem, d Detail) ingest.Candidate {
	c := ingest.Candidate{
		SourceID:       a.p.ID,
		ItemKey:        it.Key,
		PageURL:        it.URL,
		Title:          firstNonEmpty(d.Title, it.Title),
		Description:    d.Description,
		SourceCategory: joinHints(firstNonEmpty(d.Category, it.Category), a.p.DefaultHint),
		PublishedAt:    firstTime(d.PublishedAt, it.PublishedAt),
		Meta:           d.Meta,
	}
	if d.Cover != "" {
		c.Meta.Cover = d.Cover
	}
	for _, f := range d.Links {
		c.Links = append(c.Links, ingest.CandidateLink{URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: f.Evidence, Label: f.Label})
	}
	return c
}

func joinHints(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "" || a == b:
		return a
	}
	return a + "/" + b
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func firstTime(v ...*time.Time) *time.Time {
	for _, t := range v {
		if t != nil && !t.IsZero() {
			return t
		}
	}
	return nil
}

func allowedHosts(s Source) []string {
	var cfg struct {
		Hosts []string `json:"hosts"`
	}
	_ = json.Unmarshal(s.Config, &cfg)
	if len(cfg.Hosts) > 0 {
		return cfg.Hosts
	}
	if p, ok := profiles[s.ID]; ok && len(p.Hosts) > 0 {
		return p.Hosts
	}
	if u, err := url.Parse(s.BaseURL); err == nil && u.Hostname() != "" {
		return []string{u.Hostname()}
	}
	return nil
}

// --- helpers shared by profiles ---

func absURL(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	return b.ResolveReference(r).String()
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.ReplaceAll(s, "　", " ")
	return strings.Join(strings.Fields(s), " ")
}

// textOf returns readable plain text of a selection (block elements become line breaks).
func textOf(sel *goquery.Selection, maxRunes int) string {
	clone := sel.Clone()
	clone.Find("script,style,noscript,iframe,form").Remove()
	clone.Find("br,p,div,li,tr,h1,h2,h3,h4").Each(func(_ int, s *goquery.Selection) { s.AppendHtml("\n") })
	var lines []string
	for _, l := range strings.Split(clone.Text(), "\n") {
		if l = cleanText(l); l != "" {
			lines = append(lines, l)
		}
	}
	out := strings.Join(lines, "\n")
	if r := []rune(out); len(r) > maxRunes {
		out = string(r[:maxRunes]) + "…"
	}
	return out
}

var reDate = regexp.MustCompile(`(20[0-9]{2})[-/年.]([01]?[0-9])[-/月.]([0-3]?[0-9])`)

func parseDate(s string) *time.Time {
	m := reDate.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	t, err := time.ParseInLocation("2006-1-2", fmt.Sprintf("%s-%s-%s", m[1], strings.TrimLeft(m[2], "0"), strings.TrimLeft(m[3], "0")), cst)
	if err != nil {
		return nil
	}
	return &t
}

var cst = time.FixedZone("CST", 8*3600)

func AbsURL(base, ref string) string { return absURL(base, ref) }
