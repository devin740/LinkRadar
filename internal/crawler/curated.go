package crawler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/sources"
)

// Permit versioned upstream archives, never arbitrary links on a trusted domain.
var releasePath = map[string]*regexp.Regexp{
	"www.python.org": regexp.MustCompile(`^/ftp/python/[0-9.]+/Python-[0-9.]+\.(?:tar\.xz|tgz)$`),
	"curl.se":        regexp.MustCompile(`^/download/curl-[0-9.]+\.(?:tar\.(?:gz|xz|bz2)|zip)$`),
	"www.sqlite.org": regexp.MustCompile(`^/[0-9]{4}/sqlite-(?:src|amalgamation|autoconf|tools-[a-z0-9-]+)-[0-9]+\.(?:zip|tar\.gz)$`),
}
var sqliteURL = regexp.MustCompile(`(?:^|\n)PRODUCT,[0-9.]+,([0-9]{4}/sqlite-[^,\r\n]+),`)

func releaseCandidates(base *url.URL, body []byte) []ingest.Candidate {
	pattern := releasePath[base.Host]
	if pattern == nil || base.Scheme != "https" || base.User != nil {
		return nil
	}
	seen := map[string]bool{}
	var items []ingest.Candidate
	add := func(href string) {
		u, e := base.Parse(href)
		if e != nil || u.Scheme != "https" || u.User != nil || u.Host != base.Host || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || !pattern.MatchString(u.Path) || seen[u.Path] {
			return
		}
		seen[u.Path] = true
		name := path.Base(u.Path)
		items = append(items, ingest.Candidate{SourceID: "webcrawl", ItemKey: u.String(), PageURL: base.String(), Title: name, SourceCategory: "软件", Meta: ingest.Meta{UpstreamType: "release:software"}, Links: []ingest.CandidateLink{{URI: u.String(), Label: name}}})
	}
	if doc, e := goquery.NewDocumentFromReader(bytes.NewReader(body)); e == nil {
		doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) { add(a.AttrOr("href", "")) })
	}
	if base.Host == "www.sqlite.org" {
		for _, m := range sqliteURL.FindAllSubmatch(body, 50) {
			add(string(m[1]))
		}
	}
	return items
}

// A visit only points into a publisher manifest. Neither its map key nor an
// entry from an earlier cursor is ever used directly as a request destination.
type visit struct {
	Catalogue  bool     `json:"catalogue,omitempty"`
	Prefetched string   `json:"prefetched,omitempty"`
	Deferred   bool     `json:"deferred,omitempty"`
	Due        int64    `json:"due"`
	Failures   int      `json:"failures,omitempty"`
	ETag       string   `json:"etag,omitempty"`
	Modified   string   `json:"modified,omitempty"`
	Digest     string   `json:"digest,omitempty"`
	Offset     int      `json:"offset,omitempty"`
	Children   []string `json:"dirs,omitempty"`
}
type visits map[string]visit
type publisherDelay struct {
	Until    int64 `json:"until"`
	Failures int   `json:"failures"`
}

type publisherCursor struct {
	Hosts   map[string]publisherDelay `json:"hosts,omitempty"`
	Pages   visits                    `json:"pages"`
	Pending int                       `json:"pending_pages"`
}
type publisherResult struct {
	u          *url.URL
	state      visit
	status     int
	requested  bool
	redirected bool
	gateFailed bool
	unchanged  bool
	count      int
	candidates []ingest.Candidate
	err        error
}

func (v visits) pages() []string {
	pages := slices.Clone(publisherPages)
	for _, parent := range publisherPages {
		for _, dir := range v[parent].Children {
			if raw := childPage(parent, dir); raw != "" {
				pages = append(pages, raw)
			}
		}
	}
	return concat(pages)
}
func (c *Crawler) duePages(v visits, now time.Time, budget int) ([]*url.URL, time.Time, int) {
	return c.publisherSchedule(publisherCursor{Pages: v}, now, budget)
}

