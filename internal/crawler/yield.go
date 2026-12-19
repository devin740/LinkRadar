package crawler

import (
	"context"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/devin740/LinkRadar/internal/ingest"
)

// Only a successful commit creates a candidate for attribution. Re-fetches,
// additional mirrors and new occurrences are not newly discovered resources.
type siteOutcome struct {
	attempts, successes, ms, turns int64
	created                        []int64
}

type yieldLog struct {
	mu    sync.Mutex
	sites map[int64]*siteOutcome
}

func (l *yieldLog) observe(it item, elapsed time.Duration, ok bool, results []ingest.ItemResult) {
	if it.SiteID <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sites == nil {
		l.sites = make(map[int64]*siteOutcome)
	}
	s := l.sites[it.SiteID]
	if s == nil {
		s = &siteOutcome{}
		l.sites[it.SiteID] = s
	}
	s.attempts++
	s.ms += elapsed.Milliseconds()
	if ok {
		s.successes++
	}
	if it.Productive || it.Localized {
		s.turns++
	}
	for _, r := range results {
		if r.Status == "created" && r.ResourceID > 0 && !r.Hidden {
			s.created = append(s.created, r.ResourceID)
		}
	}
}

// Flush once, after all workers join. Verify visibility against the committed
// library, including the identity of the originating web site. A stopped run
// can lose ranking evidence but cannot lose or duplicate any library writes.
func (c *Crawler) saveYield(ctx context.Context, log *yieldLog) (int, error) {
	if len(log.sites) == 0 {
		return 0, nil
	}
	var sites, attempts, successes, ms, turns, created []int64
	for id, s := range log.sites {
		sites = append(sites, id)
		attempts = append(attempts, s.attempts)
		successes = append(successes, s.successes)
		ms = append(ms, s.ms)
		turns = append(turns, s.turns)
		created = append(created, s.created...)
	}
	var visible int
	err := c.Pool.QueryRow(ctx, `WITH measures AS (
		SELECT * FROM unnest($1::bigint[],$2::bigint[],$3::bigint[],$4::bigint[],$5::bigint[])
		AS t(site_id,attempts,successes,elapsed_ms,turns)
	), fresh AS MATERIALIZED (
		SELECT r.origin_source,r.id FROM (SELECT DISTINCT unnest($6::bigint[]) AS id) ids
		JOIN resources r USING(id)
		WHERE r.status='published' AND r.category<>'adult' AND r.search_tsv<>''::tsvector
		AND EXISTS (SELECT FROM resource_links l JOIN link_occurrences o ON o.link_id=l.id
			WHERE l.resource_id=r.id AND l.status='active' AND l.check_state<>'invalid' AND o.source_id=r.origin_source)
	), totals AS (
		SELECT origin_source,count(*) AS n FROM fresh GROUP BY 1
	), data AS (
		SELECT m.*, coalesce(f.n,0) n FROM measures m JOIN sites s ON s.id=m.site_id
		LEFT JOIN totals f ON f.origin_source='web:'||s.host
	), saved AS (
		INSERT INTO crawl_site_yield AS y(day,site_id,attempts,successes,elapsed_ms,preferred_turns,new_searchable)
		SELECT (now() AT TIME ZONE 'UTC')::date,site_id,attempts,successes,elapsed_ms,turns,n FROM data
		ORDER BY site_id ON CONFLICT(day,site_id) DO UPDATE SET
		attempts=y.attempts+excluded.attempts, successes=y.successes+excluded.successes,
		elapsed_ms=y.elapsed_ms+excluded.elapsed_ms, preferred_turns=y.preferred_turns+excluded.preferred_turns,
		new_searchable=y.new_searchable+excluded.new_searchable
		RETURNING day,site_id
	), languages AS (
		INSERT INTO crawl_language_yield AS y(day,site_id,code,hits)
		SELECT a.day,a.site_id,k.code,count(DISTINCT f.id)
		FROM fresh f JOIN sites s ON s.host=substr(f.origin_source,5)
		JOIN saved a ON a.site_id=s.id
		JOIN resource_languages l ON l.resource_id=f.id
		CROSS JOIN LATERAL unnest(l.codes) AS k(code)
		WHERE f.origin_source LIKE 'web:%' AND k.code ~ '^[a-z]{2}$'
		GROUP BY 1,2,3 ORDER BY 1,2,3
		ON CONFLICT(code,day,site_id) DO UPDATE SET hits=y.hits+excluded.hits
	), expired AS (
		DELETE FROM crawl_site_yield WHERE day<(now() AT TIME ZONE 'UTC')::date-6
	)
	SELECT coalesce(sum(n),0) FROM data`, sites, attempts, successes, ms, turns, created).Scan(&visible)
	return visible, err
}

