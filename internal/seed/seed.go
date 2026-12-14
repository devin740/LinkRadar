// Package seed inserts built-in source definitions if they do not exist yet. Existing rows
// (and admin edits to them) are never modified.
package seed

import (
	"context"
	"encoding/json"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/netsearch"

	"github.com/jackc/pgx/v5/pgxpool"
)

type src struct {
	ID, Kind, Name, BaseURL string
	Caps                    []string
	Config                  any
	Enabled, Backfill       bool
	Interval, BackfillInt   int
	ReqMS, Pages, Items     int
	Timeout, Cooldown       int
	Concurrency             int
}

func defaults() []src {
	out := []src{
		{ID: "dygang", Kind: "site", Name: "电影港 dygang.tv", BaseURL: "https://www.dygang.tv", Caps: []string{"latest", "category", "backfill", "detail"},
			Config: map[string]any{"profile": "dygang", "refresh_hours": 72}, Enabled: true, Backfill: true, Interval: 1800, BackfillInt: 120, ReqMS: 2000, Pages: 5, Items: 60, Timeout: 20, Cooldown: 1800},
		{ID: "xb6v", Kind: "site", Name: "新版6v电影 xb6v.com", BaseURL: "https://www.xb6v.com", Caps: []string{"latest", "category", "backfill", "detail"},
			Config: map[string]any{"profile": "xb6v", "refresh_hours": 72}, Enabled: true, Backfill: true, Interval: 1800, BackfillInt: 120, ReqMS: 2000, Pages: 5, Items: 60, Timeout: 20, Cooldown: 1800},
		{ID: "sm3", Kind: "site", Name: "久久看剧 sm3.cc（短剧）", BaseURL: "https://sm3.cc", Caps: []string{"latest", "backfill"},
			Config: map[string]any{"profile": "sm3", "refresh_hours": 24}, Enabled: true, Backfill: true, Interval: 3600, BackfillInt: 7200, ReqMS: 5000, Pages: 1, Items: 0, Timeout: 30, Cooldown: 3600},
		{ID: "488run", Kind: "sitemap", Name: "488绿站 488.run（软件）", BaseURL: "https://488.run", Caps: []string{"sitemap", "latest", "backfill", "detail"},
			Config: map[string]any{"sitemap_url": "https://488.run/sitemap.xml", "url_pattern": `^https://488\.run/safe/[0-9a-f]+\.html$`, "title_selector": "h1.tit",
				"content_selector": "#article-body, #article-down", "title_strip": []string{" - 488绿站"}, "category_hint": "软件", "hosts": []string{"488.run"}, "overlap_hours": 24},
			Enabled: true, Backfill: true, Interval: 7200, BackfillInt: 120, ReqMS: 4000, Pages: 10, Items: 60, Timeout: 30, Cooldown: 1800},
		{ID: "nyaa-rss", Kind: "rss", Name: "Nyaa RSS（磁力，默认关闭）", BaseURL: "https://nyaa.si", Caps: []string{"rss", "latest"},
			Config: map[string]any{"feed_url": "https://nyaa.si/?page=rss", "hosts": []string{"nyaa.si"}, "category_hint": "动漫"}, Enabled: false, Interval: 1800, ReqMS: 5000, Pages: 1, Items: 0, Timeout: 30, Cooldown: 3600},
		// keyword harvesting through the aggregate search (topics: extra operator keywords)
		{ID: "netsearch", Kind: "netsearch", Name: "网盘聚合搜索 · 关键词采集", BaseURL: "", Caps: []string{"search", "detail"},
			Config: map[string]any{"topics": []string{}, "topics_per_run": 6}, Enabled: true, Interval: 900, ReqMS: 1000, Pages: 1, Items: 0, Timeout: 60, Cooldown: 1800},
		// whole-web crawler: per-host spacing 3 s, 16 parallel workers, 3000 pages per run
		{ID: "webcrawl", Kind: "webcrawl", Name: "全网爬虫（网站发现 + 资源链接）", BaseURL: "", Caps: []string{"crawl", "discover", "detail", "directory"},
			Config: map[string]any{"seeds": crawler.DefaultSeeds, "exclude_hosts": []string{}}, Enabled: true, Interval: 60, ReqMS: 3000,
			Pages: 3000, Items: 0, Timeout: 15, Cooldown: 300, Concurrency: 32},
	}
	// one source per aggregate-search engine: enabled/disabled, health and runs per website
	for _, e := range netsearch.All() {
		out = append(out, src{ID: netsearch.SourceID(e.ID()), Kind: "search", Name: "网盘搜索 · " + e.Name(), BaseURL: e.Home(),
			Caps: []string{"search"}, Config: map[string]any{}, Enabled: true, Interval: 86400, ReqMS: 400, Pages: 1, Timeout: 30, Cooldown: 1800})
	}
	return out
}

// Sources inserts missing built-in sources.
func Sources(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	n := 0
	for _, s := range defaults() {
		cfg, _ := json.Marshal(s.Config)
		tag, err := pool.Exec(ctx, `INSERT INTO sources (id, kind, name, base_url, capabilities, config, enabled, interval_seconds, backfill_enabled,
				backfill_interval_seconds, request_interval_ms, page_budget, item_budget, timeout_seconds, cooldown_seconds, max_concurrency)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT (id) DO NOTHING`,
			s.ID, s.Kind, s.Name, s.BaseURL, s.Caps, cfg, s.Enabled, s.Interval, s.Backfill, max(s.BackfillInt, 60), s.ReqMS, s.Pages, s.Items, s.Timeout, s.Cooldown, max(s.Concurrency, 1))
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	// GitHub collection starts disabled in its migration; turn it on once for real installs
	// (an operator's later choice, recorded as config.admin_set, is never overridden).
	if _, err := pool.Exec(ctx, `UPDATE sources SET enabled=true, config = config || '{"admin_set":true}'::jsonb
		WHERE id='github' AND last_run_at IS NULL AND NOT (config ? 'admin_set')`); err != nil {
		return n, err
	}
	_, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('site', '{"name":"LinkRadar","tagline":"自动整理的网盘与磁力资源索引","logo":""}') ON CONFLICT DO NOTHING`)
	return n, err
}