func (c *Crawler) publisherSchedule(cursor publisherCursor, now time.Time, budget int) ([]*url.URL, time.Time, int) {
	v := cursor.Pages
	pending := 0
	var due []*url.URL
	preferred := map[*url.URL]bool{}
	next := now.Add(24 * time.Hour)
	for _, raw := range v.pages() {
		u, err := url.Parse(raw)
		if err != nil || c.excluded(u.Host) || c.excluded(HostKey(u)) {
			continue
		}
		state := v[raw]
		ready := state.Due
		// Locally cached continuations require no network slot.
		if state.Offset == 0 {
			ready = max(ready, cursor.Hosts[u.Host].Until)
		}
		if d := time.Unix(ready, 0); d.Before(next) {
			next = d
		}
		if ready <= now.Unix() {
			if state.Offset == 0 {
				pending++
			}
			if budget > 0 {
				due = append(due, u)
				preferred[u] = c.Cfg.preferredSeed(u)
			}
		}
	}
	slices.SortStableFunc(due, func(a, b *url.URL) int {
		x, y := v[a.String()], v[b.String()]
		if (x.Offset > 0) != (y.Offset > 0) {
			if x.Offset > 0 {
				return -1
			}
			return 1
		}
		if x.Deferred != y.Deferred {
			if x.Deferred {
				return -1
			}
			return 1
		}
		// Within a fresh batch prefer the configured edition. Never put
		// a failed retry ahead of unvisited pages on the same host.
		if x.Due == y.Due && preferred[a] != preferred[b] {
			if preferred[a] {
				return -1
			}
			return 1
		}
		if x.Due < y.Due {
			return -1
		}
		if x.Due > y.Due {
			return 1
		}
		return 0
	})
	// Select one page per host before reserving at most half the slots.
	// A fresh localized page must never displace a cached continuation
	// on its own host, and a slow host gets only one probe per round.
	seen := map[string]bool{}
	var chosen, rotation []*url.URL
	for _, u := range due {
		if seen[u.Host] {
			continue
		}
		seen[u.Host] = true
		if len(chosen) < budget/2 && preferred[u] && v[u.String()].Failures == 0 {
			chosen = append(chosen, u)
		} else {
			rotation = append(rotation, u)
		}
	}
	// Fresh pages have Due=0. A large unvisited catalogue can otherwise
	// keep every recovered publisher behind it for hours. Give one due
	// retry a slot, keeping the one-page-per-host and cache priorities.
	room := max(0, budget-len(chosen))
	if budget >= 3 && len(rotation) > room && room > 0 {
		retry := -1
		for i, u := range rotation {
			if v[u.String()].Failures == 0 {
				continue
			}
			if i < room {
				retry = -1
				break
			}
			if retry < 0 || preferred[u] && !preferred[rotation[retry]] {
				retry = i
			}
		}
		last := room - 1
		if state := v[rotation[last].String()]; retry >= room && state.Offset == 0 && !state.Deferred {
			rotation[last] = rotation[retry]
		}
	}
	chosen = append(chosen, rotation[:min(len(rotation), room)]...)
	return chosen, next, pending
}

// A homepage can become a dedicated catalogue in a later release. A
// validator from the old reader would return 304 even if the new reader
// can now identify files. Invalidate only these homepage validators once.
// Keep page retries, per-host delays, robots exclusions and offsets intact.
func (v visits) refreshPromotedCatalogues() {
	for raw, page := range v {
		if page.Catalogue || !isSiteRoot[raw] || HomepageSeed(raw) || page.Offset != 0 || page.Digest == "" {
			continue
		}
		page.Digest, page.ETag, page.Modified = "", "", ""
		page.Catalogue = true
		if page.Failures == 0 && !page.Deferred {
			page.Due = 0
		}
		v[raw] = page
	}
}