type siteBatch struct {
	proven bool
	host   string
	urls   []string
}

// Select work once per run, never aggregate the frontier in the claim loop.
// Use the host/state index and a bounded sample of due, unseen detail pages.
// Results are hints only. Claim rechecks state, due time, host and lease.
func (c *Crawler) productiveSites(ctx context.Context, budget int64) ([]siteBatch, error) {
	limit := max(1, min(32, budget/32))
	rows, err := c.Pool.Query(ctx, `WITH recent AS (
		SELECT site_id, sum(new_searchable)::float8 n, sum(attempts)::float8 a,
		sum(successes)::float8 ok, sum(elapsed_ms)::float8 ms
		FROM crawl_site_yield WHERE day BETWEEN (now() AT TIME ZONE 'UTC')::date-6 AND (now() AT TIME ZONE 'UTC')::date
		GROUP BY site_id HAVING sum(new_searchable)>0
	), known AS (
        SELECT site_id,sum(hits)::float8 AS hits FROM crawl_language_yield
        WHERE code=$1 AND day BETWEEN (now() AT TIME ZONE 'UTC')::date-6 AND (now() AT TIME ZONE 'UTC')::date
        GROUP BY site_id
    ), leaders AS MATERIALIZED (
		SELECT s.id,s.host, (least(n,4*a)/(a+8)) * ((ok+2)/(a+2)) / (1+ms/(5000*a))
			* (1+4*coalesce(hits,0)/(n+8)) AS score
		FROM recent LEFT JOIN known USING(site_id) JOIN sites s ON s.id=site_id
		WHERE s.status IN ('ok','pending') AND a>0
		AND EXISTS(SELECT FROM crawl_frontier q WHERE q.host=s.host AND q.state='queued')
		ORDER BY score DESC,s.id LIMIT 64
	)
	SELECT h.host,p.urls FROM leaders h CROSS JOIN LATERAL (
		SELECT array_agg(url ORDER BY priority DESC,next_at) urls FROM (
			SELECT * FROM (
				SELECT url,priority,next_at FROM crawl_frontier
				WHERE host=h.host AND site_id=h.id AND state='queued' AND NOT is_home
				AND fetched_at IS NULL AND next_at<=now() LIMIT 128
			) sample ORDER BY priority DESC,next_at LIMIT $2
		) best
	) p WHERE p.urls IS NOT NULL ORDER BY h.score DESC,h.id`, c.Cfg.PreferredLanguage, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batches []siteBatch
	for rows.Next() {
		var b siteBatch
		if err := rows.Scan(&b.host, &b.urls); err != nil {
			return nil, err
		}
		b.preferWorkTitles(c.Cfg.PreferredLanguage)
		batches = append(batches, b)
	}
	return batches, rows.Err()
}

// Round robin across hosts. Never hold a lease while waiting for a host.
type siteRotation struct {
	batches  []siteBatch
	position int
}

func (r *siteRotation) next(excluded []string) (string, string) {
	for n := len(r.batches); n > 0; n-- {
		i := r.position % len(r.batches)
		r.position++
		b := &r.batches[i]
		if len(b.urls) == 0 {
			continue
		}
		if slices.Contains(excluded, b.host) {
			continue
		}
		raw := b.urls[0]
		b.urls = b.urls[1:]
		return b.host, raw
	}
	return "", ""
}

// Select from the existing queue only. Language switches affect the next run
// even when a large backlog would otherwise prevent new seeds being admitted.
func (c *Crawler) languageSites(ctx context.Context, budget int64) ([]siteBatch, error) {
	return c.sitesForLanguage(ctx, budget, c.Cfg.PreferredLanguage)
}

func (c *Crawler) sitesForLanguage(ctx context.Context, budget int64, lang string) ([]siteBatch, error) {
	if lang == "" {
		return nil, nil
	}
	hosts := map[string]bool{}
	var paths []string
	for _, raw := range c.Cfg.AllSeeds() {
		u, err := url.Parse(raw)
		if err != nil || seedLanguage(u) != lang {
			continue
		}
		// HostKey groups subdomains for politeness. A localized subdomain
		// (e.g. ja.wikibooks.org) must not promote all other editions.
		key := HostKey(u)
		if hostLanguage(key, "") == lang {
			hosts[key] = true
		} else if n := Normalize(nil, raw); n != "" {
			paths = append(paths, n)
		}
	}
	names := make([]string, 0, len(hosts))
	for h := range hosts {
		names = append(names, h)
	}
	// A multilingual site can deliver more material in the selected language
	// than a local homepage. Sample the recent published index once per run.
	// Bound the input before filtering so a rare language never triggers a
	// walk through the whole library. Shrink one-off hits toward zero.
	rows, err := c.Pool.Query(ctx, `WITH sample AS MATERIALIZED (
        SELECT id,origin_source,category FROM resources
        WHERE status='published' AND created_at>now()-interval '7 days'
        ORDER BY created_at DESC LIMIT 1024
    ), evidence AS MATERIALIZED (
        SELECT substr(r.origin_source,5) host,
            count(*) FILTER(WHERE $1=ANY(l.codes))::float8/(count(*)+8) score
        FROM sample r LEFT JOIN LATERAL (
            SELECT codes FROM resource_languages WHERE resource_id=r.id LIMIT 1
        ) l ON true
        WHERE r.origin_source LIKE 'web:%' AND r.category<>'adult'
        GROUP BY r.origin_source HAVING count(*) FILTER(WHERE $1=ANY(l.codes))>0
    ), history AS MATERIALIZED (
        SELECT y.site_id, sum(y.hits)::float8/(sum(d.new_searchable)+8)
          + least(4.0,sum(y.hits)::float8/(sum(d.attempts)+16))
          + least(1.5,ln(1+sum(y.hits)::float8)/5) AS score
        FROM crawl_language_yield y JOIN crawl_site_yield d USING(day,site_id)
        WHERE y.code=$1 AND y.day BETWEEN (now() AT TIME ZONE 'UTC')::date-6 AND (now() AT TIME ZONE 'UTC')::date
        GROUP BY y.site_id ORDER BY score DESC,y.site_id LIMIT 256
    ), known AS MATERIALIZED (
        SELECT s.id,s.host FROM sites s
        WHERE s.status IN ('ok','pending') AND s.lang NOT IN ('','und')
        AND split_part(lower(replace(s.lang,'_','-')),'-',1)=$1
        ORDER BY (s.resource_pages>0) DESC,s.last_crawled_at DESC NULLS LAST,s.id LIMIT 1536
    ), candidates AS MATERIALIZED (
        SELECT id,host,max(score) score FROM (
            SELECT s.id,s.host,t.score FROM (
                SELECT host,score+2 AS score FROM evidence
                UNION ALL SELECT unnest($2::text[]),1::float8
            ) t CROSS JOIN LATERAL (
                SELECT id,host,lang FROM sites WHERE host=t.host AND status IN ('ok','pending') LIMIT 1
            ) s
            WHERE t.score>2 OR s.lang IN ('','und') OR split_part(lower(replace(s.lang,'_','-')),'-',1)=$1
            UNION ALL SELECT s.id,s.host,h.score+3 FROM history h JOIN sites s ON s.id=h.site_id
            WHERE s.status IN ('ok','pending')
            UNION ALL SELECT id,host,0::float8 FROM known
        ) q GROUP BY id,host
        ORDER BY max(score) DESC,id DESC
    ), selected AS (
		SELECT h.host,x.urls,h.score FROM candidates h CROSS JOIN LATERAL (
			SELECT array_agg(url ORDER BY (fetched_at IS NULL AND NOT is_home) DESC,priority DESC,next_at) urls FROM (
				SELECT * FROM (
					SELECT url,priority,next_at,fetched_at,is_home FROM crawl_frontier
					WHERE host=h.host AND site_id=h.id AND state='queued' AND next_at<=now() LIMIT 96
				) sample ORDER BY (fetched_at IS NULL AND NOT is_home) DESC,priority DESC,next_at LIMIT $3
			) best
		) x WHERE x.urls IS NOT NULL ORDER BY h.score DESC,h.id LIMIT 96
	)
	SELECT f.host,array_agg(f.url ORDER BY f.priority DESC,f.next_at),1.0::float8 AS score FROM crawl_frontier f JOIN sites s ON s.id=f.site_id
	WHERE f.url=ANY($4::text[]) AND f.state='queued' AND f.next_at<=now() AND s.status IN ('ok','pending')
	GROUP BY f.host UNION ALL SELECT * FROM selected ORDER BY score DESC,host`, lang, names, max(1, min(64, budget/12)), paths)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batches []siteBatch
	for rows.Next() {
		var b siteBatch
		var score float64
		if err := rows.Scan(&b.host, &b.urls, &score); err != nil {
			return nil, err
		}
		b.preferWorkTitles(lang)
		b.proven = score > 3
		batches = append(batches, b)
	}
	return batches, rows.Err()
}

// globalSites interleaves recent producers and discovery candidates by
// language. Keep all probes out of the claim loop and bound the work even
// on a large frontier. The normal claim still rechecks eligibility.
func (c *Crawler) globalSites(ctx context.Context) ([]siteBatch, error) {
	rows, err := c.Pool.Query(ctx, `WITH observed AS MATERIALIZED (
 SELECT site_id, code, sum(hits) AS hits FROM crawl_language_yield
 WHERE day BETWEEN (now() AT TIME ZONE 'UTC')::date-6 AND (now() AT TIME ZONE 'UTC')::date
 AND code NOT IN ('en','und','',$1)
 GROUP BY site_id,code ORDER BY hits DESC,site_id,code LIMIT 512
 ), candidate AS (
 SELECT s.id,s.host,o.code,o.hits FROM observed o JOIN sites s ON s.id=o.site_id WHERE s.status='ok'
 UNION ALL
 (SELECT id,host,split_part(lower(replace(lang,'_','-')),'-',1) AS code,0 AS hits FROM sites
 WHERE status IN ('ok','pending') AND lang NOT IN ('','und')
 AND split_part(lower(replace(lang,'_','-')),'-',1) NOT IN ('en','und','',$1)
 ORDER BY last_crawled_at DESC NULLS LAST,id LIMIT 2048)
 ), hosts AS (
 SELECT DISTINCT ON (id) id,host,code,hits FROM candidate WHERE code ~ '^[a-z]{2,3}$'
 ORDER BY id,hits DESC,code
 ), ranked AS (
 SELECT *,row_number() OVER (PARTITION BY code ORDER BY hits DESC,id) AS pos FROM hosts
 ), shortlist AS MATERIALIZED (
 SELECT * FROM ranked ORDER BY pos,code LIMIT 256
 )
 SELECT h.host,x.urls FROM shortlist h CROSS JOIN LATERAL (
 SELECT array_agg(url) AS urls FROM (
 SELECT url FROM crawl_frontier WHERE host=h.host AND site_id=h.id AND state='queued'
 AND NOT is_home AND fetched_at IS NULL AND next_at<=now() LIMIT 8
 ) pending
 ) x WHERE x.urls IS NOT NULL
 ORDER BY row_number() OVER (PARTITION BY h.code ORDER BY h.pos),md5(h.code||floor(extract(epoch FROM now())/900)::text),h.id
 LIMIT 64`, c.Cfg.PreferredLanguage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batches []siteBatch
	for rows.Next() {
		var b siteBatch
		if err := rows.Scan(&b.host, &b.urls); err != nil {
			return nil, err
		}
		batches = append(batches, b)
	}
	return batches, rows.Err()
}
