// Package netsearch is LinkRadar's netdisk aggregate search: a set of search engines, one per
// external website that offers a keyword search over shared netdisk links, run in parallel.
// Each engine knows how to send a site's search request and read its results (directly from
// the result list, or by opening the result's detail page and extracting share links with
// the same link recogniser as the crawler). Results stream to the caller as each engine
// finishes, so the first answers appear within seconds while slower sites are still running.
//
// Engines reach websites only through fetch.Fetcher: SSRF checks, per-host politeness
// spacing, 429/Retry-After handling and bot-challenge detection (challenge pages are
// reported as restricted, never worked around).
package netsearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Hit is one search result: a titled item with one or more share links.
type Hit struct {
	Reference bool
	Rights    string
	Variant   int
	Meta      ingest.Meta
	Key       string // unique within the engine
	Title     string
	Content   string
	PageURL   string // the result's page on the site, when it has one
	Category  string // category label the site gave, if any
	Published time.Time
	Links     []ingest.CandidateLink
}

// Engine searches one website.
type Engine interface {
	ID() string   // stable id, also the suffix of its source id ("search-<id>")
	Name() string // display name
	Home() string // website home page
	Search(ctx context.Context, c *Client, kw string) ([]Hit, error)
}

// SourceID is the source (and resource origin) id of an engine.
func SourceID(engineID string) string { return "search-" + engineID }

// Client is the HTTP access engines use.
type Client struct {
	quotaFamily string
	Plan        *Plan
	Background  bool
	Total       *atomic.Int32
	remaining   *atomic.Int32
	host        string
	Language    string
	Observe     func(string, error)
	Pool        *pgxpool.Pool
	Fetch       *fetch.Fetcher
	// Interval between requests to the same host (search and detail pages).
	Interval time.Duration
}

const browserAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

// Do performs one request.
func (c *Client) Do(ctx context.Context, method, rawURL string, body []byte, hdr map[string]string) (*fetch.Response, error) {
	if !c.claim() {
		return nil, errors.New("budget_exhausted")
	}
	h := c.headers(hdr)
	var hosts []string
	if c.host != "" {
		u, err := url.Parse(rawURL)
		if err != nil || u.Hostname() != c.host {
			return nil, errors.New("bad source")
		}
		hosts = []string{c.host}
		if err = c.quota(ctx, c.host); err != nil {
			return nil, err
		}
	}
	iv := c.Interval
	if iv <= 0 {
		iv = 400 * time.Millisecond
	}
	return c.Fetch.Do(ctx, rawURL, fetch.Options{Method: method, Body: body, Header: h, NoRedirect: c.host != "", AllowedHosts: hosts, Timeout: 15 * time.Second,
		RequestInterval: iv, MaxWait: 15 * time.Second, MaxBytes: 4 << 20})
}

// Doc GETs a page and parses it.
func (c *Client) Doc(ctx context.Context, rawURL, referer string) (*goquery.Document, *url.URL, error) {
	hdr := map[string]string{"Accept": browserAccept}
	if referer != "" {
		hdr["Referer"] = referer
	}
	resp, err := c.Do(ctx, http.MethodGet, rawURL, nil, hdr)
	if err != nil {
		return nil, nil, err
	}
	return parseDoc(resp)
}

func parseDoc(resp *fetch.Response) (*goquery.Document, *url.URL, error) {
	body := string(resp.Body)
	// some sites wrap the page with extra injected documents (banner pages); read the largest
	low := strings.ToLower(body)
	if strings.Count(low, "<!doctype html") > 1 {
		idx := []int{}
		for off := 0; ; {
			i := strings.Index(low[off:], "<!doctype html")
			if i < 0 {
				break
			}
			idx = append(idx, off+i)
			off += i + 1
		}
		best, bestLen := body, 0
		for k, start := range idx {
			end := len(body)
			if k+1 < len(idx) {
				end = idx[k+1]
			}
			if end-start > bestLen {
				best, bestLen = body[start:end], end-start
			}
		}
		body = best
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	u, _ := url.Parse(resp.FinalURL)
	return doc, u, nil
}

// LinksIn extracts share links (with codes) from a page region.
func LinksIn(sel *goquery.Selection) []ingest.CandidateLink {
	var out []ingest.CandidateLink
	for _, f := range linkid.ExtractHTML(sel) {
		out = append(out, ingest.CandidateLink{URI: f.Link.Raw, Code: f.Code, CodeEvidence: f.CodeEvidence, Evidence: "search_" + f.Evidence, Label: cut(f.Label, 80)})
	}
	return out
}

// Link builds a candidate link from a URL and an optional code given by a site.
func Link(raw, code string) (ingest.CandidateLink, bool) {
	raw = strings.TrimSpace(raw)
	if _, err := linkid.Parse(raw); err != nil {
		return ingest.CandidateLink{}, false
	}
	l := ingest.CandidateLink{URI: raw, Evidence: "search_api"}
	if c := strings.TrimSpace(code); c != "" {
		l.Code, l.CodeEvidence = c, "search_api"
	}
	return l, true
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func hashKey(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:8])
}