func (c *Crawler) curated(ctx context.Context, env *sources.Env, cursor json.RawMessage) (*sources.Result, error) {
	r := &sources.Result{ZeroReason: sources.ZeroNoUpdates}
	r.Stats.WebYield = &sources.WebYield{}
	if c.CPUPercent != nil {
		r.Stats.WebYield.CPUPercent = c.CPUPercent(ctx)
	}
	if c.Cfg.NoExtract {
		return r, nil
	}
	if c.Cfg.NoBuiltinSeeds {
		if len(c.Cfg.CustomSeeds()) == 0 {
			c.NextDiscovery = time.Now().Add(6 * time.Hour)
		}
		return r, nil
	}
	var checkpoint publisherCursor
	_ = json.Unmarshal(cursor, &checkpoint)
	v := checkpoint.Pages
	if v == nil && (json.Unmarshal(cursor, &v) != nil || v == nil) {
		v = visits{}
	}
	v.refreshPromotedCatalogues()
	checkpoint.Pages = v
	if checkpoint.Hosts == nil {
		checkpoint.Hosts = make(map[string]publisherDelay)
	}
	budget := env.Source.PageBudget
	if budget <= 0 || budget > 15 {
		budget = 15
	}
	todo, _, _ := c.publisherSchedule(checkpoint, time.Now(), budget)
	iv := max(2*time.Second, time.Duration(env.Source.RequestIntervalMS)*time.Millisecond)
	workers := min(5, max(1, env.Source.MaxConcurrency))
	sem := make(chan struct{}, workers)
	results := make([]publisherResult, len(todo))
	var wg sync.WaitGroup
	for i, u := range todo {
		// Acquire in schedule order even when there are more pages than workers.
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return r, ctx.Err()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out := &results[i]
			out.u = u
			out.state = v[u.String()]
			if out.state.Offset == 0 {
				defer c.trackSite(ctx, "webcrawl", u.String())()
			}
			out.err = c.readPublisher(ctx, out, iv)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	for _, out := range results {
		// Waiting for a politeness slot is not a failed page or a request.
		// Retry this URL ahead of new work as soon as the host is ready.
		if out.deferThrottle(time.Now()) {
			v[out.u.String()] = out.state
			continue
		}
		if errors.Is(out.err, errRobotsDisallow) {
			// A policy decision is not a broken feed. Do not waste retry
			// slots or put unrelated paths on the same host into cooldown.
			out.state.Deferred = false
			out.state.Failures = 0
			out.state.Due = time.Now().Add(24 * time.Hour).Unix()
			if err := c.recordRobotsSkip(ctx, out); err != nil {
				return nil, err
			}
			r.Notes = append(r.Notes, fmt.Sprintf("%s: 按 robots.txt 跳过", out.u.Host))
			v[out.u.String()] = out.state
			continue
		}
		checkpoint.observeHost(out, time.Now())
		out.state.Deferred = false
		if out.requested {
			r.Stats.Requests++
			if out.redirected {
				r.Stats.Requests++
			}
		}
		if out.err != nil {
			r.Stats.DetailErrors++
			out.state.Failures = min(7, out.state.Failures+1)
			out.state.Due = time.Now().Add((5 * time.Minute) << uint(out.state.Failures-1)).Unix()
			r.Notes = append(r.Notes, fmt.Sprintf("%s: %v", out.u.Host, out.err))
		} else {
			out.state.Failures = 0
			if out.requested {
				r.Stats.ListPages++
				r.Stats.ListItems += out.count
			}
			r.Candidates = append(r.Candidates, out.candidates...)
		}
		if out.gateFailed {
			if err := c.recordGateFailure(ctx, out); err != nil {
				return nil, err
			}
		} else if out.requested {
			if err := c.observePublisher(ctx, out); err != nil {
				return nil, err
			}
		}
		v[out.u.String()] = out.state
	}
	if err := c.skipIndexed(ctx, r); err != nil {
		return nil, err
	}
	_, next, pending := c.publisherSchedule(checkpoint, time.Now(), 0)
	if len(c.Cfg.CustomSeeds()) == 0 {
		c.NextDiscovery = next
	}
	checkpoint.Pending = pending
	r.Cursor, _ = json.Marshal(checkpoint)
	r.Stats.Candidates = len(r.Candidates)
	r.Stats.Links = len(r.Candidates)
	if r.Stats.ListPages > 0 || r.Stats.Skipped > 0 || r.Stats.Candidates > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("内置目录读取 %d 页，跳过已收录 %d 条，待入库 %d 条", r.Stats.ListPages, r.Stats.Skipped, r.Stats.Candidates))
	}
	if len(r.Candidates) > 0 || r.Stats.DetailErrors > 0 {
		r.ZeroReason = ""
	}
	if r.Stats.DetailErrors > 0 {
		r.Partial = true
	}
	return r, nil
}

