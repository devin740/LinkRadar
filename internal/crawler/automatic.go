package crawler

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/jackc/pgx/v5"
)

// Directory verification and permission to index a page are separate. This
// snapshot is only used by an explicitly enabled resource run. Recheck it
// before fetching and accepting an automatic page, including after a pause.
type discoveryPolicy struct {
	directory *Crawler
	version   string
	mu        sync.Mutex
	room      int
}

const activeDiscovery = ` FROM sources w JOIN sources d ON d.id='directory' AND d.kind='directory'
 WHERE w.id='webcrawl' AND w.kind='webcrawl' AND d.enabled AND w.enabled
 AND w.config @> '{"auto_crawl":true}' AND NOT w.config @> '{"no_extract":true}'
 AND NOT d.config @> '{"no_cross":true}'`

// Changes to scheduling timestamps and job status do not change permission.
const policyVersion = `jsonb_build_array(w.config-'seeds',d.config-'directory_seeds')::text`

func (c *Crawler) loadDiscoveryPolicy(ctx context.Context) error {
	var cfg, live Config
	var version string
	err := c.Pool.QueryRow(ctx, `SELECT d.config,w.config,`+policyVersion+activeDiscovery).Scan(&cfg, &live, &version)
	if errors.Is(err, pgx.ErrNoRows) || c.Cfg.NoExtract || c.Cfg.NoCross {
		return nil
	}
	if err != nil {
		return err
	}
	cfg.Defaults()
	cfg.AutoContinuous = c.Cfg.AutoContinuous && live.AutoContinuous
	cfg.NoBuiltinSeeds = cfg.NoBuiltinSeeds || live.NoBuiltinSeeds
	exclude := append(ExcludedHosts(cfg.ExcludeHosts), c.exclude...)
	exclude = append(exclude, ExcludedHosts(live.ExcludeHosts)...)
	if live.AutoSites > 0 {
		c.Cfg.AutoSites = min(c.Cfg.AutoSites, live.AutoSites)
	}
	c.auto = &discoveryPolicy{directory: &Crawler{Pool: c.Pool, Cfg: cfg, exclude: exclude}, version: version}
	if c.Fetch != nil {
		c.auto.directory.Fetch = c.Fetch.PublicOnly()
	}
	c.autoOrigins = make(map[string]string)
	return nil
}

func (cfg Config) crossLimit() int {
	if cfg.NoCross {
		return 0
	}
	if cfg.AutoContinuous {
		return 32767 // The recorded hop count saturates, traversal continues.
	}
	return cfg.MaxDepth
}

type pageClient interface {
	Do(context.Context, string, fetch.Options) (*fetch.Response, error)
}

func (c *Crawler) fetchFor(host string) pageClient {
	if c.pageClient != nil {
		return c.pageClient
	}
	if c.isAutomatic(host) {
		return c.auto.directory.Fetch
	}
	return c.Fetch
}

func (c *Crawler) isAutomatic(host string) bool { return c.autoOrigins[host] != "" }

func (c *Crawler) autoAllowed(ctx context.Context, it item) bool {
	var ok bool
	err := c.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+activeDiscovery+`
 AND `+policyVersion+`=$1
 AND EXISTS(SELECT 1 FROM sites s JOIN directory_frontier f ON f.host=s.host
  WHERE s.host=$2 AND s.id=$3 AND s.status='ok' AND f.reason='' AND f.fetched_at IS NOT NULL
    AND f.url=$4 AND f.priority<4 AND s.category<>'adult'))`,
		c.auto.version, it.Host, it.SiteID, c.autoOrigins[it.Host]).Scan(&ok)
	return err == nil && ok
}

// Store at most one internal navigation hint on a verified site. Never carry
// queries, fragments, credentials or a different origin into the page queue.
func samplePage(home, path string) string {
	if path == "" || path == "/" || len(path) > 384 || !strings.HasPrefix(path, "/") ||
		strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#\\%") || strings.Contains(path, "..") {
		return home
	}
	raw := strings.TrimSuffix(home, "/") + path
	if Normalize(nil, raw) != raw {
		return home
	}
	return raw
}

type automaticTarget struct {
	Host, Home, Path string
	SiteID           int64
	Proven           bool
}

