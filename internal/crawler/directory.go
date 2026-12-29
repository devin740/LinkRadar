package crawler

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/linkid"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/jackc/pgx/v5"
)

// Curated public homepages complement the machine-readable feeds. Both
// workers start from DefaultSeeds. An off-site link is a candidate only.
// Automatic sampling requires both verification and a separate opt-in.
//
//go:embed directory_seeds.txt
var directorySeedText string

var siteRoots = strings.Fields(directorySeedText)
var isSiteRoot = func() map[string]bool {
	roots := map[string]bool{}
	for _, raw := range siteRoots {
		roots[raw] = true
	}
	return roots
}()

func (cfg Config) DirectoryEnabled() bool {
	if cfg.Directory != nil {
		return *cfg.Directory
	}
	return !cfg.NoBuiltinSeeds
}

// Directory is leased independently. It is constructed without an ingest callback.
type Directory struct{ *Crawler }

func (*Directory) Capabilities() []string { return []string{"directory"} }
func (d *Directory) Discover(ctx context.Context, env *sources.Env, mode string, _ json.RawMessage) (*sources.Result, error) {
	r := &sources.Result{}
	if mode == "backfill" {
		r.Done = true
		r.ZeroReason = sources.ZeroNoUpdates
		return r, nil
	}
	d.Cfg.Defaults()
	if d.Fetch != nil {
		d.Fetch = d.Fetch.PublicOnly()
	}
	d.exclude = ExcludedHosts(d.Cfg.ExcludeHosts)
	d.robots = map[string]*Robots{}
	d.blocked = map[string]time.Time{}
	err := d.directoryBatch(ctx, env, r)
	if r.Stats.ListPages == 0 && err == nil {
		r.ZeroReason = sources.ZeroNoUpdates
	}
	return r, err
}

type directoryEntry struct {
	Host, URL, Origin string
	Depth             int
}