// Persist failures across worker runs: a host with 140 pages should
// not spend every minute waiting on the same unreachable endpoint.
func (cursor *publisherCursor) observeHost(out publisherResult, now time.Time) {
	host := out.u.Host
	var fe *fetch.Error
	if errors.As(out.err, &fe) && (fe.Kind == fetch.KindNetwork || fe.Kind == fetch.KindTimeout || fe.Kind == fetch.KindRateLimited || fe.Kind == fetch.KindServer) {
		delay := cursor.Hosts[host]
		delay.Failures = min(5, delay.Failures+1)
		wait := max(fe.RetryAfter, (2*time.Minute)<<uint(delay.Failures-1))
		delay.Until = now.Add(wait).Unix()
		cursor.Hosts[host] = delay
	} else if out.requested && out.status > 0 {
		delete(cursor.Hosts, host)
	}
}

func (out *publisherResult) deferThrottle(now time.Time) bool {
	var fe *fetch.Error
	if out.status != 0 || !errors.As(out.err, &fe) || fe.Status != 0 || (fe.Kind != fetch.KindThrottled && fe.Kind != fetch.KindRateLimited) {
		return false
	}
	out.state.Deferred = true
	out.state.Due = now.Add(max(time.Second, fe.RetryAfter)).Unix() + 1
	return true
}