// Pick up unfinished sites before opening more. Reserve part of each batch
// for sites without a strong hint so plain homepages get a chance too.
func (c *Crawler) prepareAutomatic(ctx context.Context, pageBudget int) error {
	d := c.auto.directory
	if pageBudget <= 0 {
		pageBudget = 2000
	}
	limit := min(c.Cfg.AutoSites, max(1, pageBudget/2))
	manual := c.allowedDomains
	var queued int64
	if err := c.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM crawl_frontier WHERE automatic AND state='queued'),
	 greatest(0, $1::int-count(*))/4 FROM directory_frontier WHERE checked_at IS NULL`, d.Cfg.QueueCap).Scan(&queued, &c.auto.room); err != nil {
		return err
	}
	c.queueSize.Add(queued)
	const cols = `SELECT d.host,d.url,d.resource_path,s.id,s.resource_pages>0
 FROM directory_frontier d JOIN sites s ON s.host=d.host `
	const eligible = ` WHERE d.fetched_at IS NOT NULL AND d.reason='' AND d.priority>0 AND d.priority<4
 AND s.status='ok' AND s.category<>'adult' AND s.discovered_from<>'seed'
 AND d.quality>=$1 AND d.depth<=$2 AND (d.priority<>1 OR $3) AND (d.priority<>3 OR $4)
 AND NOT d.host=ANY(coalesce($5::text[],'{}')) AND NOT EXISTS(SELECT FROM unnest($6::text[]) x
  WHERE d.host=x OR right(d.host,length(x)+1)='.'||x) `
	query := func(sql string, n int) ([]automaticTarget, error) {
		rows, err := c.Pool.Query(ctx, sql, max(1, d.Cfg.MinQuality), d.Cfg.crossLimit(), !d.Cfg.NoProjects, !d.Cfg.NoBuiltinSeeds && !c.Cfg.NoBuiltinSeeds, manual, d.exclude, n)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[automaticTarget])
	}
	previous, err := query(cols+` JOIN (SELECT host,min(next_at) due FROM crawl_frontier
 WHERE automatic AND state='queued' AND next_at<=now() GROUP BY host) q ON q.host=d.host `+eligible+` ORDER BY q.due,d.host LIMIT $7`, min(256, max(32, pageBudget)))
	if err != nil {
		return err
	}
	admit := func(t automaticTarget) bool {
		entry, ok := d.directoryRoot(nil, t.Home)
		if !ok || entry.Host != t.Host || entry.URL != t.Home || c.isAutomatic(t.Host) {
			return false
		}
		c.autoHosts = append(c.autoHosts, t.Host)
		c.autoOrigins[t.Host] = t.Home
		c.allowedOrigins[strings.TrimSuffix(t.Home, "/")] = true
		return true
	}
	for _, t := range previous {
		admit(t)
	}
	// Keep automatic backlogs bounded on small installations, independently
	// of how many unverified domains are waiting in the directory.
	limit = min(limit, c.freeSlots(true), max(0, 2*pageBudget-int(queued)))
	const due = cols + eligible + ` AND d.probe_due<=now()
 AND NOT EXISTS (SELECT FROM crawl_frontier f WHERE f.host=d.host AND f.automatic AND f.state IN ('queued','running')) `
	var candidates []automaticTarget
	if limit > 0 {
		strong, err := query(due+` AND d.resource_signal>0 ORDER BY d.resource_signal DESC,d.probe_due,d.host LIMIT $7`, limit*2)
		if err != nil {
			return err
		}
		oldest, err := query(due+` ORDER BY d.probe_due,d.host LIMIT $7`, limit*2+8)
		if err != nil {
			return err
		}
		split := min(len(strong), max(1, limit*3/4))
		candidates = append(candidates, strong[:split]...)
		candidates = append(candidates, oldest...)
		candidates = append(candidates, strong[split:]...)
	}
	added := 0
	for _, t := range candidates {
		if added >= limit {
			break
		}
		if !admit(t) {
			continue
		}
		raw := samplePage(t.Home, t.Path)
		hours := c.Cfg.RecrawlHours
		if t.Proven {
			hours = c.Cfg.ResourceRecrawlHours
		}
		var inserted int
		// Do not overwrite a publisher, manual entry, existing lease or cooldown.
		err = c.Pool.QueryRow(ctx, `WITH next AS (
 UPDATE directory_frontier SET probe_due=now()+$5::int*interval '1 hour'
 WHERE host=$1 AND reason='' AND probe_due<=now() RETURNING host),
 work AS (
 INSERT INTO crawl_frontier (url,host,site_id,depth,priority,is_home,automatic)
 SELECT $2,host,$3,0,89,$4,true FROM next
 ON CONFLICT (url) DO UPDATE SET state='queued',next_at=now(),priority=89,lease_until=NULL,attempts=0
 WHERE crawl_frontier.automatic AND crawl_frontier.state IN ('done','failed','skipped')
 AND crawl_frontier.next_at<=now() RETURNING 1)
 SELECT count(*) FROM work`, t.Host, raw, t.SiteID, raw == t.Home, hours).Scan(&inserted)
		if err != nil {
			return err
		}
		added += inserted
		c.queueSize.Add(int64(inserted))
	}
	c.allowedDomains = append(c.allowedDomains, c.autoHosts...)
	return nil
}

// Record actual page visits separately from directory checks. A first hit
// promotes this site for future revisits, without changing the seed editor.
func (c *Crawler) recordAutomatic(ctx context.Context, it item, links int, st *runStats) error {
	if links < 0 {
		return nil
	}
	if _, err := c.Pool.Exec(ctx, `WITH hit AS (
 UPDATE sites SET auto_seed_at=coalesce(auto_seed_at,now()) WHERE id=$1 AND $3::int>0)
 UPDATE directory_frontier SET probed_at=now(),
 probe_due=CASE WHEN probe_due<=now() THEN now()+(CASE WHEN $3>0 THEN $4::int ELSE $5::int END)*interval '1 hour'
 WHEN $3>0 THEN least(probe_due,now()+$4::int*interval '1 hour') ELSE probe_due END
 WHERE host=$2`, it.SiteID, it.Host, links, c.Cfg.ResourceRecrawlHours, c.Cfg.RecrawlHours); err != nil {
		return err
	}
	st.autoPages.Add(1)
	st.autoLinks.Add(int64(links))
	return nil
}

// Hand back hostnames only. The directory worker will perform its own
// robots, quality, duplicate and exclusion checks before any promotion.
func (c *Crawler) offerSites(ctx context.Context, it item, entries []directoryEntry, st *runStats) error {
	if len(entries) == 0 || c.auto == nil {
		return nil
	}
	d := c.auto.directory
	var depth int
	err := c.Pool.QueryRow(ctx, `SELECT coalesce((SELECT depth FROM directory_frontier WHERE host=$1),0)
 WHERE EXISTS(SELECT 1 `+activeDiscovery+` AND `+policyVersion+`=$2)`, it.Host, c.auto.version).Scan(&depth)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !d.Cfg.AutoContinuous && depth >= d.Cfg.MaxDepth {
		return nil
	}
	hosts := make([]string, len(entries))
	for i, e := range entries {
		hosts[i] = e.Host
	}
	// Record known edges too. A second inbound link should not consume
	// the admission budget or inflate counts when the page is revisited.
	if _, err = c.Pool.Exec(ctx, `WITH added AS (INSERT INTO site_links(from_site,to_site)
 SELECT $1::bigint,id FROM sites WHERE host=ANY($2) AND id<>$1 AND status='ok'
 ON CONFLICT DO NOTHING RETURNING to_site)
 UPDATE sites SET inbound=inbound+1 WHERE id IN(SELECT to_site FROM added)`, it.SiteID, hosts); err != nil {
		return err
	}
	// Reserve only the slots being offered. Avoid counting the whole
	// pending directory for every page in a large site.
	c.auto.mu.Lock()
	room := min(len(entries), c.auto.room, d.Cfg.NewHostsPerPage, c.Cfg.NewHostsPerPage)
	c.auto.room -= room
	c.auto.mu.Unlock()
	n, err := d.admitSites(ctx, entries, it.Host, 2, room, true)
	c.auto.mu.Lock()
	c.auto.room += room - n
	c.auto.mu.Unlock()
	st.autoLeads.Add(int64(n))
	return err
}
