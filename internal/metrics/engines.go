package metrics

import (
	"context"
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/crawler"
	"net/url"
)

// Inventories are disjoint. Software releases are views of the same repo.
type Engine struct {
	Total    int `json:"total"`
	Hour     int `json:"new_1h"`
	Day      int `json:"new_24h"`
	Pending  int `json:"pending"`
	Sources  int `json:"enabled_sources"`
	Runs     int `json:"finished_24h"`
	Success  int `json:"success_24h"`
	Failed   int `json:"failed_24h"`
	Skipped  int `json:"skipped_24h"`
	Errors   int `json:"item_errors_24h"`
	Requests int `json:"requests_1h"`
	Pages    int `json:"pages_1h"`
}
type Engines struct {
	Sites         Engine `json:"sites"`
	Resources     Engine `json:"resources"`
	Code          Engine `json:"code"`
	LinksDay      int    `json:"links_24h"`
	SeedURLs      int    `json:"site_seed_urls"`
	SeedDomains   int    `json:"site_seed_domains"`
	ResourceSeeds int    `json:"resource_seed_urls"`
	DueSites      int    `json:"sites_due"`
}

func engines(ctx context.Context, p inventoryReader, o *Overview) error {
	e := &o.Engines
	e.Code.Total = o.Repositories
	e.Resources.Total = o.Resources - o.Repositories
	e.Resources.Day = o.New24h - e.Code.Day
	var unlisted int
	err := p.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM directory_frontier d WHERE NOT EXISTS(SELECT FROM sites s WHERE s.host=d.host)),
 (SELECT count(*) FROM directory_frontier WHERE next_at<=now()),
 (SELECT count(*) FROM sites WHERE status='ok' AND first_seen_at>$1::timestamptz-interval '24 hours'),
 (SELECT count(*) FROM sites WHERE status='ok' AND first_seen_at>$1-interval '1 hour'),
 (SELECT count(*) FROM resources WHERE status='published' AND created_at>$1-interval '1 hour'),
 (SELECT count(*) FROM repos WHERE NOT is_fork AND first_seen_at>$1-interval '1 hour'),
 (SELECT count(*) FROM repo_discoveries),
 (SELECT count(*) FROM staged_items WHERE state='pending')`, o.GeneratedAt).Scan(&unlisted, &e.DueSites, &e.Sites.Day, &e.Sites.Hour, &e.Resources.Hour, &e.Code.Hour, &e.Code.Pending, &e.Resources.Pending)
	if err != nil {
		return err
	}
	o.DiscoveredSites += unlisted
	o.PendingSites += unlisted
	e.Sites.Total = o.WebSites
	e.Sites.Pending = o.PendingSites
	e.Resources.Pending += max(0, o.CrawlQueue-e.DueSites)
	rows, err := p.Query(ctx, `SELECT id,config || jsonb_build_object('seeds',(SELECT config->'seeds' FROM sources WHERE id='webcrawl')) FROM sources WHERE id IN ('directory','webcrawl') AND enabled`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var cfg crawler.Config
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return err
		}
		if id == "webcrawl" {
			e.ResourceSeeds = len(cfg.AllSeeds())
			continue
		}
		seeds := cfg.AllSeeds()
		urls, domains := map[string]bool{}, map[string]bool{}
		for _, seed := range seeds {
			if u, err := url.Parse(seed); err == nil && u.Host != "" {
				urls[crawler.HomeURL(u)] = true
				domains[crawler.HostKey(u)] = true
			}
		}
		e.SeedURLs = len(urls)
		e.SeedDomains = len(domains)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = p.Query(ctx, `SELECT s.kind,count(distinct s.id) FILTER(WHERE s.enabled),
 count(r.id),count(r.id) FILTER(WHERE r.status IN ('completed','no_updates')),
 count(r.id) FILTER(WHERE r.status IN ('failed','timeout')),
 coalesce(sum((stats->>'skipped_known')::int),0),coalesce(sum((stats->>'detail_errors')::int),0),
 coalesce(sum((stats->>'requests')::int) FILTER(WHERE r.finished_at>now()-interval '1 hour'),0),
 coalesce(sum((stats->>'list_pages')::int+coalesce((stats->>'detail_pages')::int,0)) FILTER(WHERE r.finished_at>now()-interval '1 hour'),0)
 FROM sources s LEFT JOIN crawl_runs r ON s.id=r.source_id AND r.finished_at>now()-interval '24 hours'
 WHERE s.kind IN ('directory','github','webcrawl','site','sitemap','rss','native_dht','bitmagnet','netsearch','metadata') GROUP BY s.kind`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var a Engine
		if err := rows.Scan(&k, &a.Sources, &a.Runs, &a.Success, &a.Failed, &a.Skipped, &a.Errors, &a.Requests, &a.Pages); err != nil {
			return err
		}
		b := &e.Resources
		if k == "directory" {
			b = &e.Sites
		} else if k == "github" {
			b = &e.Code
		}
		b.Sources += a.Sources
		b.Runs += a.Runs
		b.Success += a.Success
		b.Failed += a.Failed
		b.Skipped += a.Skipped
		b.Errors += a.Errors
		b.Requests += a.Requests
		b.Pages += a.Pages
	}
	return rows.Err()
}