func (c *Crawler) readPublisher(ctx context.Context, out *publisherResult, iv time.Duration) error {
	u := out.u
	raw := u.String()
	state := out.state
	var body []byte
	if state.Offset > 0 && state.Digest != "" {
		err := c.Pool.QueryRow(ctx, `SELECT body FROM publisher_manifests WHERE url=$1 AND digest=$2 AND fetched_at>now()-interval '2 days'`, raw, state.Digest).Scan(&body)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if len(body) == 0 || fmt.Sprintf("%x", sha256.Sum256(body)) != state.Digest {
			body = nil
			state = visit{}
		}
	}
	state.Catalogue = isSiteRoot[raw] && !HomepageSeed(raw)
	refresh := 12 * time.Hour
	if raw == twIndex || worldIndexes[raw] != nil || raw == aozora || raw == fdroid || raw == pgBooks || raw == cran || raw == goDL || raw == rfcs || strings.HasPrefix(raw, gnu) {
		refresh = 24 * time.Hour
	}
	if strings.HasPrefix(raw, arxivRoot) || (strings.HasPrefix(raw, "https://www.ebi.ac.uk/") && !strings.Contains(raw, "PUB_YEAR:")) {
		refresh = 6 * time.Hour
	}
	if strings.HasPrefix(raw, hkShow) || (strings.HasPrefix(raw, doajFeed) && !strings.HasSuffix(raw, "page=1")) || strings.Contains(raw, "PUB_YEAR:") || strings.HasPrefix(raw, ocwBase) || strings.HasPrefix(raw, aclVolumesRoot) || strings.HasPrefix(raw, mlRoot+"v") {
		refresh = 14 * 24 * time.Hour
	}
	state.Due = time.Now().Add(refresh).Unix()
	if body == nil {
		gate := RobotsGate(c.Pool, c.Fetch)
		interval, err := gate(ctx, u, iv)
		if err != nil {
			out.gateFailed = true
			return err
		}
		h := http.Header{}
		if state.ETag != "" {
			h.Set("If-None-Match", state.ETag)
		}
		if state.Modified != "" {
			h.Set("If-Modified-Since", state.Modified)
		}
		out.requested = true
		maxBytes := int64(6 << 20)
		timeout := 20 * time.Second
		if raw == twIndex {
			h.Set("Accept-Encoding", "gzip")
			maxBytes = 24 << 20
			timeout = 55 * time.Second
		}
		if raw == flatIndex {
			maxBytes = 16 << 20
		}
		options := fetch.Options{AllowedHosts: []string{u.Host}, NoRedirect: true, RequestInterval: interval, MaxWait: 12 * time.Second, Timeout: timeout, MaxBytes: maxBytes, Header: h}
		// Handle exactly one same-origin homepage redirect, e.g. / to /zh/.
		// Recheck policy and pace the second request independently. Never
		// follow arbitrary links or change the base of a curated parser.
		var target *url.URL
		if HomepageSeed(raw) {
			options.NoRedirect = false
			options.RedirectAllowed = func(next *url.URL) bool {
				if safeHomeRedirect(u, next) {
					target = next
				}
				return false
			}
		}
		resp, err := c.Fetch.Do(ctx, raw, options)
		if target != nil && err != nil {
			if _, e := gate(ctx, target, iv); e != nil {
				return e
			}
			out.redirected = true
			options.NoRedirect, options.RedirectAllowed = true, nil
			resp, err = c.Fetch.Do(ctx, target.String(), options)
		}
		if resp != nil {
			out.status = resp.Status
		}
		if err != nil {
			return err
		}
		if resp.Status == 304 && state.Digest != "" {
			out.state = state
			return nil
		}
		if resp.Status != 200 {
			return fmt.Errorf("unexpected response %d", resp.Status)
		}
		body = resp.Body
		if policy := strings.ToLower(strings.Join(resp.Header.Values("X-Robots-Tag"), ",")); noIndex(policy) || strings.Contains(policy, "nofollow") {
			state.Digest, state.ETag, state.Modified = "", "", ""
			out.state = state
			return nil
		}
		if HomepageSeed(raw) {
			base := u
			if target != nil {
				base = target
			}
			doc, e := goquery.NewDocumentFromReader(bytes.NewReader(body))
			if e != nil {
				return e
			}
			policy := pageIndexPolicy(doc, resp.Header)
			var home catalogue
			home.seen = map[string]bool{}
			if !noIndex(policy) && !strings.Contains(policy, "nofollow") {
				home.rootDownloads(base, doc)
			}
			out.count, out.candidates = len(home.items), home.items
			state.ETag, state.Modified = resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
			state.Digest = fmt.Sprintf("%x", sha256.Sum256(body))
			out.state = state
			return nil
		}
		if raw == twIndex {
			body, err = compactTW(body)
			if err != nil {
				return err
			}
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(body))
		state.ETag = resp.Header.Get("ETag")
		state.Modified = resp.Header.Get("Last-Modified")
		if sum == state.Digest && state.Offset == 0 {
			out.unchanged = true
			out.state = state
			return nil
		}
		state.Digest = sum
	}
	var list catalogue
	var err error
	if raw == pgBooks {
		list.seen = make(map[string]bool)
		lang := c.Cfg.PreferredLanguage
		if state.Offset == 0 || state.Prefetched != lang {
			state.Prefetched = lang
		} else {
			lang = ""
		}
		// Decompress the manifest once for two regular batches only
		// when the previous staging queue has drained. Leave constrained
		// clients and the first language pass on the smaller batch.
		batch := bookBatch
		if !out.requested && lang == "" && c.Cfg.QueueCap >= 2*bookBatch {
			var busy bool
			if e := c.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM staged_items WHERE state='pending' AND source_id='webcrawl')`).Scan(&busy); e == nil && !busy {
				batch *= 2
			}
		}
		err = list.books(body, state.Offset, lang, batch)
	} else {
		list, err = readCatalogueBatch(u, body, state.Offset)
	}
	if err != nil {
		return err
	}
	out.count = len(list.items)
	if !list.validEmpty && len(list.dirs) == 0 && out.count == 0 {
		if !isSiteRoot[raw] && !strings.HasPrefix(raw, gnu) && !strings.HasPrefix(raw, ocwBase) {
			return fmt.Errorf("no matching release entries")
		}
	}
	state.Children = list.dirs
	size := 120
	if raw == cran || raw == cbeta {
		size = 240
	}
	if raw == rfcs {
		size = 65
	}
	start := state.Offset
	if raw == twIndex || raw == pgBooks || raw == aozora || raw == fdroid || raw == flatIndex {
		start = 0
		size = out.count
	}
	if start < 0 || start > out.count {
		start = 0
	}
	end := min(out.count, start+size)
	out.candidates = list.items[start:end]
	state.Offset = 0
	if end < out.count || list.nextOffset > 0 {
		if out.requested {
			if _, err = c.Pool.Exec(ctx, `INSERT INTO publisher_manifests(url,digest,body) VALUES ($1,$2,$3)
     ON CONFLICT(url) DO UPDATE SET digest=excluded.digest,body=excluded.body,fetched_at=now()`, raw, state.Digest, body); err != nil {
				return err
			}
		}
		state.Offset = end
		if list.nextOffset > 0 {
			state.Offset = list.nextOffset
		}
		state.Due = time.Now().Unix()
	}
	out.state = state
	return nil
}

// Check the indexed link identity (including its provider), not just a title.
// Repeated package versions on a changed index never enter the ingestion queue.
func (c *Crawler) skipIndexed(ctx context.Context, r *sources.Result) error {
	ids := make([]string, 0, len(r.Candidates))
	keep := make(map[string]bool)
	enrich := map[string][]string{}
	for _, it := range r.Candidates {
		if dl, err := linkid.Parse(it.ItemKey); err == nil && !keep[dl.Identity] {
			u, _ := url.Parse(dl.Canonical)
			if c.excluded(u.Hostname()) || c.excluded(HostKey(u)) {
				continue
			}
			ids = append(ids, dl.Identity)
			keep[dl.Identity] = true
			// A later, language-filtered edition can document support for
			// a resource already indexed from an unfiltered listing.
			if dl.Provider == linkid.OpenData || dl.Provider == linkid.Steam || (u.Hostname() == "dl.flathub.org" && strings.HasSuffix(u.Path, ".flatpakref")) {
				for _, e := range it.Meta.Languages {
					if e.Aspect == "resource" && e.Source == "publisher_catalogue" {
						enrich[dl.Identity] = append(enrich[dl.Identity], e.Language)
					}
				}
			}
		}
	}
	if len(ids) == 0 {
		r.Candidates = nil
		return nil
	}
	query := `SELECT identity,NULL::text[] FROM resource_links WHERE identity=ANY($1)`
	if len(enrich) > 0 {
		query = `SELECT l.identity, a.codes FROM resource_links l LEFT JOIN resource_languages a ON a.resource_id=l.resource_id WHERE l.identity=ANY($1)`
	}
	rows, err := c.Pool.Query(ctx, query, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var codes []string
		if err := rows.Scan(&key, &codes); err != nil {
			return err
		}
		if !slices.ContainsFunc(enrich[key], func(lang string) bool { return !slices.Contains(codes, lang) }) {
			delete(keep, key)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	before := len(r.Candidates)
	kept := r.Candidates[:0]
	for _, it := range r.Candidates {
		if dl, err := linkid.Parse(it.ItemKey); err == nil && keep[dl.Identity] {
			kept = append(kept, it)
			delete(keep, dl.Identity)
		}
	}
	r.Candidates = kept
	r.Stats.Skipped = before - len(kept)
	return nil
}

// Only real network requests enter page metrics. Preserve manual site edits
// and never take ownership of an operator's queued or running page.
// Only update a built-in probe. A custom or in-flight crawl owns its row.
func (c *Crawler) recordRobotsSkip(ctx context.Context, out publisherResult) error {
	_, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,state,error,validator_profile,next_at)
        VALUES ($1,$2,(SELECT id FROM sites WHERE host=$2),'skipped','robots.txt disallows','publisher-v2',to_timestamp($3::double precision))
        ON CONFLICT(url) DO UPDATE SET state=excluded.state,error=excluded.error,next_at=excluded.next_at
        WHERE crawl_frontier.validator_profile='publisher-v2' AND crawl_frontier.state NOT IN ('queued','running')`, out.u.String(), HostKey(out.u), out.state.Due)
	return err
}