// Normalize common torrent/file separators without flattening language
// identifiers such as C++ or C#. Keep each term mandatory, even across fields.
var releaseSeparators = strings.NewReplacer(".", " ", "_", " ", "-", " ", "/", " ", "·", " ", "—", " ", "[", " ", "]", " ", "(", " ", ")", " ")

func numberedMatch(s string, parts []string) bool {
	s = strings.ToLower(releaseSeparators.Replace(s))
	prefix, suffix := strings.ToLower(parts[1]), parts[2]
	// A query for a numbered release must not match a different version.
	for _, form := range []string{prefix + suffix, prefix + " " + suffix} {
		for rest := s; len(rest) > 0; {
			before, tail, ok := strings.Cut(rest, form)
			if !ok {
				break
			}
			if (len(before) == 0 || before[len(before)-1] < 'a' || before[len(before)-1] > 'z') && (len(tail) == 0 || tail[0] < '0' || tail[0] > '9') {
				return true
			}
			rest = tail
		}
	}
	return false
}

// Short Latin terms are particularly noisy as substrings ("go" in
// "google", "ai" in "railway"). Keep CJK substring search, release
// separators and adjacent numbers, e.g. Python3 and Windows11.
func termMatch(text, term string) bool {
	if len(term) > 5 {
		return strings.Contains(text, term)
	}
	for _, r := range term {
		if r < 'a' || r > 'z' {
			return strings.Contains(text, term)
		}
	}
	letter := func(b byte) bool { return b >= 'a' && b <= 'z' }
	for offset := 0; offset < len(text); {
		i := strings.Index(text[offset:], term)
		if i < 0 {
			return false
		}
		i += offset
		end := i + len(term)
		if end < len(text) && text[end] == 's' && len(term) > 2 {
			end++
		}
		if (i == 0 || !letter(text[i-1])) && (end == len(text) || !letter(text[end])) {
			return true
		}
		offset = i + 1
	}
	return false
}

func Relevant(hits []Hit, kw string) []Hit {
	query := textsearch.Normalize(kw)
	numbered := numberedName.FindStringSubmatch(query)
	terms := strings.Fields(releaseSeparators.Replace(query))
	if len(terms) == 0 {
		return nil
	}
	type ranked struct {
		hit   Hit
		score int
	}
	results := make([]ranked, 0, len(hits))
	for _, h := range hits {
		if (!h.Reference && len(h.Links) == 0) || strings.TrimSpace(h.Title) == "" {
			continue
		}
		title := textsearch.Normalize(h.Title)
		body := textsearch.Normalize(cut(h.Content, 4000))
		var filenames strings.Builder
		for _, f := range h.Meta.Files[:min(100, len(h.Meta.Files))] {
			if filenames.Len() >= 12000 {
				break
			}
			filenames.WriteString(cut(f.Path, 200))
			filenames.WriteByte(' ')
		}
		files := textsearch.Normalize(filenames.String())
		score := 0
		if numbered != nil {
			switch {
			case numberedMatch(title, numbered):
				score = 4
			case numberedMatch(files, numbered):
				score = 2
			default:
				continue
			}
		} else {
			for _, term := range terms {
				switch {
				case termMatch(title, term):
					score += 4
				case termMatch(files, term):
					score += 2
				case termMatch(body, term):
					score++
				default:
					score = -1
				}
				if score < 0 {
					break
				}
			}
		}
		if score < 0 {
			continue
		}
		switch {
		case title == query:
			score += 12
		case strings.HasPrefix(title, query):
			score += 6
		case strings.Contains(title, query):
			score += 3
		}
		results = append(results, ranked{h, score})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].score > results[j].score })
	out := hits[:0]
	for _, r := range results {
		out = append(out, r.hit)
	}
	return out
}

// Candidates turns hits of an engine into ingest candidates.
func Candidates(engineID string, hits []Hit) []ingest.Candidate {
	src := SourceID(engineID)
	out := make([]ingest.Candidate, 0, len(hits))
	for _, h := range hits {
		if len(h.Links) == 0 || strings.TrimSpace(h.Title) == "" {
			continue
		}
		key := h.Key
		if key == "" {
			key = hashKey(h.Title, h.Links[0].URI)
		}
		page := h.PageURL
		if page == "" {
			page = src + ":" + key
		}
		c := ingest.Candidate{SourceID: src, ItemKey: key, PageURL: page, Title: cut(squash(h.Title), 200), Description: cut(h.Content, 2000),
			SourceCategory: h.Category, Links: h.Links, Meta: h.Meta}
		if !h.Published.IsZero() && h.Published.Year() > 2000 {
			t := h.Published.UTC()
			c.PublishedAt = &t
		}
		out = append(out, c)
	}
	return out
}

