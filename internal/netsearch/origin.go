package netsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Unlike a remote keyword adapter, the local index selects destinations, never
// results. Only a response fetched for this task may produce a Hit.
type originEngine struct {
	read func(context.Context, *Client, *url.URL) (*goquery.Document, error)
}

func (originEngine) ID() string   { return "origin" }
func (originEngine) Name() string { return capabilities["origin"].Name }
func (originEngine) Home() string { return "" }

type originPolicy struct {
	exclude  []string
	interval time.Duration
}

func loadOriginPolicy(ctx context.Context, pool *pgxpool.Pool) (originPolicy, error) {
	var config []byte
	var ms int
	var cfg crawler.Config
	err := pool.QueryRow(ctx, `SELECT config,request_interval_ms FROM sources
		WHERE id='webcrawl' AND enabled AND coalesce(cooldown_until<=now(),true)`).Scan(&config, &ms)
	if err != nil {
		return originPolicy{}, err
	}
	if err = json.Unmarshal(config, &cfg); err != nil {
		return originPolicy{}, err
	}
	exclude := crawler.ExcludedHosts(cfg.ExcludeHosts)
	// An indexed search mirror must not become an implicit external adapter.
	for _, e := range All() {
		if e.ID() == "ubuntu" || e.ID() == "webtorrent" {
			continue
		}
		if u, err := url.Parse(e.Home()); err == nil && u.Hostname() != "" {
			exclude = append(exclude, crawler.HostKey(u))
		}
	}
	return originPolicy{exclude, time.Duration(ms) * time.Millisecond}, nil
}

// The second branch lets upgraded instances use previously crawled pages
// and deep list entries beyond the token limit. SQL omits titles,
// file links and snippets. Both paths require a successfully crawled page.
const originRoutes = `WITH matches AS (
 SELECT url,host,found_links,fetched_at FROM crawl_frontier
 WHERE origin_terms IS NOT NULL AND origin_terms @@ $1::tsquery AND state='done' AND http_status IN (200,304)
 UNION
 SELECT f.url,f.host,f.found_links,f.fetched_at FROM
 (SELECT id FROM resources WHERE search_tsv @@ $1::tsquery AND status='published'
   AND NOT is_test_data AND category<>'adult' LIMIT 160) r
 JOIN resource_links l ON l.resource_id=r.id AND l.status='active'
 JOIN link_occurrences o ON o.link_id=l.id AND o.source_id LIKE 'web:%'
 JOIN crawl_frontier f ON f.url=o.page_url AND o.source_id='web:'||f.host
 WHERE f.state='done' AND f.http_status IN (200,304)
), ranked AS (
 SELECT m.url,m.host,s.lang,row_number() OVER (PARTITION BY m.host ORDER BY (m.found_links>0) DESC,m.fetched_at DESC,m.url) AS n
 FROM matches m JOIN sites s ON s.host=m.host WHERE s.status IN ('ok','pending') AND s.category<>'adult'
)
SELECT url,host FROM ranked WHERE n<=3 ORDER BY n,split_part(lower(lang),'-',1)=$2 DESC,url LIMIT 64`

// Recovery probes use a fixed path on an approved origin, never a query or
// a previously searched path. No browser or API reads dispatch these probes.
func OriginProbe(ctx context.Context, pool *pgxpool.Pool) string {
	p, err := loadOriginPolicy(ctx, pool)
	if err != nil {
		return ""
	}
	rows, err := pool.Query(ctx, `SELECT url,host FROM sites WHERE status='ok' AND category<>'adult' AND url LIKE 'https://%' ORDER BY id LIMIT 32`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var raw, host string
		if rows.Scan(&raw, &host) != nil {
			return ""
		}
		if u := crawler.OriginURL(raw, host, p.exclude); u != nil {
			return "https://" + u.Host + "/robots.txt"
		}
	}
	return ""
}

func (e originEngine) Search(ctx context.Context, c *Client, kw string) ([]Hit, error) {
	if c == nil || c.Pool == nil {
		return nil, errors.New("not_configured")
	}
	query := textsearch.ParseQuery(kw).TSQuery()
	if query == "" || textsearch.SensitiveKeyword(kw) {
		return nil, nil
	}
	p, err := loadOriginPolicy(ctx, c.Pool)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := c.Pool.Query(ctx, originRoutes, query, c.Language)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var urls []*url.URL
	seen := map[string]int{}
	for len(urls) < 8 && rows.Next() {
		var raw, host string
		if err = rows.Scan(&raw, &host); err != nil {
			return nil, err
		}
		u := crawler.OriginURL(raw, host, p.exclude)
		if u == nil || seen[host] >= 2 {
			continue
		}
		seen[host]++
		urls = append(urls, u)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(urls) == 0 {
		return nil, nil
	}

	local := *c
	local.Interval = max(c.Interval, p.interval)
	local.Language = "" // source sees neither query nor the chosen language
	read := e.read
	if read == nil {
		local.Fetch = c.Fetch.PublicOnly()
		read = func(ctx context.Context, c *Client, u *url.URL) (*goquery.Document, error) {
			// Reserve the possible robots.txt request too.
			if !c.claim() {
				return nil, errors.New("budget_exhausted")
			}
			return c.publicPage(ctx, u)
		}
	}
	type result struct {
		hits []Hit
		err  error
	}
	results := make([]result, len(urls))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				results[i].err = ctx.Err()
				return
			}
			doc, err := read(ctx, &local, u)
			results[i].err = err
			if err != nil {
				return
			}
			probe := crawler.OriginAttachments(ctx, local.Pool, local.Fetch, local.Interval, local.claim)
			for _, a := range crawler.ExtractOrigin(u, doc, probe) {
				results[i].hits = append(results[i].hits, Hit{Key: a.ItemKey, Title: a.Title, Content: a.Description,
					PageURL: a.PageURL, Category: a.SourceCategory, Meta: a.Meta, Links: a.Links})
				if len(results[i].hits) >= 128 {
					break
				}
			}
		}()
	}
	wg.Wait()
	var hits []Hit
	ok := false
	for _, r := range results {
		if r.err != nil {
			err = r.err
			continue
		}
		ok = true
		hits = append(hits, r.hits...)
	}
	if !ok {
		return nil, err
	}
	return hits, nil
}