// No page was fetched. Expose the policy lookup failure without counting a
// successful request, inventing an HTTP status or replacing a custom job.
func (c *Crawler) recordGateFailure(ctx context.Context, out publisherResult) error {
	_, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,state,error,validator_profile,next_at)
        VALUES ($1,$2,(SELECT id FROM sites WHERE host=$2),'failed','robots fetch failed','publisher-v2',to_timestamp($3::double precision))
        ON CONFLICT(url) DO UPDATE SET state=excluded.state,error=excluded.error,next_at=excluded.next_at
        WHERE crawl_frontier.validator_profile='publisher-v2' AND crawl_frontier.state NOT IN ('queued','running')`, out.u.String(), HostKey(out.u), out.state.Due)
	return err
}

func (c *Crawler) observePublisher(ctx context.Context, out publisherResult) error {
	status, state := "ok", "done"
	if out.err != nil {
		status, state = "unreachable", "failed"
	}
	host := HostKey(out.u)
	if isSiteRoot[out.u.String()] && out.count == 0 {
		// Record empty probes too, without publishing an unverified directory
		// entry or overriding an operator's queued/running version of the URL.
		_, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,state,http_status,fetched_at,validator_profile,next_at)
        VALUES ($1,$2,(SELECT id FROM sites WHERE host=$2),$3,$4,now(),'publisher-v2',to_timestamp($5::double precision))
        ON CONFLICT(url) DO UPDATE SET state=excluded.state,http_status=excluded.http_status,
        error='',fetched_at=now(),next_at=excluded.next_at,
        found_links=CASE WHEN excluded.http_status=200 AND NOT $6 THEN 0 ELSE crawl_frontier.found_links END
        WHERE crawl_frontier.validator_profile='publisher-v2' AND crawl_frontier.state NOT IN ('queued','running')`, out.u.String(), host, state, out.status, out.state.Due, out.unchanged)
		return err
	}
	_, err := c.Pool.Exec(ctx, `WITH site AS (
 INSERT INTO sites(host,url,title,category,status,http_status,discovered_from,pages_crawled,resource_pages,resource_links,last_crawled_at)
 VALUES($1,$2,$1,'resource',$3,$4,'seed',1,($5::int>0)::int,$5,now())
 ON CONFLICT(host) DO UPDATE SET last_crawled_at=now(),pages_crawled=sites.pages_crawled+1,
 http_status=excluded.http_status,resource_pages=sites.resource_pages+excluded.resource_pages,
 resource_links=sites.resource_links+excluded.resource_links,
 status=CASE WHEN 'status'=ANY(sites.manual_locks) OR sites.status IN ('hidden','blocked','ok') THEN sites.status ELSE excluded.status END
 RETURNING id)
 INSERT INTO crawl_frontier(url,host,site_id,state,http_status,found_links,fetched_at,validator_profile,next_at)
 SELECT $6,$1,id,$7,$4,$5,now(),'publisher-v2',to_timestamp($8::double precision) FROM site
 ON CONFLICT(url) DO UPDATE SET state=excluded.state,error='',http_status=excluded.http_status,fetched_at=now(),
 next_at=excluded.next_at,found_links=CASE WHEN excluded.http_status=304 OR (excluded.http_status=200 AND excluded.found_links=0 AND $9) THEN crawl_frontier.found_links ELSE excluded.found_links END
 WHERE crawl_frontier.validator_profile='publisher-v2' AND crawl_frontier.state NOT IN ('queued','running')`,
		host, "https://"+out.u.Host+"/", status, out.status, out.count, out.u.String(), state, out.state.Due, out.unchanged)
	return err
}

// Homepage aliases may resolve to a localized index, never to another
// origin, a query, an account route, or a file.
var homeIndex = regexp.MustCompile(`(?i)^/(?:[a-z]{2,3}(?:[-_][a-z]{2,4})?/?|(?:[a-z]{2,3}(?:[-_][a-z]{2,4})?/)?(?:home|index|main)(?:[.](?:s?html?|php|aspx?))?/?|wiki/[^/]{1,90})$`)

func safeHomeRedirect(from, to *url.URL) bool {
	return to.Scheme == "https" && to.Host == from.Host && to.User == nil && to.RawQuery == "" && to.Fragment == "" && !strings.ContainsAny(to.Path, "\\?#") && !strings.Contains(to.Path, "..") && !strings.Contains(strings.ToLower(to.RawPath), "%2f") && homeIndex.MatchString(to.Path)
}