// EngineReport is the outcome of one engine for one search.
type EngineReport struct {
	References []Reference `json:"-"`
	Pages      int         `json:"pages"`
	Language   string      `json:"language,omitempty"`
	Category   string      `json:"category,omitempty"`
	Raw        int         `json:"raw_hits"`
	Requests   int         `json:"requests"`
	Candidates int         `json:"candidates"`
	Stored     int         `json:"stored"`
	Created    int         `json:"created"`
	New        int         `json:"new_links"`
	Rejected   int         `json:"rejected"`

	Engine string        `json:"engine"`
	Hits   int           `json:"hits"`
	Error  string        `json:"error,omitempty"`
	Took   time.Duration `json:"took_ms"`
}

// Run searches kw on all engines in parallel; emit is called once per engine as it finishes
// (from that engine's goroutine; calls are serialised). Each engine gets perEngine time.
func Run(ctx context.Context, c *Client, engines []Engine, kw string, perEngine time.Duration,
	emit func(e Engine, hits []Hit, rep EngineReport)) []EngineReport {
	if perEngine <= 0 {
		perEngine = 30 * time.Second
	}
	var mu sync.Mutex
	var plan Plan
	if c != nil && c.Plan != nil {
		plan = *c.Plan
	} else {
		lang := ""
		if c != nil {
			lang = c.Language
		}
		plan = NewPlan(kw, lang, "", "", "")
	}
	var reports []EngineReport
	var wg sync.WaitGroup
	for _, e := range engines {
		wg.Add(1)
		go func(e Engine) {
			defer wg.Done()
			ectx, cancel := context.WithTimeout(ctx, perEngine)
			defer cancel()
			start := time.Now()
			var calls, pages atomic.Int32
			hits, refs, raw, err := searchVariants(fetch.Observe(ectx, func(host string, err error) {
				calls.Add(1)
				if err == nil {
					pages.Add(1)
				}
				if c != nil && c.Observe != nil {
					c.Observe(host, err)
				}
			}), c, e, plan)
			rep := EngineReport{References: refs, Category: plan.Category, Pages: int(pages.Load()), Requests: int(calls.Load()), Raw: raw, Engine: e.ID(), Hits: len(hits), Took: time.Since(start) / time.Millisecond}
			if c != nil {
				rep.Language = plan.Language
			}
			if err != nil {
				rep.Error = fetch.KindOf(err)
				if rep.Error == "" {
					rep.Error = "source_error"
					for _, reason := range []string{"access_restricted", "rate_limited", "structure_changed", "no_links", "timeout", "not_configured", "budget_exhausted"} {
						if strings.Contains(err.Error(), reason) {
							rep.Error = reason
							break
						}
					}
				}
				if errors.Is(err, context.DeadlineExceeded) {
					rep.Error = "timeout"
				}
			}
			mu.Lock()
			reports = append(reports, rep)
			mu.Unlock()
			if emit != nil {
				emit(e, hits, rep)
			}
		}(e)
	}
	wg.Wait()
	return reports
}

func safeSearch(ctx context.Context, c *Client, e Engine, kw string) (hits []Hit, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("engine %s panicked: %v", e.ID(), r)
		}
	}()
	hits, err = e.Search(ctx, c, kw)
	if err == nil && ctx.Err() != nil && len(hits) == 0 {
		err = errors.New("timeout")
	}
	return hits, err
}

// detailLinks opens result pages (at most max, sequentially: the host's politeness spacing
// applies anyway) and fills in their share links; pages that fail are dropped.
func detailLinks(ctx context.Context, c *Client, hits []Hit, max int, content string, referer string) []Hit {
	out := make([]Hit, 0, len(hits))
	for i, h := range hits {
		if i >= max || ctx.Err() != nil {
			break
		}
		if len(h.Links) > 0 {
			out = append(out, h)
			continue
		}
		doc, _, err := c.Doc(ctx, h.PageURL, referer)
		if err != nil {
			slog.Debug("netsearch detail", "url", h.PageURL, "err", err)
			continue
		}
		region := doc.Find("body")
		if content != "" {
			if r := doc.Find(content); r.Length() > 0 {
				region = r
			}
		}
		region.Find("script,style,noscript").Remove()
		h.Links = LinksIn(region)
		if h.Content == "" {
			h.Content = cut(squash(region.Text()), 600)
		}
		if len(h.Links) > 0 {
			out = append(out, h)
		}
	}
	return out
}

type ingestLink = ingest.CandidateLink
