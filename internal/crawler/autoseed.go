package crawler

import (
	"context"
	"net/url"
)

// Promote sites in bounded batches, including sites collected before this
// release. An existing queued/running URL, robots decision or host cooldown
// must not be overridden by promotion.
func (c *Crawler) autoSeeds(ctx context.Context, slots int) (int, error) {
	if _, err := c.Pool.Exec(ctx, `UPDATE sites SET auto_seed_at=now(),next_crawl_at=least(next_crawl_at,now())
 WHERE id IN (SELECT id FROM sites WHERE status='ok' AND discovered_from<>'seed' AND auto_seed_at IS NULL
 AND NOT EXISTS(SELECT FROM directory_frontier d WHERE d.host=sites.host AND sites.resource_pages=0)
 AND (category IN ('resource','res-netdisk','res-bt','res-search','res-soft') OR resource_links>=10)
 ORDER BY resource_links DESC,id LIMIT 500)`); err != nil {
		return 0, err
	}
	if slots <= 0 {
		return 0, nil
	}
	rows, err := c.Pool.Query(ctx, `SELECT s.id,s.url FROM sites s WHERE s.auto_seed_at IS NOT NULL AND s.status='ok'
 AND s.next_crawl_at<=now() AND s.host<>ALL(coalesce($1::text[],ARRAY[]::text[])) AND NOT EXISTS(SELECT FROM crawl_frontier f WHERE f.url=s.url
 AND (f.state IN('running','queued') OR f.next_at>now()))
 ORDER BY s.next_crawl_at,s.id LIMIT 256`, c.exclude)
	if err != nil {
		return 0, err
	}
	type seed struct {
		id  int64
		raw string
	}
	var seeds []seed
	for rows.Next() {
		var s seed
		if err = rows.Scan(&s.id, &s.raw); err != nil {
			rows.Close()
			return 0, err
		}
		seeds = append(seeds, s)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	var added int
	for _, s := range seeds {
		if added >= min(96, slots) {
			break
		}
		u, err := url.Parse(s.raw)
		if err != nil || u.Host == "" || Normalize(nil, s.raw) == "" || !c.crawlable(u) || c.excluded(HostKey(u)) || c.excluded(u.Hostname()) {
			continue
		}
		tag, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier(url,host,site_id,depth,priority,is_home)
 VALUES($1,$2,$3,0,104,true) ON CONFLICT(url) DO UPDATE SET state='queued',priority=104,lease_until=NULL,next_at=now()
 WHERE crawl_frontier.state IN ('done','failed','skipped') AND crawl_frontier.next_at<=now()`, s.raw, HostKey(u), s.id)
		if err != nil {
			return added, err
		}
		added += int(tag.RowsAffected())
	}
	return added, nil
}