// Drop paths, queries, credentials and non-standard ports before admission.
// A repository, link or stored queue entry is never a trusted target.
func (c *Crawler) directoryRoot(base *url.URL, raw string) (directoryEntry, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Host == "" {
		return directoryEntry{}, false
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Port() != "" || len(u.Host) > 253 || strings.HasSuffix(u.Host, ".") || !Crawlable(u) {
		return directoryEntry{}, false
	}
	host := HostKey(u)
	if !strings.Contains(host, ".") || c.excluded(host) || c.excluded(strings.ToLower(u.Hostname())) {
		return directoryEntry{}, false
	}
	return directoryEntry{Host: host, URL: HomeURL(u)}, true
}

func (c *Crawler) enqueueDirectory(ctx context.Context, entries []directoryEntry, origin string, priority, room int) error {
	_, err := c.admitDirectory(ctx, entries, origin, priority, room)
	return err
}

func (c *Crawler) admitDirectory(ctx context.Context, entries []directoryEntry, origin string, priority, room int) (int, error) {
	return c.admitSites(ctx, entries, origin, priority, room, false)
}

func (c *Crawler) admitSites(ctx context.Context, entries []directoryEntry, origin string, priority, room int, resourceLead bool) (int, error) {
	if len(entries) == 0 || room <= 0 {
		return 0, nil
	}
	var hosts, urls, refs []string
	for _, e := range entries {
		hosts = append(hosts, e.Host)
		urls = append(urls, e.URL)
		ref := origin
		if priority == 1 && e.Origin != "" {
			ref = e.Origin
		}
		refs = append(refs, ref)
	}
	result, err := c.Pool.Exec(ctx, `INSERT INTO directory_frontier(host,url,origin,priority,resource_lead,depth)
 SELECT h,u,ref,$4::smallint,$7,CASE WHEN $4::smallint=2 THEN least(32767,coalesce((SELECT depth+1 FROM directory_frontier WHERE host=$3),1)) ELSE 0 END FROM unnest($1::text[],$2::text[],$6::text[]) WITH ORDINALITY t(h,u,ref,ord)
 WHERE NOT EXISTS(SELECT FROM directory_frontier d WHERE d.host=h)
 AND NOT EXISTS(SELECT FROM sites s WHERE s.host=h AND s.status IN ('hidden','blocked'))
 ORDER BY ord LIMIT $5 ON CONFLICT DO NOTHING`, hosts, urls, origin, priority, room, refs, resourceLead)
	return int(result.RowsAffected()), err
}

func (c *Crawler) directoryRoots(ctx context.Context, room int) error {
	add := func(raw []string, origin string, priority int) error {
		var entries []directoryEntry
		var roots []string
		seen := map[string]bool{}
		for _, r := range raw {
			if e, ok := c.directoryRoot(nil, r); ok && !seen[e.Host] {
				seen[e.Host] = true
				entries = append(entries, e)
				roots = append(roots, e.Host)
			}
		}
		// A reviewed root may already be queued via a longer path. Retain its
		// original provenance and backoff, but let it start at depth zero.
		if _, err := c.Pool.Exec(ctx, `UPDATE directory_frontier SET priority=$2,depth=0 WHERE host=ANY($1) AND priority<$2`, roots, priority); err != nil {
			return err
		}
		n, err := c.admitDirectory(ctx, entries, origin, priority, room)
		room -= n
		return err
	}
	if err := add(c.Cfg.DirectorySeeds, "directory-custom", 4); err != nil {
		return err
	}
	if !c.Cfg.NoBuiltinSeeds {
		if err := add(DefaultSeeds, "directory", 3); err != nil {
			return err
		}
	}
	if c.Cfg.AutoCrawl && !c.Cfg.NoCross && room > 0 {
		n, err := c.resumeKnownSites(ctx, min(128, max(1, room/4)))
		if err != nil {
			return err
		}
		room -= n
	}
	if c.Cfg.NoProjects || room <= 0 {
		return nil
	}
	// Advance through the indexed projects, without re-scanning the entire table each run.
	rows, err := c.Pool.Query(ctx, `SELECT id,homepage FROM repos WHERE id>(SELECT repo_id FROM directory_progress) AND NOT is_fork AND NOT archived AND homepage LIKE 'http%' ORDER BY id LIMIT $1`, min(500, max(1, room/3)))
	if err != nil {
		return err
	}
	defer rows.Close()
	var links []directoryEntry
	var last int64
	for rows.Next() {
		var link string
		if err := rows.Scan(&last, &link); err != nil {
			return err
		}
		if e, ok := c.directoryRoot(nil, link); ok {
			e.Origin = fmt.Sprintf("project:%d", last)
			links = append(links, e)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := c.admitDirectory(ctx, links, "project", 1, room); err != nil {
		return err
	}
	_, err = c.Pool.Exec(ctx, `UPDATE directory_progress SET repo_id=$1`, last)
	return err
}

func (c *Crawler) directoryBatch(ctx context.Context, env *sources.Env, r *sources.Result) error {
	if c.Classify.Version() == "" {
		if err := c.Classify.Load(ctx, c.Pool); err != nil {
			return err
		}
	}
	var queued int
	if err := c.Pool.QueryRow(ctx, `SELECT count(*) FROM directory_frontier WHERE checked_at IS NULL`).Scan(&queued); err != nil {
		return err
	}
	if queued < c.Cfg.QueueCap {
		if err := c.directoryRoots(ctx, c.Cfg.QueueCap-queued); err != nil {
			return err
		}
	}
	pages := min(4, max(1, c.Cfg.SitePages), max(1, env.Source.PageBudget))
	budget := min(500, max(1, env.Source.PageBudget/pages))
	var custom []string
	for _, raw := range c.Cfg.DirectorySeeds {
		if e, ok := c.directoryRoot(nil, raw); ok {
			custom = append(custom, e.Host)
		}
	}
	// A lead found deep in an archive need not wait behind the whole
	// directory backlog. Interleave it with ordinary and project roots.
	rows, err := c.Pool.Query(ctx, `SELECT host,url,origin,depth FROM (
 (SELECT host,url,origin,depth,priority,next_at,1 AS lane FROM directory_frontier
 WHERE next_at<=now() AND ((priority=4 AND host=ANY($2::text[])) OR (priority=3 AND NOT $3)
 OR (priority=2 AND NOT $4 AND depth<=$5 AND (NOT resource_lead OR checked_at IS NOT NULL)))
 ORDER BY priority DESC,next_at,host LIMIT $1)
 UNION ALL (SELECT host,url,origin,depth,priority,next_at,2 FROM directory_frontier
 WHERE next_at<=now() AND priority=1 AND NOT $6 ORDER BY next_at,host LIMIT $1)
 UNION ALL (SELECT host,url,origin,depth,priority,next_at,3 FROM directory_frontier
 WHERE next_at<=now() AND priority=2 AND NOT $4 AND depth<=$5 AND resource_lead AND checked_at IS NULL AND $7
 ORDER BY next_at,host LIMIT $1)) q
 ORDER BY (row_number() OVER(PARTITION BY lane ORDER BY priority DESC,next_at,host)-1)*lane,
 priority DESC,next_at,host LIMIT $1`, budget, custom, c.Cfg.NoBuiltinSeeds, c.Cfg.NoCross, c.Cfg.crossLimit(), c.Cfg.NoProjects, c.Cfg.AutoCrawl)
	if err != nil {
		return err
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[directoryEntry])
	if err != nil {
		return err
	}
	if len(batch) == 0 {
		return nil
	}
	workers := max(1, min(24, env.Source.MaxConcurrency))
	pace := newPace(workers, c.CPUPercent)
	run, cancel := context.WithTimeout(ctx, 42*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var active atomic.Int64
	attempts := 0
	var st runStats
	var once sync.Once
	var firstErr error
	iv := max(time.Second, env.Source.RequestInterval())
	if err := c.Pool.QueryRow(ctx, `SELECT count(*) FROM directory_frontier WHERE checked_at IS NULL`).Scan(&queued); err != nil {
		return err
	}
	room := max(0, c.Cfg.QueueCap-queued)
	if c.Cfg.AutoCrawl && !c.Cfg.NoCross {
		room -= room / 4 // The separately leased resource crawler shares this queue.
	}
	for attemptsIndex, e := range batch {
		for run.Err() == nil {
			pace.refresh(run, time.Now())
			slots, spacing := pace.limits()
			if active.Load() < int64(slots) {
				sleepCtx(run, spacing)
				break
			}
			sleepCtx(run, 50*time.Millisecond)
		}
		if run.Err() != nil {
			break
		}
		attempts++
		active.Add(1)
		wg.Go(func() {
			defer active.Add(-1)
			perHost := min(c.Cfg.NewHostsPerPage, room/len(batch))
			if perHost == 0 && attemptsIndex < room {
				perHost = 1
			}
			defer c.trackSite(run, "directory", e.URL)()
			reason, err := c.directoryVisit(run, e, iv, &st, perHost, pages)
			if err == nil && ctx.Err() == nil {
				if reason != "" && reason != "robots" && reason != "excluded" && reason != "blocked" && reason != "duplicate" && reason != "noindex" && reason != "quality" {
					st.failed.Add(1)
				}
				_, err = c.Pool.Exec(ctx, `WITH visit AS (
 UPDATE directory_frontier SET failures=CASE WHEN $2='' THEN 0 ELSE least(8,failures+1) END,
 checked_at=now(),reason=$2,fetched_at=CASE WHEN $2='' THEN now() ELSE fetched_at END,
 next_at=now()+CASE WHEN $2='' THEN $3::int*interval '1 hour' ELSE interval '6 hours'*(1<<least(failures,6)) END
 WHERE host=$1 RETURNING host,failures)
 UPDATE sites s SET status='unreachable',error=$2 FROM visit v WHERE s.host=v.host AND v.failures>=5 AND s.status='ok'
 AND s.resource_pages=0 AND NOT ('status'=ANY(s.manual_locks)) AND $2 IN ('http','unavailable','quality','noindex')`, e.Host, reason, c.Cfg.RecrawlHours)
			}
			if err != nil && (run.Err() == nil || reason != "") {
				once.Do(func() { firstErr = err })
			}
		})
	}
	wg.Wait()
	r.Stats.Requests += int(st.requests.Load())
	r.Stats.ListPages += int(st.pages.Load())
	r.Stats.Candidates = int(st.verified.Load())
	r.Stats.NewItems = int(st.newSites.Load())
	r.Stats.DetailErrors = int(st.failed.Load())
	r.Stats.Skipped = max(0, attempts-r.Stats.Candidates-r.Stats.DetailErrors)
	r.Notes = append(r.Notes, fmt.Sprintf("网站检查 %d，收录或更新 %d，读取页面 %d，失败或跳过 %d", attempts, r.Stats.Candidates, r.Stats.ListPages, attempts-r.Stats.Candidates))
	return firstErr
}

var lowQuality = regexp.MustCompile(`(?i)domain (?:is )?for sale|buy this domain|parked (?:domain|page)|sedo parking|域名(?:出售|停放)|verify you are human|just a moment[.…]|access denied|captcha challenge|default nginx|index of /$`)
var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func directoryQuality(m pageMeta, doc *goquery.Document) int {
	if placeholderKind(m.Title) != "" || (m.Title == "" && m.SiteName == "") || lowQuality.MatchString(m.Title+" "+m.Description) || doc.Find("meta[http-equiv='refresh'],meta[http-equiv='Refresh']").Length() > 0 {
		return 0
	}
	n := doc.Find("a[href]").Length()
	if len([]rune(m.Text)) < 25 && n < 3 {
		return 0
	}
	score := 30
	if len([]rune(m.Text)) >= 80 {
		score += 25
	}
	if len([]rune(m.Description)) >= 15 {
		score += 20
	}
	if n >= 3 {
		score += 15
	}
	if m.Lang != "" && m.Lang != "und" {
		score += 10
	}
	return score
}

type directoryLinks struct {
	hosts, projects, pages []string
	links                  []directoryEntry
	seen                   map[string]bool
	best                   string
	score                  int
	targets                []pageTarget
}

func (out *directoryLinks) signal(u *url.URL, score int) {
	if score <= out.score || u.RawQuery != "" || u.User != nil || u.RawPath != "" {
		return
	}
	if samplePage(HomeURL(u), u.Path) != HomeURL(u) || u.Path == "/" {
		out.best = u.Path
		out.score = score
	}
}

func avoidLink(a *goquery.Selection) bool {
	for _, token := range strings.Fields(strings.ToLower(a.AttrOr("rel", ""))) {
		if token == "nofollow" || token == "sponsored" || token == "ugc" {
			return true
		}
	}
	return false
}

func (c *Crawler) directoryLinks(doc *goquery.Document, base *url.URL, e directoryEntry, out *directoryLinks) {
	doc.Find("a[href]").EachWithBreak(func(i int, a *goquery.Selection) bool {
		if i >= 1500 {
			return false
		}
		if avoidLink(a) {
			return true
		}
		raw := a.AttrOr("href", "")
		if len(raw) > 1024 {
			return true
		}
		u, err := base.Parse(raw)
		if err != nil || u.User != nil || u.Port() != "" || (u.Scheme != "http" && u.Scheme != "https") || c.excluded(u.Hostname()) || c.excluded(HostKey(u)) {
			return true
		}
		if name := repoName(u); name != "" {
			if !c.Cfg.NoRepoLinks && len(out.projects) < 30 && !out.seen[name] {
				out.seen[name] = true
				out.projects = append(out.projects, name)
			}
			return true
		}
		if l, err := linkid.Parse(u.String()); err == nil {
			if l.Provider != linkid.Direct || (u.Host == base.Host && u.Scheme == base.Scheme) {
				out.signal(base, 2)
			}
			return true
		}
		if u.Host == base.Host && u.Scheme == base.Scheme && u.RawQuery == "" && u.Path != "/" {
			if n := Normalize(base, raw); n != "" && !out.seen[n] {
				out.seen[n] = true
				score := linkRelevance(u, a)
				if score >= 5 {
					out.signal(u, 1)
				}
				if len(out.pages) < 64 || score >= 5 && len(out.pages) < 128 {
					out.pages = append(out.pages, n)
					out.targets = append(out.targets, pageTarget{url: n, priority: score})
				}
			}
		} else if !c.Cfg.NoCross && (c.Cfg.AutoContinuous || e.Depth < c.Cfg.MaxDepth) && len(out.links) < 200 {
			if dest, ok := c.directoryRoot(base, raw); ok && dest.Host != e.Host && !out.seen[dest.Host] {
				out.seen[dest.Host] = true
				out.hosts = append(out.hosts, dest.Host)
				out.links = append(out.links, dest)
			}
		}
		return true
	})
}

func (c *Crawler) directoryVisit(ctx context.Context, e directoryEntry, iv time.Duration, st *runStats, room, pages int) (string, error) {
	root, valid := c.directoryRoot(nil, e.URL)
	if !valid || root.Host != e.Host || root.URL != e.URL {
		return "excluded", nil
	}
	u, _ := url.Parse(e.URL)
	var skip bool
	if err := c.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sites WHERE host=$1 AND status IN ('hidden','blocked'))`, e.Host).Scan(&skip); err != nil {
		return "", err
	}
	if skip {
		return "blocked", nil
	}
	rb, err := c.robotsFor(ctx, u, iv, st)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || !rb.Allowed("/") || rb.CrawlDelay > 15*time.Second {
		return "robots", nil
	}
	allowed := func(dest *url.URL) bool {
		return dest.User == nil && dest.Scheme == u.Scheme && dest.Host == u.Host && rb.Allowed(dest.RequestURI()) && !isTrap(dest)
	}
	out := directoryLinks{seen: map[string]bool{e.Host: true, e.URL: true}, pages: []string{e.URL}}
	var id int64
	for i := 0; i < len(out.pages) && i < pages; i++ {
		page, _ := url.Parse(out.pages[i])
		if page == nil || !allowed(page) {
			continue
		}
		st.requests.Add(1)
		resp, err := c.fetchFor(e.Host).Do(ctx, page.String(), fetch.Options{AllowedHosts: []string{u.Hostname()}, Timeout: 10 * time.Second, RequestInterval: max(iv, rb.CrawlDelay), MaxWait: 15 * time.Second, MaxBytes: 2 << 20, RedirectAllowed: allowed})
		if err != nil {
			if ctx.Err() != nil {
				if i == 0 {
					return "", ctx.Err()
				}
				break
			}
			if i == 0 {
				return "unavailable", nil
			}
			continue
		}
		base, err := url.Parse(resp.FinalURL)
		if err != nil || !allowed(base) || resp.Status != 200 || !strings.Contains(strings.ToLower(resp.ContentType), "html") {
			if i == 0 {
				return "http", nil
			}
			continue
		}
		doc, err := goquery.NewDocumentFromReader(bytes.NewReader(resp.Body))
		if err != nil {
			if i == 0 {
				return "parse", nil
			}
			continue
		}
		policy := pageIndexPolicy(doc, resp.Header)
		if noIndex(policy) {
			if i == 0 {
				return "noindex", nil
			}
			continue
		}
		if i == 0 {
			m := readPage(doc)
			quality := directoryQuality(m, doc)
			if quality < max(1, c.Cfg.MinQuality) {
				return "quality", nil
			}
			fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(m.Title+"\n"+m.Description+"\n"+m.Text)))
			var duplicate bool
			if err = c.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM directory_frontier WHERE fingerprint=$1 AND fingerprint<>'' AND host<>$2 AND fetched_at IS NOT NULL)`, fingerprint, e.Host).Scan(&duplicate); err != nil {
				return "", err
			}
			if duplicate {
				return "duplicate", nil
			}
			region := strings.ToUpper(strings.Split(doc.Find("meta[name='geo.region']").AttrOr("content", ""), "-")[0])
			if !countryCode.MatchString(region) {
				region = ""
			}
			m.Text = ""
			m.Description = cut(m.Description, 180)
			if strings.Contains(policy, "nosnippet") {
				m.Description = ""
			}
			if icon, err := base.Parse(m.Icon); m.Icon != "" && err == nil && icon.Host == u.Host && icon.Scheme == "https" && icon.User == nil && icon.RawQuery == "" {
				m.Icon = icon.String()
			} else {
				m.Icon = ""
			}
			var added bool
			id, added, err = c.ensureSite(ctx, u, e.Origin)
			if err != nil {
				return "", err
			}
			site, err := c.siteByID(ctx, id)
			if err != nil {
				return "", err
			}
			if err = c.updateSite(ctx, &site, item{Host: e.Host, SiteID: id, IsHome: true}, m, 200); err != nil {
				return "", err
			}
			if _, err = c.Pool.Exec(ctx, `UPDATE directory_frontier SET quality=$2,fingerprint=$3,region=$4 WHERE host=$1`, e.Host, quality, fingerprint, region); err != nil {
				return "", err
			}
			if added {
				st.newSites.Add(1)
			}
			st.verified.Add(1)
		}
		st.pages.Add(1)
		if _, err = c.Pool.Exec(ctx, `UPDATE sites SET pages_crawled=pages_crawled+1,last_crawled_at=now() WHERE id=$1`, id); err != nil {
			return "", err
		}
		if i > 0 && ctx.Err() != nil {
			break
		}
		out.seen[base.String()] = true
		if !strings.Contains(policy, "nofollow") {
			c.directoryLinks(doc, base, e, &out)
			if i == 0 && len(out.targets) > 0 {
				// Spend scarce directory visits on download/catalogue pages first.
				sort.SliceStable(out.targets, func(i, j int) bool { return out.targets[i].priority > out.targets[j].priority })
				for j, t := range out.targets {
					out.pages[j+1] = t.url
				}
			}
			if out.score > 0 {
				if _, err = c.Pool.Exec(ctx, `UPDATE directory_frontier SET resource_signal=$2,resource_path=$3,
 probe_due=CASE WHEN resource_signal<$2 OR resource_path<>$3 THEN least(probe_due,now()) ELSE probe_due END
 WHERE host=$1`, e.Host, out.score, out.best); err != nil {
					return "", err
				}
			}
		}
		// Commit new leads before an optional internal visit can time out.
		richHome := i == 0 && len(out.links) >= 8 && len(out.projects) > 0
		if len(out.projects) > 0 {
			if err := c.queueRepos(ctx, e.Host, out.projects); err != nil {
				return "", err
			}
			out.projects = nil
		}
		if room > 0 && len(out.links) > 0 {
			n, admitErr := c.admitDirectory(ctx, out.links, e.Host, 2, room)
			if admitErr != nil {
				return "", admitErr
			}
			room -= n
			out.links = nil
		}
		if richHome {
			break
		}
	}
	if id != 0 && ctx.Err() != nil {
		return "", nil
	}
	if id == 0 {
		return "excluded", nil
	}
	_, err = c.Pool.Exec(ctx, `WITH added AS (INSERT INTO site_links(from_site,to_site)
 SELECT $1::bigint,id FROM sites WHERE host=ANY($2) AND id<>$1 AND status='ok'
 UNION ALL SELECT id,$1::bigint FROM sites WHERE host=$3 AND id<>$1 AND status='ok'
 ON CONFLICT DO NOTHING RETURNING to_site)
 UPDATE sites SET inbound=inbound+1 WHERE id IN(SELECT to_site FROM added)`, id, out.hosts, e.Origin)
	return "", err
}

// Re-verify previously indexed sites that predate the directory queue. Never
// use an imported URL as a resource grant, or revive removed manual seeds.
func (c *Crawler) resumeKnownSites(ctx context.Context, room int) (int, error) {
	var last int64
	rows, err := c.Pool.Query(ctx, `SELECT s.id,s.url FROM sites s WHERE s.id>(SELECT site_id FROM directory_progress)
 AND s.status='ok' AND s.discovered_from<>'seed' AND s.category<>'adult'
 AND NOT EXISTS (SELECT 1 FROM directory_frontier d WHERE d.host=s.host) ORDER BY s.id LIMIT $1`, room)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var entries []directoryEntry
	for rows.Next() {
		var raw string
		if err = rows.Scan(&last, &raw); err != nil {
			return 0, err
		}
		if e, ok := c.directoryRoot(nil, raw); ok {
			entries = append(entries, e)
		}
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	n, err := c.admitDirectory(ctx, entries, "existing", 2, room)
	if err != nil {
		return 0, err
	}
	_, err = c.Pool.Exec(ctx, `UPDATE directory_progress SET site_id=$1`, last)
	return n, err
}
