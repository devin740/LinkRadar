// Package seed inserts built-in source definitions if they do not exist yet. Existing rows
// (and admin edits to them) are never modified.
package seed

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sources"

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
		{ID: "netsearch", Kind: "netsearch", Name: "LinkRadar · 关键词采集", BaseURL: "", Caps: []string{"search", "detail"},
			Config: map[string]any{"topics": []string{}, "topics_per_run": 6}, Enabled: true, Interval: 900, ReqMS: 1000, Pages: 1, Items: 0, Timeout: 60, Cooldown: 1800},
		// whole-web crawler: per-host spacing 3 s, 16 parallel workers, 3000 pages per run
		{ID: "webcrawl", Kind: "webcrawl", Name: "全网爬虫（网站发现 + 资源链接）", BaseURL: "", Caps: []string{"crawl", "discover", "detail", "directory"},
			Config: map[string]any{"seeds": []string{}, "exclude_hosts": []string{}}, Enabled: true, Interval: 60, ReqMS: 3000,
			Pages: 3000, Items: 0, Timeout: 15, Cooldown: 300, Concurrency: 32},
	}
	if sources.NativeDHTEnabled() {
		out = append(out, src{ID: "native-dht", Kind: "native_dht", Name: "BitTorrent DHT · 原生元数据", Caps: []string{"latest"}, Config: map[string]any{},
			Enabled: true, Interval: 20, ReqMS: 50, Pages: 24, Items: 96, Timeout: 30, Cooldown: 300, Concurrency: 1})
	}
	// The optional local service is never inferred from a crawled URL.
	if strings.TrimSpace(os.Getenv("LR_BITMAGNET_URL")) != "" {
		out = append(out, src{ID: "dht", Kind: "bitmagnet", Name: "Bitmagnet · DHT 元数据", Caps: []string{"sync", "latest", "backfill"}, Config: map[string]any{},
			Enabled: true, Backfill: true, Interval: 180, BackfillInt: 120, ReqMS: 1500, Pages: 4, Items: 200, Timeout: 30, Cooldown: 900})
	}
	for _, f := range metadata.Feeds {
		timeout := 45
		if f.Full {
			timeout = 210
		}
		out = append(out, src{ID: "meta-" + f.ID, Kind: "metadata", Name: f.Name, BaseURL: f.Endpoint, Caps: []string{"sync"}, Config: map[string]any{}, Enabled: !f.Optional(), Interval: f.Interval, ReqMS: 4000, Pages: 1, Timeout: timeout, Cooldown: 1800})
	}
	// Public indexes are scheduled independently of search traffic.
	for _, id := range []string{"xcili", "dmhy", "tokyotosho", "animetosho"} {
		p, _ := sources.Profile(id)
		out = append(out, src{ID: id, Kind: "site", Name: p.Name, BaseURL: p.BaseURL, Caps: p.Caps,
			Config: sources.SiteConfig{Profile: id, RefreshHours: 720, MaxPagesBackfill: 100}, Enabled: true, Backfill: len(p.BackfillEntries) > 0,
			Interval: 900, BackfillInt: 600, ReqMS: 3000, Pages: 3, Items: 65, Timeout: 20, Cooldown: 1800})
	}
	out = append(out,
		src{ID: "academic-rss", Kind: "rss", Name: "Academic Torrents · 数据集与课程", BaseURL: "https://academictorrents.com", Caps: []string{"rss", "latest"},
			Config: sources.RSSConfig{FeedURL: "https://academictorrents.com/rss.xml"}, Enabled: true, Interval: 7200, ReqMS: 3000, Pages: 1, Timeout: 25, Cooldown: 3600},
		src{ID: "mikan-rss", Kind: "rss", Name: "蜜柑计划 · 最新发布", BaseURL: "https://mikanani.me", Caps: []string{"rss", "latest"},
			Config: sources.RSSConfig{FeedURL: "https://mikanani.me/RSS/Classic", CategoryHint: "动漫"}, Enabled: true, Interval: 900, ReqMS: 3000, Pages: 1, Timeout: 25, Cooldown: 3600},
		src{ID: "melost-map", Kind: "sitemap", Name: "Melost · 网盘文档", BaseURL: "https://www.melost.cn", Caps: []string{"latest", "sitemap", "detail", "backfill"},
			Config:  sources.SitemapConfig{SitemapURL: "https://www.melost.cn/static/sitemap.xml", ChildPrefix: "https://www.melost.cn/static/sitemap/disk-", NewestLast: true, URLPattern: "^https://www[.]melost[.]cn/doc/[a-zA-Z0-9_-]+$", TitleSelector: "h1.doc-title", ContentSelector: "article.resource-box"},
			Enabled: true, Backfill: true, Interval: 3600, BackfillInt: 300, ReqMS: 3000, Pages: 2, Items: 40, Timeout: 25, Cooldown: 3600},
		src{ID: "dyyjpro-map", Kind: "sitemap", Name: "电影云集 · 网盘分享", BaseURL: "https://dyyjpro.com", Caps: []string{"latest", "sitemap", "detail", "backfill"},
			Config:  sources.SitemapConfig{SitemapURL: "https://dyyjpro.com/wp-sitemap.xml", ChildPrefix: "https://dyyjpro.com/wp-sitemap-posts-post-", NewestLast: true, URLPattern: "^https://dyyjpro[.]com/[0-9]+[.]html$", TitleSelector: "h1.post-title", ContentSelector: "article.post-content", CategoryHint: "影视"},
			Enabled: true, Backfill: true, Interval: 3600, BackfillInt: 300, ReqMS: 3000, Pages: 2, Items: 40, Timeout: 25, Cooldown: 3600})
	// one source per aggregate-search engine: enabled/disabled, health and runs per website
	for _, e := range netsearch.All() {
		prefix := "网盘搜索 · "
		if netsearch.International(e.ID()) {
			prefix = "开放资源 · "
		} else if e.ID() == "xcili" || e.ID() == "lemonto" || e.ID() == "nyaa" {
			prefix = "磁力搜索 · "
		}
		out = append(out, src{ID: netsearch.SourceID(e.ID()), Kind: "search", Name: prefix + e.Name(), BaseURL: e.Home(),
			Caps: []string{"search"}, Config: map[string]any{}, Enabled: netsearch.OpenCatalog(e.ID()) || e.ID() == "origin" || e.ID() == "publishers" || e.ID() == "swarm", Interval: 86400, ReqMS: 400, Pages: 1, Timeout: 30, Cooldown: 1800})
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
	_, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('site', '{"name":"LinkRadar","tagline":"全网资源雷达，一搜即达","logo":""}') ON CONFLICT DO NOTHING`)
	return n, err
}
