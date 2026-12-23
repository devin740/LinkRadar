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
	publishers bool
	read       func(context.Context, *Client, *url.URL) (*goquery.Document, error)
}

func (e originEngine) ID() string {
	if e.publishers {
		return "publishers"
	}
	return "origin"
}
func (e originEngine) Name() string { return capabilities[e.ID()].Name }
func (originEngine) Home() string   { return "" }

type originPolicy struct {
	exclude   []string
	interval  time.Duration
	noBuiltin bool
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
	rows, err := pool.Query(ctx, `SELECT base_url FROM sources WHERE kind='search' AND base_url<>''`)
	if err != nil {
		return originPolicy{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return originPolicy{}, err
		}
		if u, e := url.Parse(raw); e == nil && u.Hostname() != "" {
			exclude = append(exclude, crawler.HostKey(u))
		}
	}
	if err := rows.Err(); err != nil {
		return originPolicy{}, err
	}
	return originPolicy{exclude, time.Duration(ms) * time.Millisecond, cfg.NoBuiltinSeeds}, nil
}

// Retrieve routing hints only. For scheduled adapters require an active
// source, exact public origin, a previously observed link and no query
// string. Never turn a remote search engine's result URL into a direct route.
const originRoutes = `WITH recent AS MATERIALIZED (
 SELECT id, CASE WHEN strpos(lower(title),lower($3))>0 THEN 3 ELSE 2 END AS weight
 FROM resources WHERE search_tsv @@ $1::tsquery AND status='published'
 AND NOT is_test_data AND category<>'adult' LIMIT 160
), observed AS MATERIALIZED (
 SELECT o.source_id,o.page_url,r.weight FROM recent r
 JOIN resource_links l ON l.resource_id=r.id AND l.status='active'
 JOIN link_occurrences o ON o.link_id=l.id
 WHERE o.page_url LIKE 'https://%' AND o.page_url NOT LIKE '%?%'
 LIMIT 1200
), matches AS (
 (SELECT url,host,found_links,fetched_at,1 AS weight,0 AS ms,false AS adapter FROM crawl_frontier
 WHERE origin_terms IS NOT NULL AND origin_terms @@ $1::tsquery AND state='done' AND http_status IN (200,304)
 LIMIT 600)
 UNION ALL
 SELECT f.url,f.host,f.found_links,f.fetched_at,o.weight,0,false FROM observed o
 JOIN crawl_frontier f ON f.url=o.page_url AND o.source_id='web:'||f.host
 WHERE f.state='done' AND f.http_status IN (200,304)
 UNION ALL
 SELECT o.page_url,regexp_replace(split_part(o.page_url,'/',3),'^www[.]',''),1,NULL,o.weight,a.request_interval_ms,true
 FROM observed o JOIN sources a ON a.id=o.source_id
 WHERE $4 AND a.enabled AND a.kind IN ('site','sitemap','rss')
 AND coalesce(a.cooldown_until<=now(),true)
 AND a.base_url LIKE 'https://%' AND split_part(o.page_url,'/',3)=split_part(a.base_url,'/',3)
), best AS (
 SELECT DISTINCT ON (url) * FROM matches ORDER BY url,weight DESC,ms DESC
), ranked AS (
 SELECT m.url,m.host,s.lang,m.weight,m.found_links,m.ms,
 row_number() OVER (PARTITION BY m.host ORDER BY m.weight DESC,(m.found_links>0) DESC,m.fetched_at DESC NULLS LAST,m.url) AS n
 FROM best m LEFT JOIN sites s ON s.host=m.host
 WHERE (s.status IN ('ok','pending') AND s.category<>'adult') OR (m.adapter AND s.host IS NULL)
)
SELECT url,host,ms FROM ranked WHERE n<=3 ORDER BY n,weight DESC,(found_links>0) DESC,split_part(lower(lang),'-',1)=$2 DESC NULLS LAST,url LIMIT 64`

// Recovery probes use a fixed path on an approved origin, never a query or
// a previously searched path. No browser or API reads dispatch these probes.
func OriginProbes(ctx context.Context, pool *pgxpool.Pool) []string {
	var pages []string
	var first string
	p, err := loadOriginPolicy(ctx, pool)
	if err != nil {
		return nil
	}
	rows, err := pool.Query(ctx, `SELECT url,host FROM sites WHERE status='ok' AND category<>'adult' AND url LIKE 'https://%' ORDER BY id LIMIT 32`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var raw, host string
		if rows.Scan(&raw, &host) != nil {
			return nil
		}
		if u := crawler.OriginURL(raw, host, p.exclude); u != nil {
			if host == first {
				continue
			}
			first = host
			pages = append(pages, "https://"+u.Host+"/robots.txt")
			if len(pages) == 2 {
				break
			}
		}
	}
	return pages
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
	var urls []*url.URL
	if e.publishers {
		urls, err = publisherRoutes(ctx, c.Pool, kw, p)
	} else {
		rows, queryErr := c.Pool.Query(ctx, originRoutes, query, c.Language, kw, !p.noBuiltin)
		if queryErr != nil {
			return nil, queryErr
		}
		limit := 12
		if !c.Background && c.Plan != nil && len(c.Plan.ForEngine("origin")) == 1 {
			limit = 18
		}
		urls, err = approvedURLs(rows, &p, limit)
	}
	if err != nil {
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
	slots := make(chan struct{}, 6)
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
			if e.publishers {
				results[i].hits = publisherFiles(u, doc, kw)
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

func approvedURLs(rows pgx.Rows, p *originPolicy, limit int) ([]*url.URL, error) {
	defer rows.Close()
	var urls []*url.URL
	seen := map[string]int{}
	for len(urls) < limit && rows.Next() {
		var raw, host string
		var ms int
		if err := rows.Scan(&raw, &host, &ms); err != nil {
			return nil, err
		}
		u := crawler.OriginURL(raw, host, p.exclude)
		if u == nil || seen[host] >= 2 {
			continue
		}
		p.interval = max(p.interval, time.Duration(ms)*time.Millisecond)
		seen[host]++
		urls = append(urls, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return urls, nil
}
