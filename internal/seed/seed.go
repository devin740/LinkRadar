// Package seed inserts built-in source definitions if they do not exist yet. Existing rows
// (and admin edits to them) are never modified.
package seed

import (
	"context"
	"encoding/json"
	"os"
	"strings"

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
		// keyword harvesting through the aggregate search (topics: extra operator keywords)
		{ID: "netsearch", Kind: "netsearch", Name: "LinkRadar · 关键词采集", BaseURL: "", Caps: []string{"search", "detail"},
			Config: map[string]any{"topics": []string{}, "topics_per_run": 6}, Enabled: false, Interval: 900, ReqMS: 1000, Pages: 1, Items: 0, Timeout: 60, Cooldown: 1800},
		{ID: "directory", Kind: "directory", Name: "网站发现", Caps: []string{"directory"}, Enabled: true,
			Config: map[string]any{"site_pages": 2, "max_depth": 4}, Interval: 60, ReqMS: 2000, Pages: 400, Concurrency: 16, Timeout: 15, Cooldown: 300},
		{ID: "webcrawl", Kind: "webcrawl", Name: "网站采集", BaseURL: "", Caps: []string{"crawl", "discover", "detail"},
			Config: map[string]any{"seeds": []string{}, "exclude_hosts": []string{}}, Enabled: true, Interval: 60, ReqMS: 3000,
			Pages: 3000, Items: 0, Timeout: 15, Cooldown: 300, Concurrency: 32},
	}
	if sources.NativeDHTEnabled() {
		out = append(out, src{ID: "native-dht", Kind: "native_dht", Name: "BitTorrent DHT · 原生元数据", Caps: []string{"latest"}, Config: map[string]any{},
			Enabled: false, Interval: 20, ReqMS: 50, Pages: 24, Items: 96, Timeout: 30, Cooldown: 300, Concurrency: 1})
	}
	// The optional local service is never inferred from a crawled URL.
	if strings.TrimSpace(os.Getenv("LR_BITMAGNET_URL")) != "" {
		out = append(out, src{ID: "dht", Kind: "bitmagnet", Name: "Bitmagnet · DHT 元数据", Caps: []string{"sync", "latest", "backfill"}, Config: map[string]any{},
			Enabled: false, Backfill: true, Interval: 180, BackfillInt: 120, ReqMS: 1500, Pages: 4, Items: 200, Timeout: 30, Cooldown: 900})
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
	_, err := pool.Exec(ctx, `WITH first_install AS (INSERT INTO settings (key, value) VALUES ('site', '{"name":"LinkRadar","tagline":"资源雷达，一搜即达","logo":""}') ON CONFLICT DO NOTHING RETURNING key)
 UPDATE sources SET enabled=true
 WHERE id='github' AND EXISTS(SELECT 1 FROM first_install) AND config='{}'::jsonb
 AND NOT EXISTS(SELECT FROM sources WHERE id='webcrawl' AND (NOT enabled OR config @> '{"no_builtin_seeds":true}'))`)
	return n, err
}
