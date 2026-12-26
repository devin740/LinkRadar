package crawler

import (
	"context"
	"errors"
	"time"

	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const submittedFrom = `FROM crawl_frontier f JOIN sources s ON s.id='webcrawl'
 WHERE f.priority=110 AND f.depth=0 AND f.state='queued' AND f.next_at<=now()
 AND s.enabled AND (s.cooldown_until IS NULL OR s.cooldown_until<=now())
 AND (s.config->'seeds') ? f.url
 AND NOT EXISTS(SELECT 1 FROM crawl_frontier busy WHERE busy.state='running' AND busy.host=f.host)
`

// SubmissionDue checks the partial index before loading crawler rules.
func SubmissionDue(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var due bool
	err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+submittedFrom+`)`).Scan(&due)
	return due, err
}

// RunSubmitted leases only an explicitly submitted first page. The normal run
// may still own its cursor and an older origin list. Both use the same durable
// lease, host throttle, robots, extraction and retry path. Children stay in
// the ordinary frontier, subject to the configured depth and queue budget.
func (c *Crawler) RunSubmitted(ctx context.Context, src sources.Source) (bool, error) {
	if len(c.Cfg.CustomSeeds()) == 0 {
		return false, nil
	}
	if err := c.initSeeds(ctx); err != nil {
		return false, err
	}
	var queued int64
	if err := c.Pool.QueryRow(ctx, `SELECT count(*) FROM crawl_frontier WHERE state='queued' AND host=ANY($1)`, c.allowedDomains).Scan(&queued); err != nil {
		return false, err
	}
	c.queueSize.Store(queued)
	var it item
	err := c.Pool.QueryRow(ctx, `UPDATE crawl_frontier SET state='running',lease_until=now()+interval '5 minutes',attempts=attempts+1
 WHERE url=(SELECT f.url `+submittedFrom+` AND f.url=ANY($1) AND s.config=$2::jsonb
 ORDER BY f.next_at,f.url LIMIT 1 FOR UPDATE OF f)
 RETURNING url,host,coalesce(site_id,0),depth,priority,is_home,attempts`, c.Cfg.CustomSeeds(), src.Config).Scan(&it.URL, &it.Host, &it.SiteID, &it.Depth, &it.Priority, &it.IsHome, &it.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	c.queueSize.Add(-1)
	c.process(ctx, &sources.Env{Source: src}, it, max(time.Second, src.RequestInterval()), &runStats{})
	return true, nil
}
