package crawler

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func (c *Crawler) cooling() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.blocked) > 0
}

// A fixed share of turns goes to unseen domains and to old lower-priority
// links. Unused slots immediately fall back to the priority queue.
func (c *Crawler) claim(ctx context.Context, turn int64) (item, bool, error) {
	var exclude []string
	c.mu.Lock()
	for host, until := range c.blocked {
		if time.Now().Before(until) {
			exclude = append(exclude, host)
		} else {
			delete(c.blocked, host)
		}
	}
	c.mu.Unlock()
	const start = `UPDATE crawl_frontier SET state='running', lease_until=now() + interval '5 minutes', attempts=attempts+1
        WHERE url=(SELECT url FROM crawl_frontier WHERE state='queued' AND next_at<=now()
        AND host NOT IN (SELECT host FROM crawl_frontier WHERE state='running')
        AND host NOT IN (SELECT unnest($1::text[])) AND ($2::text[] IS NULL OR host=ANY($2))
        AND automatic=(host=ANY(coalesce($3::text[],ARRAY[]::text[]))) `
	const end = ` LIMIT 1 FOR UPDATE SKIP LOCKED)
        RETURNING url,host,coalesce(site_id,0),depth,priority,is_home,attempts`
	const regular = start + " AND priority<>110 "
	const normal = " ORDER BY priority DESC,next_at"
	lanes := []string{normal}
	// If ranking timed out on a cold database, high-priority seed home
	// pages can occupy every slot. Use the existing exploration index to
	// keep detail pages moving, after any available ranked reservations.
	if c.rankingUnavailable && turn%2 == 0 {
		lanes = []string{" AND NOT is_home AND priority<70 ORDER BY next_at", normal}
	}
	switch turn % 8 {
	case 1:
		lanes = []string{" AND is_home AND fetched_at IS NULL" + normal, normal}
	case 3:
		lanes = []string{" AND NOT is_home AND priority<70 ORDER BY next_at", normal}
	}
	var it item
	// Fresh operator entries get the first turn and every fourth turn.
	if turn%4 == 0 && c.allowedOrigins != nil {
		err := c.Pool.QueryRow(ctx, start+" AND priority=110 AND depth=0 AND url=ANY($4) ORDER BY next_at"+end, exclude, c.allowedDomains, c.autoHosts, c.Cfg.CustomSeeds()).Scan(&it.URL, &it.Host, &it.SiteID, &it.Depth, &it.Priority, &it.IsHome, &it.Attempts)
		if err == nil {
			c.queueSize.Add(-1)
			return it, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return it, false, err
		}
	}
	// Four language turns, an English turn and one yield turn. New
	// domains and older pages keep their slots. Reservations never
	// bypass the running-host check or block the normal queue.
	if turn%8 != 1 && turn%8 != 3 {
		local := turn%8 != 2
		lane, condition := &c.productive, " AND NOT is_home AND fetched_at IS NULL"
		if local {
			lane, condition = &c.localized, ""
			// Rotate one out of every sixteen opportunities across other
			// languages. With no eligible host use the normal preference.
			if turn%16 == 13 && len(c.global.batches) > 0 {
				lane = &c.global
			} else if turn%8 == 6 && c.Cfg.PreferredLanguage != "en" {
				lane = &c.english
			}
		}
		var host, raw string
		if turn%8 == 0 || turn%8 == 4 {
			host, raw = c.proven.next(exclude)
		}
		// A multilingual host may have already been leased by another
		// rotation. Try a different host once before giving up the turn.
		for attempt := 0; attempt < 2; attempt++ {
			if raw == "" {
				host, raw = lane.next(exclude)
			}
			if raw == "" {
				break
			}
			err := c.Pool.QueryRow(ctx, regular+` AND host=$4 AND url=$5 `+condition+end, exclude, c.allowedDomains, c.autoHosts, host, raw).Scan(&it.URL, &it.Host, &it.SiteID, &it.Depth, &it.Priority, &it.IsHome, &it.Attempts)
			if err == nil {
				it.GlobalTurn = lane == &c.global
				it.Productive, it.Localized = !local, local && !it.GlobalTurn
				it.EnglishTurn = it.Localized && (lane == &c.english || c.Cfg.PreferredLanguage == "en")
				c.queueSize.Add(-1)
				return it, true, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return it, false, err
			}
			raw = ""
		}
	}
	for _, lane := range lanes {
		err := c.Pool.QueryRow(ctx, regular+lane+end, exclude, c.allowedDomains, c.autoHosts).Scan(&it.URL, &it.Host, &it.SiteID, &it.Depth, &it.Priority, &it.IsHome, &it.Attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return it, false, err
		}
		c.queueSize.Add(-1)
		return it, true, nil
	}
	return it, false, nil
}

// Reserve a small share for new home pages and productive sites when the
// frontier is nearly full. Low-yield navigation can otherwise consume every
// slot just freed by a worker.
func (c *Crawler) freeSlots(priority bool) int {
	limit := c.Cfg.QueueCap
	if !priority {
		limit -= min(limit/20, 1000)
	}
	return max(0, limit-int(c.queueSize.Load()))
}

// Keep a small admission window for the next seed batch. Otherwise a
// single large sitemap can reclaim every slot before the next prepare.
func (c *Crawler) followSlots(priority bool) int {
	if !priority {
		return c.freeSlots(false)
	}
	return max(0, c.freeSlots(true)-min(512, c.Cfg.QueueCap/100))
}

// A pending site might have been discovered while the queue was full or
// from a non-home seed. Supply a small, bounded backlog of missing home pages.
func (c *Crawler) recoverHomes(ctx context.Context) error {
	_, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier (url,host,site_id,depth,priority,is_home)
        SELECT s.url,s.host,s.id,0,least(85,58+s.inbound),true FROM sites s
        WHERE s.status='pending' AND NOT EXISTS (SELECT 1 FROM crawl_frontier f WHERE f.url=s.url)
        ORDER BY s.inbound DESC,s.first_seen_at
        LIMIT greatest(0,least(
        $2::int - (SELECT count(*) FROM crawl_frontier WHERE state='queued'),
        $1::int - (SELECT count(*) FROM crawl_frontier WHERE state='queued' AND is_home AND fetched_at IS NULL)))
        ON CONFLICT DO NOTHING`, min(1000, max(1, c.Cfg.QueueCap/20)), c.Cfg.QueueCap)
	return err
}

// Keep the longest outstanding delay if more than one request failed.
func (c *Crawler) coolHost(host string, d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blocked == nil {
		c.blocked = make(map[string]time.Time)
	}
	if until := time.Now().Add(d); until.After(c.blocked[host]) {
		c.blocked[host] = until
	}
}

// Delay the host once in memory instead of rewriting every queued page
// (sometimes tens of thousands of rows) each time its throttle is hit.
func (c *Crawler) deferHost(ctx context.Context, it item, d time.Duration) {
	d = max(d, time.Second)
	c.coolHost(it.Host, d)
	_, _ = c.Pool.Exec(ctx, `UPDATE crawl_frontier SET state='queued', lease_until=NULL, attempts=greatest(attempts-1,0),
        next_at=now()+$2*interval '1 millisecond' WHERE url=$1`, it.URL, d.Milliseconds())
	c.queueSize.Add(1)
}

// Browser capacity belongs to this instance, not the remote site. Defer
// just the shell, preserving the retry budget and all other host work.
func (c *Crawler) deferBrowser(ctx context.Context, it item) error {
	tag, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier SET state='queued',lease_until=NULL,
		attempts=greatest(attempts-1,0),next_at=now()+interval '5 minutes',
		etag='',last_modified=''
		WHERE url=$1 AND state='running'`, it.URL)
	if err == nil {
		c.queueSize.Add(tag.RowsAffected())
	}
	return err
}
