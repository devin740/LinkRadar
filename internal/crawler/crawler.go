// Package crawler is LinkRadar's whole-web crawler. It is not tied to any particular website:
// starting from seed pages it follows links to new websites, records every website it
// reaches in the website directory (`sites`, classified by rules) and extracts netdisk and
// magnet links from any page it reads into the resource library.
//
// Politeness: robots.txt is honoured (RFC 9309, cached for a day; while it cannot be read the
// site is not crawled), every host has a minimum request spacing shared by all workers
// (fetch.host_throttle, raised to the site's Crawl-delay), 429/Retry-After block the host,
// and bot-challenge pages are recorded as restricted, never worked around.
//
// Budget: ordinary websites are only sampled (home page and a few pages near it, to
// describe and classify them); websites whose titles look like resource sites get a larger
// budget, and websites where resource links were actually found get a large budget, a deeper
// crawl and a frequent revisit of their home and list pages.
package crawler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/idna"

	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/render"
	"github.com/devin740/LinkRadar/internal/sources"
)

// Config is the crawler source's JSON config (sources.config of the "webcrawl" source).
// DesktopLimits keeps an explicit lower operator limit. Higher budgets are
// opt-in on a desktop and never change the server's scheduling policy.
type DesktopLimits struct {
	Pages   int `json:"desktop_pages"`
	Workers int `json:"desktop_workers"`
}

func (l DesktopLimits) Effective(pages, workers int) DesktopLimits {
	if l.Pages < 1 {
		l.Pages = 120
	}
	if l.Workers < 1 {
		l.Workers = 4
	}
	if pages <= 0 {
		pages = 3000
	}
	if workers <= 0 {
		workers = 32
	}
	return DesktopLimits{Pages: min(pages, l.Pages, 3000), Workers: min(workers, l.Workers, 32)}
}

type Config struct {
	AutoCrawl            bool     `json:"auto_crawl"`
	AutoContinuous       bool     `json:"auto_continuous"`
	AutoPublish          bool     `json:"auto_publish"`
	AutoSites            int      `json:"auto_sites"`
	NoCross              bool     `json:"no_cross"`
	NoProjects           bool     `json:"no_projects"`
	NoRepoLinks          bool     `json:"no_repo_links"`
	MinQuality           int      `json:"min_quality"`
	DownloadPaths        []string `json:"download_paths"`
	NoExtract            bool     `json:"no_extract"`
	Directory            *bool    `json:"directory_enabled,omitempty"`
	DirectorySeeds       []string `json:"directory_seeds,omitempty"`
	PreferredLanguage    string   `json:"-"`
	Seeds                []string `json:"seeds"`
	ExcludeHosts         []string `json:"exclude_hosts"`
	SitePages            int      `json:"site_pages"`             // ordinary website: pages sampled (default 8)
	CandidatePages       int      `json:"candidate_pages"`        // looks like a resource site (default 150)
	ResourceSitePages    int      `json:"resource_site_pages"`    // resource links found (default 20000)
	MaxDepth             int      `json:"max_depth"`              // ordinary website (default 1)
	CandidateMaxDepth    int      `json:"candidate_max_depth"`    // default 3
	ResourceMaxDepth     int      `json:"resource_max_depth"`     // default 8
	NewHostsPerPage      int      `json:"new_hosts_per_page"`     // default 40
	RecrawlHours         int      `json:"recrawl_hours"`          // ordinary home page revisit (default 336 = 14 days)
	ResourceRecrawlHours int      `json:"resource_recrawl_hours"` // resource site home/list revisit (default 6)
	QueueCap             int      `json:"queue_cap"`              // queued pages above which only high-value links are added (default 400000)
	RunMinutes           int      `json:"run_minutes"`            // length of one run (default 8)
	IdleSeconds          int      `json:"idle_seconds"`           // a worker stops after this long without due pages (default 30)
	NoRender             bool     `json:"no_render"`              // never use the headless browser
	NoBuiltinSeeds       bool     `json:"no_builtin_seeds"`       // only the configured seeds, not DefaultSeeds
}

// AllSeeds includes reachable starting points without a regional opt-in.
// Ignore the legacy international flag, including previously saved false values.
func (c Config) AllSeeds() []string {
	if c.NoBuiltinSeeds {
		return concat(c.Seeds)
	}
	return concat(c.CustomSeeds(), DefaultSeeds)
}

// Defaults fills unset values.
func (c *Config) Defaults() {
	def := func(p *int, v int) {
		if *p <= 0 {
			*p = v
		}
	}
	def(&c.AutoSites, 24)
	c.AutoSites = min(c.AutoSites, 96)
	def(&c.SitePages, 8)
	def(&c.CandidatePages, 150)
	def(&c.ResourceSitePages, 20000)
	def(&c.MaxDepth, 1)
	def(&c.CandidateMaxDepth, 3)
	def(&c.ResourceMaxDepth, 8)
	def(&c.NewHostsPerPage, 40)
	def(&c.RecrawlHours, 336)
	def(&c.ResourceRecrawlHours, 6)
	def(&c.QueueCap, 400000)
	def(&c.RunMinutes, 8)
	def(&c.IdleSeconds, 30)
}

// Agent is the robots.txt product token the crawler obeys (besides "*").
const Agent = "LinkRadar"

// candidateCategories are website categories whose sites are crawled deeper while no
// resource link has been found yet.
var candidateCategories = map[string]bool{"resource": true, "video": true, "anime": true, "reading": true, "music": true, "game": true,
	"res-netdisk": true, "res-bt": true, "res-soft": true, "res-search": true, "video-online": true, "game-download": true, "read-ebook": true, "read-novel": true,
	"education": true, "edu-course": true, "edu-exam": true, "design-asset": true, "design-font": true, "design-wallpaper": true, "tech-oss": true, "comm-forum": true}

// resourceHint maps a website category to the category label a resource page gets as a hint.
var resourceHint = map[string]string{"video": "影视", "anime": "动漫", "music": "音乐", "reading": "书籍", "game": "游戏", "education": "课程", "edu-course": "课程", "edu-exam": "课程", "res-soft": "软件", "game-download": "游戏", "read-novel": "书籍", "read-ebook": "书籍", "video-online": "影视", "adult": "成人"}

type Crawler struct {
	pageClient     pageClient
	NextDiscovery  time.Time // earliest publisher deadline for stock installations
	allowedOrigins map[string]bool
	allowedDomains []string
	auto           *discoveryPolicy
	autoHosts      []string
	autoOrigins    map[string]string
	CPUPercent     func(context.Context) int
	Pool           *pgxpool.Pool
	Fetch          *fetch.Fetcher
	Ingest         func(ctx context.Context, cands []ingest.Candidate) ([]ingest.ItemResult, error)
	Classify       *SiteClassifier
	Cfg            Config
	// Render, when set, loads pages whose static HTML is an empty JavaScript shell in a
	// headless browser before reading them.
	Render *render.Renderer
	// AllowLocal lets tests crawl 127.0.0.1 test servers (never set in production).
	AllowLocal bool

	mu                                             sync.Mutex
	robots                                         map[string]*Robots
	blocked                                        map[string]time.Time
	latency                                        sync.Map                  // host -> smoothed response time
	boiler                                         map[string]map[string]int // host -> link identity -> pages in this run
	queueSize                                      atomic.Int64
	productive, localized, english, global, proven siteRotation
	rankingUnavailable                             bool
	exclude                                        []string
}

func (c *Crawler) Capabilities() []string {
	return []string{"crawl", "discover", "detail", "directory"}
}

type runStats struct {
	autoPages, autoLinks, autoLeads                                                                                                       atomic.Int64
	browserDeferred                                                                                                                       atomic.Int64
	yield                                                                                                                                 yieldLog
	verified, pages, failed, skipped, resourcePages, candidates, links, newSites, newPages, requests, rendered, sitemapPages, notModified atomic.Int64
}

type item struct {
	URL                                            string
	Host                                           string
	SiteID                                         int64
	Depth                                          int
	Priority                                       int
	IsHome                                         bool
	Attempts                                       int
	Productive, Localized, EnglishTurn, GlobalTurn bool
}

type siteInfo struct {
	Lang          string
	ID            int64
	Category      string
	ResourcePages int
	PagesQueued   int
	Locks         []string
}

func (s siteInfo) tier(cfg Config) (pages, depth int, prio func(depth int) int) {
	switch {
	case s.ResourcePages > 0:
		return cfg.ResourceSitePages, cfg.ResourceMaxDepth, func(d int) int { return max(30, 85-3*d) }
	case candidateCategories[s.Category]:
		return cfg.CandidatePages, cfg.CandidateMaxDepth, func(d int) int { return max(20, 62-6*d) }
	}
	return cfg.SitePages, cfg.MaxDepth, func(d int) int { return max(5, 32-8*d) }
}

func (c *Crawler) initSeeds(ctx context.Context) error {
	c.Cfg.Defaults()
	c.robots = map[string]*Robots{}
	c.blocked = make(map[string]time.Time)
	c.exclude = nil
	c.boiler = map[string]map[string]int{}
	c.exclude = ExcludedHosts(c.Cfg.ExcludeHosts)
	c.auto, c.autoHosts, c.autoOrigins = nil, nil, nil
	c.allowedOrigins, c.allowedDomains = nil, nil
	if c.Cfg.AutoCrawl {
		if err := c.loadDiscoveryPolicy(ctx); err != nil {
			return err
		}
	}
	if len(c.Cfg.CustomSeeds()) == 0 && c.auto == nil {
		return nil
	}
	c.allowedOrigins = map[string]bool{}
	c.allowedDomains = []string{}
	for _, seed := range c.Cfg.CustomSeeds() {
		if u, e := url.Parse(seed); e == nil && u.Host != "" {
			c.allowedOrigins[u.Scheme+"://"+strings.ToLower(u.Host)] = true
			c.allowedDomains = append(c.allowedDomains, HostKey(u))
		}
	}
	if c.Classify != nil {
		if err := c.Classify.Load(ctx, c.Pool); err != nil {
			return err
		}
	}
	return nil
}

// Discover runs the crawler for one bounded run (RunMinutes, the source's page budget, and
// max_concurrency parallel workers). Failures of individual websites never fail the run.
func (c *Crawler) Discover(ctx context.Context, env *sources.Env, mode string, cursor json.RawMessage) (*sources.Result, error) {
	res := &sources.Result{}
	if mode == "backfill" {
		res.Done, res.ZeroReason = true, sources.ZeroNoUpdates
		return res, nil
	}
	if err := c.initSeeds(ctx); err != nil {
		return res, err
	}
	if len(c.Cfg.CustomSeeds()) == 0 && c.auto == nil {
		return c.curated(ctx, env, cursor)
	}
	if err := c.prepare(ctx); err != nil {
		return res, err
	}
	if c.auto != nil {
		if err := c.prepareAutomatic(ctx, env.Source.PageBudget); err != nil {
			return res, err
		}
	}
	c.reclassifyPending(ctx)
	workers := env.Source.MaxConcurrency
	if workers < 1 {
		workers = 1
	}
	if workers > 64 {
		workers = 64
	}
	budget := int64(env.Source.PageBudget)
	if budget <= 0 {
		budget = 2000
	}
	evidence := c.prepareRanking(ctx, budget)
	interval := env.Source.RequestInterval()
	if interval < time.Second {
		interval = time.Second
	}
	runLength := time.Duration(c.Cfg.RunMinutes) * time.Minute
	if c.auto != nil && len(c.Cfg.CustomSeeds()) == 0 {
		// Leave time for the separate publisher pass, even on a busy frontier.
		runLength = min(runLength, 45*time.Second)
	}
	rctx, cancel := context.WithTimeout(ctx, runLength)
	defer cancel()
	var st runStats
	// A run is leased to one worker process. Serialize only lease claims
	// so the next SQL snapshot sees the preceding host reservation.
	pace := newPace(workers, c.CPUPercent)
	var claimMu sync.Mutex
	// Dormant slots do not call claim. Share the idle window so they can
	// exit with active slots and resume if the profile changes during a run.
	var emptySince time.Time
	idleWindow := time.Duration(c.Cfg.IdleSeconds) * time.Second
	var active int
	var claimed int64
	var claimErr error
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			for rctx.Err() == nil {
				claimMu.Lock()
				if rctx.Err() != nil || claimed >= budget || claimErr != nil || (!emptySince.IsZero() && time.Since(emptySince) >= idleWindow) {
					claimMu.Unlock()
					return
				}
				now := time.Now()
				pace.refresh(rctx, now)
				slots, spacing := pace.limits()
				delay := pace.next.Sub(now)
				if i >= slots || delay > 0 {
					claimMu.Unlock()
					if i >= slots {
						delay = 500 * time.Millisecond
					}
					sleepCtx(rctx, delay)
					continue
				}
				it, ok, err := c.claim(rctx, claimed)
				if err != nil && rctx.Err() == nil {
					claimErr = err
					cancel()
				}
				// No in-flight page can enqueue another URL. Do not keep all
				// workers polling an empty user queue while publishers wait.
				if !ok && active == 0 && (c.queueSize.Load() <= 0 || !c.cooling()) {
					cancel() // Wake dormant slots even when the CPU limit is below max concurrency.
					claimMu.Unlock()
					return
				}
				if !ok && emptySince.IsZero() {
					emptySince = time.Now()
				}
				if ok {
					emptySince = time.Time{}
					pace.next = now.Add(spacing)
					if it.Localized {
						evidence.LanguageClaims++
						if it.EnglishTurn {
							evidence.EnglishClaims++
						}
					}
					if it.GlobalTurn {
						evidence.GlobalClaims++
					}
					if it.Productive {
						evidence.ReservedClaims++
					}
					active++
					claimed++
				}
				claimMu.Unlock()
				if err != nil {
					return
				}
				if !ok {
					sleepCtx(rctx, 500*time.Millisecond)
					continue
				}

				c.process(rctx, env, it, interval, &st)
				claimMu.Lock()
				active--
				claimMu.Unlock()
			}
		}()
	}
	wg.Wait()
	saveCtx, stopSave := context.WithTimeout(ctx, 8*time.Second)
	visible, saveErr := c.saveYield(saveCtx, &st.yield)
	stopSave()
	evidence.CPUPercent = pace.target
	slots, spacing := pace.limits()
	evidence.CrawlSlots = slots
	evidence.ClaimIntervalMS = spacing.Milliseconds()
	evidence.BrowserDeferred = int(st.browserDeferred.Load())
	evidence.NewSearchable, evidence.SaveFailed = visible, saveErr != nil
	// Operator sites start before slow publisher requests. Their results
	// have already been ingested directly and do not share the publisher cursor.
	if !c.Cfg.NoBuiltinSeeds && c.Fetch != nil && !c.AllowLocal && ctx.Err() == nil && claimed < budget {
		publisherEnv := *env
		publisherEnv.Source.PageBudget = int(budget - claimed)
		curated, err := c.curated(ctx, &publisherEnv, cursor)
		if err != nil {
			return res, err
		}
		res = curated
	}
	curatedStats := res.Stats
	res.Stats = sources.Stats{WebYield: evidence, ListPages: int(st.pages.Load()), DetailPages: int(st.resourcePages.Load()), DetailErrors: int(st.failed.Load()),
		Candidates: int(st.candidates.Load()), Links: int(st.links.Load()), NewItems: int(st.newSites.Load()), Requests: int(st.requests.Load()), Skipped: int(st.skipped.Load()),
		ListItems: int(st.newPages.Load())}
	res.Notes = append(res.Notes, fmt.Sprintf("读取 %d 页（浏览器渲染 %d、失败 %d、robots 跳过 %d），含资源链接的页面 %d，链接 %d 条，新发现网站 %d 个，新入队页面 %d（其中来自 sitemap %d），未变化跳过 %d",
		st.pages.Load(), st.rendered.Load(), st.failed.Load(), st.skipped.Load(), st.resourcePages.Load(), st.links.Load(), st.newSites.Load(), st.newPages.Load(), st.sitemapPages.Load(), st.notModified.Load()))
	if c.auto != nil {
		c.NextDiscovery = time.Time{}
		res.Notes = append(res.Notes, fmt.Sprintf("自主爬虫读取 %d 页，发现 %d 条资源链接，提交 %d 个新站待核验", st.autoPages.Load(), st.autoLinks.Load(), st.autoLeads.Load()))
	}
	res.Stats.ListItems += curatedStats.ListItems
	res.Stats.Skipped += curatedStats.Skipped
	res.Stats.Requests += curatedStats.Requests
	res.Stats.ListPages += curatedStats.ListPages
	res.Stats.Candidates += curatedStats.Candidates
	res.Stats.Links += curatedStats.Links
	res.Stats.DetailErrors += curatedStats.DetailErrors
	res.ZeroReason = ""
	if res.Stats.ListPages == 0 {
		res.ZeroReason = sources.ZeroNoUpdates
	}
	return res, claimErr
}

// prepareRanking is optional. The queue count already excludes removed seeds.
// Skip the library-wide reports when there is no work for this run. The normal
// claim and publisher pass still run, including any newly submitted pages.
func (c *Crawler) prepareRanking(ctx context.Context, budget int64) *sources.WebYield {
	if c.queueSize.Load() == 0 {
		c.productive, c.localized, c.english = siteRotation{}, siteRotation{}, siteRotation{}
		c.proven, c.global = siteRotation{}, siteRotation{}
		c.rankingUnavailable = false
		return &sources.WebYield{}
	}
	scheduleCtx, stopSchedule := context.WithTimeout(ctx, 4*time.Second)
	batches, scheduleErr := c.productiveSites(scheduleCtx, budget)
	stopSchedule()
	c.productive = siteRotation{batches: batches}
	languageCtx, stopLanguage := context.WithTimeout(ctx, 4*time.Second)
	localized, languageErr := c.languageSites(languageCtx, budget)
	stopLanguage()
	c.english = siteRotation{}
	var englishErr error
	if c.Cfg.PreferredLanguage != "en" {
		// A costly or sparse preferred language must not exhaust the English
		// reservation. Both lookups are bounded and keep independent results.
		enCtx, stopEnglish := context.WithTimeout(ctx, 4*time.Second)
		var en []siteBatch
		en, englishErr = c.sitesForLanguage(enCtx, budget/3, "en")
		stopEnglish()
		c.english = siteRotation{batches: en}
	}
	globalCtx, stopGlobal := context.WithTimeout(ctx, 1500*time.Millisecond)
	global, globalErr := c.globalSites(globalCtx)
	stopGlobal()
	c.global = siteRotation{batches: global}
	c.localized = siteRotation{batches: localized}
	// Both rotations share the slice, so a claimed URL disappears from both.
	n := 0
	for n < len(localized) && n < 8 && localized[n].proven {
		n++
	}
	c.proven = siteRotation{batches: localized[:n]}
	c.rankingUnavailable = scheduleErr != nil || languageErr != nil
	return &sources.WebYield{EligibleSites: len(batches), LanguageSites: len(localized), EnglishSites: len(c.english.batches), GlobalSites: len(global), LoadFailed: c.rankingUnavailable || englishErr != nil || globalErr != nil}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// prepare returns stale leases to the queue, injects seeds and re-queues websites due for a
// revisit.
func (c *Crawler) prepare(ctx context.Context) error {
	if _, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier SET state='queued', lease_until=NULL WHERE state='running' AND lease_until < now()`); err != nil {
		return err
	}
	seeds := c.Cfg.seedsAt(time.Now())
	// only seeds not queued and outside the configured revisit window need (re)queueing
	norm := make([]string, 0, len(seeds))
	for _, sd := range seeds {
		if n := Normalize(nil, sd); n != "" {
			norm = append(norm, n)
		}
	}
	fresh := map[string]bool{}
	if rows, err := c.Pool.Query(ctx, `SELECT url FROM crawl_frontier WHERE url = ANY($1)
		AND (state IN ('queued','running') OR fetched_at > now() - $2::int * interval '1 hour')`, norm, c.Cfg.ResourceRecrawlHours); err == nil {
		for rows.Next() {
			var u string
			if rows.Scan(&u) == nil {
				fresh[u] = true
			}
		}
		rows.Close()
	}
	// Avoid an unbounded backlog when a small installation cannot keep up.
	var pending, queued int
	if err := c.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE depth=0 AND priority IN (100,103)),count(*) FROM crawl_frontier WHERE state='queued' AND NOT automatic AND ($1::text[] IS NULL OR host=ANY($1))`, c.allowedDomains).Scan(&pending, &queued); err != nil {
		return err
	}
	slots := max(0, c.Cfg.QueueCap-queued)
	var added int
	var err error
	if c.allowedOrigins == nil {
		added, err = c.autoSeeds(ctx, slots)
	}
	if err != nil {
		return err
	}
	slots -= added
	// A backlog of rotating home pages must not starve publisher directories.
	// Reserve a small part of the free space for the current fixed batch,
	// never beyond the same global queue cap.
	extra := min(128, slots)
	for _, s := range norm {
		if slots == 0 {
			break
		}
		if fresh[s] {
			continue
		}
		priority := 100
		if !c.Cfg.NoBuiltinSeeds && publisherSet[s] {
			priority = 105
		}
		if pending >= len(seeds) && (priority == 100 || extra == 0) {
			continue
		}
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || !c.crawlable(u) || c.excluded(HostKey(u)) || c.excluded(u.Hostname()) {
			continue
		}
		if c.Cfg.preferredSeed(u) {
			priority += 3
		}
		id, _, err := c.ensureSite(ctx, u, "seed")
		if err != nil {
			return err
		}
		tag, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier (url, host, site_id, depth, priority, is_home) SELECT $1,$2,$3,0,$5,$4 FROM sites WHERE id=$3 AND status NOT IN ('blocked','hidden')
			ON CONFLICT (url) DO UPDATE SET state='queued', next_at=now(), priority=excluded.priority,automatic=false
			WHERE crawl_frontier.state IN ('done','failed','skipped') AND crawl_frontier.fetched_at < now() - $6::int * interval '1 hour'`,
			u.String(), HostKey(u), id, u.Path == "/" && u.RawQuery == "", priority, c.Cfg.ResourceRecrawlHours)
		if err != nil {
			return err
		}
		if priority >= 105 {
			extra -= int(tag.RowsAffected())
		} else {
			pending += int(tag.RowsAffected())
		}
		slots -= int(tag.RowsAffected())
	}
	// Never reschedule unapproved legacy domains from historical site facts.
	if c.allowedOrigins != nil {
		_, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier f SET state='queued',next_at=now(),lease_until=NULL
 FROM sites s WHERE s.id=f.site_id AND f.host=ANY($1) AND s.status IN ('ok','unreachable')
 AND NOT f.automatic AND f.state IN ('done','failed','skipped') AND f.validator_profile IS DISTINCT FROM 'publisher-v2'
 AND ((f.is_home AND s.next_crawl_at<=now()) OR (s.resource_pages>0 AND f.depth=1 AND f.found_links=0 AND f.fetched_at<now()-$2*interval '1 hour'))`, c.allowedDomains, c.Cfg.ResourceRecrawlHours)
		if err != nil {
			return err
		}
		var n int64
		if err := c.Pool.QueryRow(ctx, `SELECT count(*) FROM crawl_frontier WHERE state='queued' AND NOT automatic AND host=ANY($1)`, c.allowedDomains).Scan(&n); err != nil {
			return err
		}
		c.queueSize.Store(n)
		return nil
	}
	// home pages due for a revisit
	homes, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier f SET state='queued', next_at=now(), lease_until=NULL,
			priority = CASE WHEN s.resource_pages > 0 THEN 90 ELSE 35 END
		FROM sites s WHERE f.url = s.url AND f.validator_profile IS DISTINCT FROM 'publisher-v2' AND f.state IN ('done','failed','skipped') AND s.id IN (
			SELECT id FROM sites WHERE status IN ('ok','unreachable') AND (auto_seed_at IS NULL OR status='unreachable') AND next_crawl_at <= now() ORDER BY resource_pages DESC, next_crawl_at LIMIT $1)`, min(500, slots))
	if err != nil {
		return err
	}
	slots -= int(homes.RowsAffected())
	// list pages near the home page of resource sites (new posts appear there)
	if _, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier f SET state='queued', next_at=now(), priority=80
		WHERE f.url IN (SELECT f2.url FROM crawl_frontier f2 JOIN sites s ON s.id=f2.site_id
			WHERE s.resource_pages > 0 AND f2.depth = 1 AND f2.state='done' AND f2.found_links = 0
			AND f2.fetched_at < now() - $1 * interval '1 hour' ORDER BY f2.fetched_at LIMIT $2)`, c.Cfg.ResourceRecrawlHours, min(300, slots)); err != nil {
		return err
	}
	if err := c.recoverHomes(ctx); err != nil {
		return err
	}
	var n int64
	if err := c.Pool.QueryRow(ctx, `SELECT count(*) FROM crawl_frontier WHERE state='queued'`).Scan(&n); err != nil {
		return err
	}
	c.queueSize.Store(n)
	return c.prepareBooks(ctx)
}

// reclassifyPending gives uncategorized websites another pass with the current rules and
// facts (resource links found since their home page was read), a few hundred per run.
func (c *Crawler) reclassifyPending(ctx context.Context) {
	if c.Classify == nil {
		return
	}
	// uncategorized websites, and websites classified with an older rule set (new rules or
	// subcategories apply to the whole directory within a few runs)
	rows, err := c.Pool.Query(ctx, `SELECT id FROM sites WHERE title <> '' AND status='ok' AND NOT ('category' = ANY(manual_locks))
		AND (category='uncategorized' OR coalesce(category_evidence->>'version','') <> $1)
		ORDER BY (coalesce(category_evidence->>'version','') <> $1) DESC,
            CASE WHEN coalesce(category_evidence->>'version','') <> $1 THEN inbound+least(resource_pages,500) END DESC NULLS LAST,
            updated_at, id LIMIT 1000`, c.Classify.Version())
	if err != nil {
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return
	}
	for len(ids) > 0 {
		n := min(100, len(ids))
		if err := c.reclassifySites(ctx, ids[:n]); err != nil {
			return
		}
		ids = ids[n:]
	}
}

func (c *Crawler) finish(ctx context.Context, it item, state string, status, links int, errText string) {
	errText = cut(errText, 300)
	_, _ = c.Pool.Exec(ctx, `UPDATE crawl_frontier SET state=$2, priority=CASE WHEN priority=110 THEN 100 ELSE priority END, lease_until=NULL, fetched_at=now(), http_status=$3, found_links=CASE WHEN $3=304 THEN found_links ELSE $4 END, error=$5 WHERE url=$1`,
		it.URL, state, status, links, errText)
}

func (c *Crawler) crawlable(u *url.URL) bool {
	if c.allowedOrigins != nil && !c.allowedOrigins[u.Scheme+"://"+strings.ToLower(u.Host)] {
		return false
	}
	if c.AllowLocal && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
		return true
	}
	return Crawlable(u)
}

func (c *Crawler) excluded(host string) bool {
	for _, x := range c.exclude {
		if host == x || strings.HasSuffix(host, "."+x) {
			return true
		}
	}
	return false
}

func (c *Crawler) process(ctx context.Context, env *sources.Env, it item, interval time.Duration, st *runStats) {
	bg := context.Background()
	u, err := url.Parse(it.URL)
	automatic := c.isAutomatic(it.Host)
	if automatic {
		// Even a stale or edited queue entry must match the verified origin.
		if err != nil || Normalize(nil, it.URL) != it.URL || u.User != nil || u.Port() != "" ||
			HomeURL(u) != c.autoOrigins[it.Host] || HostKey(u) != it.Host || !Crawlable(u) {
			c.finish(bg, it, "skipped", 0, 0, "invalid automatic target")
			st.skipped.Add(1)
			return
		}
		if !c.autoAllowed(ctx, it) {
			c.deferHost(bg, it, time.Minute)
			return
		}
	}
	if err == nil && !it.IsHome && Normalize(nil, it.URL) == "" { // queued before the trap filters existed
		c.finish(bg, it, "skipped", 0, 0, "url filter")
		st.skipped.Add(1)
		return
	}
	if c.allowedOrigins != nil {
		var restricted bool
		if e := c.Pool.QueryRow(ctx, "SELECT status IN ('hidden','blocked') FROM sites WHERE id=$1", it.SiteID).Scan(&restricted); e != nil {
			c.deferHost(bg, it, time.Minute)
			return
		} else if restricted {
			c.finish(bg, it, "skipped", 0, 0, "blocked")
			st.skipped.Add(1)
			return
		}
	}
	if err != nil || (c.allowedOrigins != nil && !c.allowedOrigins[u.Scheme+"://"+strings.ToLower(u.Host)]) || c.excluded(it.Host) || c.excluded(u.Hostname()) {
		c.finish(bg, it, "skipped", 0, 0, "excluded")
		st.skipped.Add(1)
		return
	}
	// Skip long waits before loading the robots policy or reserving a worker.
	var wait time.Duration
	var nextAt *time.Time
	_ = c.Pool.QueryRow(ctx, `SELECT greatest(next_at, coalesce(blocked_until, next_at)) FROM host_throttle WHERE host=$1`, strings.ToLower(u.Hostname())).Scan(&nextAt)
	if nextAt != nil {
		wait = time.Until(*nextAt)
	}
	if wait > 3*time.Second {
		c.deferHost(bg, it, wait)
		return
	}
	rb, rerr := c.robotsFor(ctx, u, interval, st)
	if rerr != nil {
		if ctx.Err() != nil {
			c.deferHost(bg, it, time.Minute)
			return
		}
		// A cached failure is not another network attempt. Release this
		// page without spending either of its two actual attempts.
		if fe := (*fetch.Error)(nil); errors.As(rerr, &fe) && (fe.Kind == fetch.KindRateLimited || fe.Kind == fetch.KindThrottled || fe.RetryAfter > 0) {
			c.deferHost(bg, it, fe.RetryAfter)
			return
		}
		c.fail(bg, it, 0, "robots.txt: "+rerr.Error(), "unreachable", st)
		return
	}
	if !rb.Allowed(u.RequestURI()) {
		c.finish(bg, it, "skipped", 0, 0, "robots.txt disallows")
		st.skipped.Add(1)
		if it.IsHome {
			_, _ = c.Pool.Exec(bg, `UPDATE sites SET status=CASE WHEN 'status' = ANY(manual_locks) THEN status ELSE 'blocked' END, error='robots.txt 禁止抓取',
				next_crawl_at=now() + interval '7 days', updated_at=now() WHERE id=$1`, it.SiteID)
		}
		return
	}
	iv := interval
	if rb.CrawlDelay > iv {
		iv = rb.CrawlDelay
	}
	// AutoThrottle: a slow server gets proportionally more time between our requests
	if lat := c.hostLatency(it.Host); lat > iv {
		iv = max(iv, min(lat, 30*time.Second))
	}
	hdr := map[string][]string{"Accept": {"text/html,application/xhtml+xml;q=0.9,*/*;q=0.3"}}
	profile := "neutral-v1"
	if catalogueBookPage.MatchString(u.Path) {
		profile = "books-v2"
	}
	var etag, lastMod string
	_ = c.Pool.QueryRow(ctx, `SELECT etag, last_modified FROM crawl_frontier WHERE url=$1 AND validator_profile=$2`, it.URL, profile).Scan(&etag, &lastMod)
	// Periodically re-read old cached pages. A previously stored validator
	// may describe an empty app shell that never changes when its API changes.
	if it.Attempts == 0 || it.Attempts%8 != 0 {
		if etag != "" {
			hdr["If-None-Match"] = []string{etag}
		}
		if lastMod != "" {
			hdr["If-Modified-Since"] = []string{lastMod}
		}
	}
	st.requests.Add(1)
	t0 := time.Now()
	var ingested []ingest.ItemResult
	success := false
	defer func() { st.yield.observe(it, time.Since(t0), success, ingested) }()
	var allowRedirect func(*url.URL) bool
	if automatic {
		allowRedirect = func(dest *url.URL) bool {
			return dest.Scheme == u.Scheme && dest.Host == u.Host && dest.User == nil && !isTrap(dest) && rb.Allowed(dest.RequestURI())
		}
	}
	resp, err := c.fetchFor(it.Host).Do(ctx, it.URL, fetch.Options{RedirectAllowed: allowRedirect, AllowedHosts: []string{u.Hostname()}, Timeout: 15 * time.Second, RequestInterval: iv, MaxWait: 10 * time.Second, MaxBytes: 3 << 20, Header: hdr})
	if err == nil {
		// The shared throttle can spend seconds waiting for an earlier
		// reservation. Only the actual response time feeds AutoThrottle.
		// While a host cools, other ready hosts can use this worker.
		c.observeLatency(it.Host, resp.Elapsed)
		if remaining := iv - resp.Elapsed; remaining > 0 {
			c.coolHost(it.Host, remaining)
		}
	}
	if err == nil && resp.Status == http.StatusNotModified && it.IsHome {
		_, _ = c.Pool.Exec(bg, `UPDATE sites SET next_crawl_at=now()+(CASE WHEN resource_pages>0 THEN $2 ELSE $3 END)::int *interval '1 hour' WHERE id=$1`, it.SiteID, c.Cfg.ResourceRecrawlHours, c.Cfg.RecrawlHours)
	}
	if err == nil && resp.Status == http.StatusNotModified {
		success = true
		st.notModified.Add(1)
		c.finish(bg, it, "done", resp.Status, 0, "")
		_, _ = c.Pool.Exec(bg, `UPDATE sites SET last_crawled_at=now() WHERE id=$1`, it.SiteID)
		return
	}
	if err != nil {
		if ctx.Err() != nil {
			c.deferHost(bg, it, time.Minute)
			return
		}
		var fe *fetch.Error
		if errors.As(err, &fe) && (fe.Kind == fetch.KindRateLimited || fe.Kind == fetch.KindThrottled) {
			c.deferHost(bg, it, fe.RetryAfter)
			return
		}
		status := 0
		if fe != nil {
			status = fe.Status
		}
		siteStatus := "unreachable"
		if k := fetch.KindOf(err); k == fetch.KindRestricted || k == fetch.KindLoginRequired {
			siteStatus = "blocked"
		}
		if fe != nil && (fe.Kind == fetch.KindServer || fe.Kind == fetch.KindTimeout || fe.Kind == fetch.KindNetwork) {
			c.coolHost(it.Host, max(30*time.Second, 2*iv))
		}
		c.fail(bg, it, status, err.Error(), siteStatus, st)
		return
	}
	st.pages.Add(1)
	ct := strings.ToLower(resp.ContentType)
	body, plain := pageBody(ct, resp.Body)
	if body == nil {
		c.finish(bg, it, "done", resp.Status, 0, "not html: "+ct)
		return
	}
	final := resp.FinalURL
	shell := !plain && render.LooksLikeShell(body)
	// Some catalogues contain lots of text and navigation, but build their
	// actual list client-side. Limit this fallback to explicit seed pages.
	if !shell && !plain && c.Render != nil && !c.Cfg.NoRender && it.Depth == 0 && c.allowedOrigins != nil {
		shell = dynamicListing(body)
	}
	var renderFailed, renderBusy bool
	if shell && !automatic && c.Render != nil && !c.Cfg.NoRender {
		// Validate the static redirect target and its robots rules before running JS.
		if target, e := c.Fetch.ValidateURL(final, nil); e == nil && HostKey(target) == it.Host {
			policy, e := c.robotsFor(ctx, target, iv, st)
			if e == nil && policy.Allowed(target.RequestURI()) {
				html, fin, rerr := c.Render.Render(ctx, final, 25*time.Second)
				renderFailed = rerr != nil
				renderBusy = errors.Is(rerr, render.ErrBusy)
				if rerr == nil && len(html) > 0 && len(html) <= 3<<20 {
					if dest, err := c.Fetch.ValidateURL(fin, nil); err == nil && dest.Scheme == target.Scheme &&
						dest.Host == target.Host && policy.Allowed(dest.RequestURI()) {
						body, final = []byte(html), fin
						st.rendered.Add(1)
					}
				}
			}
		}
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		c.finish(bg, it, "done", resp.Status, 0, "parse: "+err.Error())
		return
	}
	policy := pageIndexPolicy(doc, resp.Header)
	if noIndex(policy) {
		c.finish(bg, it, "skipped", resp.Status, 0, "noindex")
		st.skipped.Add(1)
		return
	}
	base, _ := url.Parse(final)
	if base == nil {
		base = u
	}
	if b, ok := doc.Find("base[href]").Attr("href"); ok {
		if bu, err := base.Parse(b); err == nil && bu.User == nil && bu.Host == base.Host && bu.Scheme == base.Scheme {
			base = bu
		}
	}
	site, err := c.siteByID(bg, it.SiteID)
	if err != nil {
		c.finish(bg, it, "failed", resp.Status, 0, "site: "+err.Error())
		return
	}
	page := readPage(doc)
	// A challenge or a placeholder often has HTTP 200 and a valid ETag.
	// Never commit it as a successful site or store its outbound links.
	if kind := placeholderKind(page.Title); kind != "" {
		c.fail(bg, it, resp.Status, "placeholder: "+kind, kind, st)
		return
	}
	if automatic && !c.autoAllowed(ctx, it) {
		c.deferHost(bg, it, time.Minute)
		return
	}
	if automatic && lowQuality.MatchString(page.Title+" "+page.Description) {
		c.finish(bg, it, "skipped", resp.Status, 0, "quality")
		st.skipped.Add(1)
		return
	}
	if it.IsHome && !automatic {
		if page.Icon != "" {
			icon, err := base.Parse(page.Icon)
			page.Icon = ""
			if err == nil && icon.User == nil && (icon.Scheme == "https" || icon.Scheme == "http") && HostKey(icon) == it.Host && len(icon.String()) <= 1000 {
				page.Icon = icon.String()
			}
		}
		if err := c.updateSite(bg, &site, it, page, resp.Status); err != nil {
			c.finish(bg, it, "failed", resp.Status, 0, "site update: "+err.Error())
			return
		}
	}
	noFollow := strings.Contains(policy, "nofollow")
	if noFollow && automatic {
		c.finish(bg, it, "skipped", resp.Status, 0, "nofollow")
		st.skipped.Add(1)
		return
	}
	if automatic {
		doc.Find("a[rel],area[rel]").Each(func(_ int, a *goquery.Selection) {
			if avoidLink(a) {
				a.Remove()
			}
		})
	}
	if strings.Contains(policy, "nosnippet") {
		page.Description = ""
		page.Text = ""
	}
	probe := c.attachmentProbe(ctx, iv, st)
	if automatic {
		// Index public references without probing the files themselves.
		probe = nil
	}
	nLinks := c.harvestLinks(bg, it, site, base, doc, page, st, probe, &ingested)
	if automatic {
		if err := c.recordAutomatic(bg, it, nLinks, st); err != nil {
			c.fail(bg, it, resp.Status, "failed to record automatic visit", "ingest_error", st)
			return
		}
	}
	if nLinks >= 0 && !automatic {
		if err := c.indexOrigin(bg, it, page); err != nil {
			c.fail(bg, it, resp.Status, "origin index failed", "ingest_error", st)
			return
		}
	}
	if nLinks < 0 {
		// Keep the page retryable even when it has ETag/Last-Modified.
		_, _ = c.Pool.Exec(bg, "UPDATE crawl_frontier SET etag='', last_modified='' WHERE url=$1", it.URL)
		c.fail(bg, it, resp.Status, "ingest failed", "ingest_error", st)
		return
	}
	if !noFollow && renderBusy && nLinks == 0 {
		// Retain static navigation links even if the main listing needs JS.
		c.followLinks(bg, it, site, base, doc, st)
		if err := c.deferBrowser(bg, it); err != nil {
			c.fail(bg, it, resp.Status, "browser requeue failed", "render_error", st)
		} else {
			st.browserDeferred.Add(1)
		}
		return
	}
	if renderFailed && nLinks == 0 && doc.Find("a[href], [data-href], [data-url]").Length() == 0 {
		// Browser downtime must not turn a JS-only detail page into a
		// permanently completed empty page, or mark the site unreachable.
		_, _ = c.Pool.Exec(bg, "UPDATE crawl_frontier SET etag='', last_modified='' WHERE url=$1", it.URL)
		c.fail(bg, it, resp.Status, "browser render failed", "render_error", st)
		return
	}
	if nLinks > 0 {
		site.ResourcePages++
	}
	if !noFollow {
		site.PagesQueued += c.followLinks(bg, it, site, base, doc, st)
	}
	// Feed subscriptions outlive a page job. Do not silently create one for
	// an automatically sampled domain, or follow a page-wide nofollow.
	if !noFollow && !automatic && it.IsHome && (site.ResourcePages > 0 || candidateCategories[site.Category] || c.allowedOrigins != nil && it.Depth == 0 && len(rb.Sitemaps) > 0) {
		// Canonical-host redirects can change the rules for feeds and sitemaps.
		if HostKey(base) == it.Host && base.User == nil && (base.Scheme == "https" || base.Scheme == "http") {
			if base.Host != u.Host || base.Scheme != u.Scheme {
				rb, err = c.robotsFor(ctx, base, iv, st)
			}
			if err == nil && rb.Allowed(base.RequestURI()) {
				iv = max(iv, min(rb.CrawlDelay, time.Minute))
				c.queueSitemap(ctx, it, site, base, rb, announcedFeeds(base, doc, rb), iv, st)
			}
		}
	}
	// Validators describe the static shell, not its changing API results.
	// Publish them only after a successful harvest.
	newTag, newMod := "", ""
	if !shell {
		newTag, newMod = cut(resp.Header.Get("ETag"), 200), cut(resp.Header.Get("Last-Modified"), 100)
	}
	if newTag != etag || newMod != lastMod || profile == "books-v2" {
		_, _ = c.Pool.Exec(bg, `UPDATE crawl_frontier SET etag=$2,last_modified=$3,validator_profile=$4 WHERE url=$1`, it.URL, newTag, newMod, profile)
	}
	success = true
	c.finish(bg, it, "done", resp.Status, nLinks, "")
	_, _ = c.Pool.Exec(bg, `UPDATE sites SET pages_crawled=pages_crawled+1, last_crawled_at=now() WHERE id=$1`, it.SiteID)
}

var reSourceID = regexp.MustCompile(`[^a-z0-9]+`)

// registerFeed makes a resource site's RSS/Atom feed a collection source of its own, so its
// new posts are read every hour like a configured source (and the site shows in 数据来源).
func (c *Crawler) registerFeed(ctx context.Context, host string, home *url.URL, site siteInfo, feed string) {
	id := "feed-" + strings.Trim(reSourceID.ReplaceAllString(strings.ToLower(host), "-"), "-")
	if len(id) > 48 {
		id = id[:48]
	}
	cfg, _ := json.Marshal(map[string]any{"feed_url": feed, "hosts": []string{home.Hostname()}, "category_hint": resourceHint[site.Category]})
	_, _ = c.Pool.Exec(ctx, `INSERT INTO sources (id, kind, name, base_url, capabilities, config, enabled, interval_seconds,
			request_interval_ms, page_budget, item_budget, timeout_seconds, cooldown_seconds)
		VALUES ($1, 'rss', $2, $3, '{rss,latest}', $4, false, 3600, 3000, 5, 20, 30, 1800) ON CONFLICT (id) DO NOTHING`,
		id, "订阅源 · "+host, home.Scheme+"://"+home.Host, cfg)
}

// hostLatency is the smoothed response time of a host (Scrapy's AutoThrottle idea: wait
// about as long between requests as the server takes to answer one).
func (c *Crawler) hostLatency(host string) time.Duration {
	if v, ok := c.latency.Load(host); ok {
		return v.(time.Duration)
	}
	return 0
}

func (c *Crawler) observeLatency(host string, d time.Duration) {
	prev := c.hostLatency(host)
	if prev == 0 {
		c.latency.Store(host, d)
		return
	}
	c.latency.Store(host, (prev*7+d*3)/10)
}

// queueSitemap adds the pages a resource site lists in its feeds and sitemaps to the frontier (within the
// site's page budget). They are queued at the site's maximum depth: they are read for resource
// links but do not start new link-following chains.
func (c *Crawler) queueSitemap(ctx context.Context, it item, site siteInfo, home *url.URL, rb *Robots, feeds []string, interval time.Duration, st *runStats) {
	pages, maxDepth, prio := site.tier(c.Cfg)
	room := min(pages-site.PagesQueued, 3000, c.followSlots(site.ResourcePages > 0))
	if site.Category == "reading" && site.ResourcePages > 0 {
		// Leave capacity for other publishers even on a nearly full queue.
		room = min(480, pages-site.PagesQueued, max(room, c.freeSlots(true)/3))
	}
	// A full HTML frontier must not prevent a resource site from becoming
	// a subscription. Check the feed without adding pages beyond the cap.
	if room <= 0 && (site.ResourcePages == 0 || len(feeds) == 0) {
		return
	}
	urls, verified, attached := c.feedPages(ctx, home, feeds, rb, interval, max(1, min(room+64, 200)))
	if (site.ResourcePages > 0 || attached) && verified != "" {
		c.registerFeed(ctx, it.Host, home, site, verified)
	}
	if room <= 0 {
		return
	}
	// Over-read a bounded number of entries so an already known prefix of a
	// sitemap cannot consume the last remaining slots. queueTargets filters
	// admitted URLs before applying the limit, and counts additions atomically.
	var targets []pageTarget
	seen := map[string]bool{}
	add := func(urls []string, priority int) {
		for _, u := range urls {
			if !seen[u] && u != it.URL {
				seen[u] = true
				targets = append(targets, pageTarget{u, maxDepth, priority})
			}
		}
	}
	add(urls, prio(1)+8)
	add(c.sitemapPages(ctx, home, rb, interval, min(3000, room+128)), prio(1)+2)
	st.sitemapPages.Add(int64(c.queueTargets(ctx, it, targets, room, st)))
}

func (c *Crawler) fail(ctx context.Context, it item, status int, errText, siteStatus string, st *runStats) {
	st.failed.Add(1)
	state := "failed"
	if it.Attempts < 2 && status != 404 && status != 410 && (siteStatus == "unreachable" || siteStatus == "ingest_error" || siteStatus == "render_error") {
		// one retry later for transient errors
		tag, err := c.Pool.Exec(ctx, `UPDATE crawl_frontier SET state='queued', lease_until=NULL, next_at=now() + interval '3 hours', error=$2, http_status=$3 WHERE url=$1 AND state='running'`,
			it.URL, cut(errText, 300), status)
		if err == nil {
			c.queueSize.Add(tag.RowsAffected())
		}
	} else {
		c.finish(ctx, it, state, status, 0, errText)
	}
	if it.IsHome && siteStatus != "ingest_error" && siteStatus != "render_error" {
		_, _ = c.Pool.Exec(ctx, `UPDATE sites SET status=CASE WHEN 'status' = ANY(manual_locks) OR status='ok' AND $3='unreachable' AND pages_crawled > 0 THEN status ELSE $3 END,
			http_status=$2, error=$4, next_crawl_at=now() + interval '3 days', updated_at=now() WHERE id=$1`, it.SiteID, status, siteStatus, cut(errText, 300))
	}
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Some public indexes serve plain link lists or mislabel HTML. Never
// interpret arbitrary binaries as markup or execute text in a browser.
func pageBody(contentType string, raw []byte) ([]byte, bool) {
	kind, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	switch strings.TrimSpace(kind) {
	case "text/html", "application/xhtml+xml":
		return raw, false
	case "", "text/plain", "application/octet-stream":
		if len(raw) == 0 || bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
			return nil, false
		}
		if strings.HasPrefix(http.DetectContentType(raw), "text/html") {
			return raw, true
		}
		if len(raw) <= 512<<10 {
			return linkList(string(raw)), true
		}
	}
	return nil, false
}

// Preserve line boundaries so links cannot borrow a title or code from
// another entry. Reuse the normal HTML extraction and deduplication path.
func linkList(text string) []byte {
	var rows strings.Builder
	n := 0
	for line := range strings.SplitSeq(text, "\n") {
		if len(line) > 8192 {
			continue
		}
		f := linkid.ExtractText(line)
		if len(f) == 0 {
			continue
		}
		rows.WriteString("<li>")
		if pos := strings.Index(line, f[0].Link.Raw); pos > 0 {
			label := strings.Trim(strings.TrimSpace(line[:pos]), " -|:：")
			if len(label) > 0 && len(label) <= 300 && !strings.ContainsAny(label, "<>") {
				rows.WriteString("<strong>" + html.EscapeString(label) + "</strong> ")
			}
		}
		rows.WriteString(html.EscapeString(line) + "</li>")
		n += len(f)
		if n >= 100 {
			break
		}
	}
	if n == 0 {
		return nil
	}
	return []byte("<html><body><ul>" + rows.String() + "</ul></body></html>")
}

// robotsFor returns the robots policy of u's host (memory, then database for a day, then fetch).
func (c *Crawler) robotsFor(ctx context.Context, u *url.URL, interval time.Duration, st *runStats) (*Robots, error) {
	key := u.Scheme + "://" + u.Host
	c.mu.Lock()
	r, ok := c.robots[key]
	c.mu.Unlock()
	if ok {
		return r, nil
	}
	var status int
	var body string
	var retrySeconds int
	err := pgx.ErrNoRows
	if c.Pool != nil {
		err = c.Pool.QueryRow(ctx, `SELECT status, body,
            greatest(1,ceil(extract(epoch FROM fetched_at + interval '1 hour' - now())))::int
            FROM robots_cache WHERE host=$1 AND fetched_at > now() -
              CASE WHEN status BETWEEN 200 AND 499 THEN interval '24 hours' ELSE interval '1 hour' END`,
			key).Scan(&status, &body, &retrySeconds)
	}
	fresh := errors.Is(err, pgx.ErrNoRows)
	if fresh {
		limit := 512 << 10
		// The package registry enumerates one disallowed DESCRIPTION path per package.
		if key == "https://cran.r-project.org" {
			limit = 2 << 20
		}
		st.requests.Add(1)
		resp, ferr := c.fetchFor(HostKey(u)).Do(ctx, key+"/robots.txt", fetch.Options{NoRedirect: true, AllowedHosts: []string{u.Hostname()}, Timeout: 10 * time.Second, RequestInterval: interval, MaxWait: 10 * time.Second, MaxBytes: int64(limit)})
		switch {
		case ferr == nil:
			status, body = resp.Status, string(resp.Body)
		case fetch.KindOf(ferr) == fetch.KindRestricted || fetch.KindOf(ferr) == fetch.KindLoginRequired:
			status = 403
		case resp != nil && resp.Status >= 400 && resp.Status < 500 && resp.Status != 429:
			status = resp.Status // no robots.txt: everything allowed
		default:
			var fe *fetch.Error
			if errors.As(ferr, &fe) && (fe.Kind == fetch.KindRateLimited || fe.Kind == fetch.KindThrottled || ctx.Err() != nil) {
				return nil, ferr
			}
			// An interrupted or oversized 200 is not an empty policy.
			if resp == nil || resp.Status < 400 {
				c.coolHost(HostKey(u), time.Hour)
				if c.Pool != nil {
					_, _ = c.Pool.Exec(context.Background(), `INSERT INTO robots_cache (host, status, body) VALUES ($1,0,'') ON CONFLICT (host) DO UPDATE SET status=0, body='', fetched_at=now()`, key)
				}
				return nil, ferr // host unreachable
			}
			status = resp.Status // a temporary policy failure, not a permanent denial
		}
		if len(body) > limit {
			return nil, &fetch.Error{Kind: fetch.KindTooLarge, Err: errors.New("decoded robots.txt too large")}
		}
		if c.Pool != nil {
			_, _ = c.Pool.Exec(context.Background(), `INSERT INTO robots_cache (host, status, body) VALUES ($1,$2,$3) ON CONFLICT (host) DO UPDATE SET status=$2, body=$3, fetched_at=now()`, key, status, body)
		}
	} else if err != nil {
		return nil, err
	}
	switch {
	case status >= 500:
		if fresh {
			c.coolHost(HostKey(u), time.Hour)
		}
		return nil, &fetch.Error{Kind: fetch.KindServer, Status: status, RetryAfter: time.Duration(retrySeconds) * time.Second, Err: errors.New("robots.txt service unavailable")}
	case status == 0:
		// An earlier network failure is not an HTML parse failure. Wait
		// until this negative entry expires before trying the same host.
		return nil, &fetch.Error{Kind: fetch.KindNetwork, RetryAfter: time.Duration(retrySeconds) * time.Second,
			Err: errors.New("robots.txt host unreachable (cached)")}
	case status >= 200 && status < 300:
		if strings.HasPrefix(http.DetectContentType([]byte(body[:min(len(body), 512)])), "text/html") {
			r = AllowAll // an HTML page served as robots.txt
		} else {
			r = ParseRobots(body, Agent)
		}
	case status == 401 || status == 403:
		r = DisallowAll
	case status >= 400 && status < 500:
		r = AllowAll
	default:
		r = DisallowAll
	}
	c.mu.Lock()
	c.robots[key] = r
	c.mu.Unlock()
	return r, nil
}

var errRobotsDisallow = errors.New("robots.txt disallows")

// RobotsGate shares the crawler's policy and database cache with a single
// adapter run. The in-memory policy is discarded at the end of the run.
func RobotsGate(pool *pgxpool.Pool, f *fetch.Fetcher) func(context.Context, *url.URL, time.Duration) (time.Duration, error) {
	c := &Crawler{Pool: pool, Fetch: f, robots: make(map[string]*Robots)}
	return func(ctx context.Context, u *url.URL, interval time.Duration) (time.Duration, error) {
		r, err := c.robotsFor(ctx, u, interval, &runStats{})
		if err != nil {
			return 0, err
		}
		if !r.Allowed(u.RequestURI()) {
			return 0, &fetch.Error{Kind: fetch.KindRestricted, Err: errRobotsDisallow}
		}
		return max(interval, r.CrawlDelay), nil
	}
}

// ---------- page reading ----------

type pageMeta struct {
	Title, SiteName, Description, Keywords, Lang, Icon, H1, Text string
}

func readPage(doc *goquery.Document) pageMeta {
	var m pageMeta
	m.Title = squash(doc.Find("title").First().Text())
	meta := func(sel string) string { return squash(doc.Find(sel).First().AttrOr("content", "")) }
	m.SiteName = meta(`meta[property="og:site_name"]`)
	m.Description = meta(`meta[name="description"]`)
	if m.Description == "" {
		m.Description = meta(`meta[property="og:description"]`)
	}
	m.Keywords = meta(`meta[name="keywords"]`)
	if og := meta(`meta[property="og:title"]`); og != "" && m.Title == "" {
		m.Title = og
	}

	m.Icon = doc.Find(`link[rel~="icon"],link[rel="apple-touch-icon"]`).First().AttrOr("href", "")
	m.H1 = squash(doc.Find("h1").First().Text())
	body := doc.Find("body").Clone()
	body.Find("script,style,noscript,nav,header,footer").Remove()
	m.Text = cut(squash(body.Text()), 600)
	m.Lang = pageLanguage(doc, m)
	return m
}

func squash(s string) string {
	// HTML attributes may retain NUL or invalid UTF-8. Normalize before
	// classification and tokenization so a bad page cannot fail a whole run.
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", " "), " ")
	return strings.Join(strings.Fields(s), " ")
}

// workTitle picks the title of the work a page is about.
// reTitleNoise: reminders to click adverts and copy suffixes ("(1)") in titles.
var reTitleNoise = regexp.MustCompile(`[（(][^）)]*(广告|点赞|关注|收藏|记得|返回文章)[^）)]*[）)]|(\s*[（(]1[）)])+\s*$`)

// reListIndex: a list position before a title ("209.《画界心动》").
var reListIndex = regexp.MustCompile(`^\s*\d{1,4}\s*[.、．]\s*([《\p{Han}])`)

// Some cards contain multiple responsive copies of the same heading.
// Collapse only three or more exact repeats of a meaningful unit, retaining
// repeated short words in real titles and every distinct link identity.
func collapseHeading(s string) string {
	r := []rune(s)
	if len(r) < 9 || len(r) > 512 {
		return s
	}
	for k := 3; k <= len(r)/3; k++ {
		if len(r)%k != 0 || r[0] != r[k] {
			continue
		}
		i := k
		for i < len(r) && r[i] == r[i%k] {
			i++
		}
		if i == len(r) && strings.Trim(string(r[:k]), " 0123456789.-_") != "" {
			return strings.TrimSpace(string(r[:k]))
		}
	}
	return s
}

func cleanTitle(s string) string {
	s = collapseHeading(s)
	s = reListIndex.ReplaceAllString(s, "$1")
	if c := strings.TrimSpace(reTitleNoise.ReplaceAllString(s, "")); len([]rune(c)) >= 2 {
		return c
	}
	return s
}

func workTitle(m pageMeta) string {
	return cleanTitle(workTitle0(m))
}

var episodeTitle = regexp.MustCompile(`(?i)_(?:S\d{1,2}E\d{1,3}|1080p|720p|2160p|WEB-DL)(?:\b|_)`)

func workTitle0(m pageMeta) string {
	if n := len([]rune(m.H1)); n >= 2 && n <= 120 {
		return m.H1
	}
	t := m.Title
	for _, sep := range []string{" - ", " | ", "_", " — ", "｜", " – "} {
		if sep == "_" && (episodeTitle.MatchString(t) || linkid.DirectExts[strings.TrimPrefix(strings.ToLower(path.Ext(t)), ".")]) {
			continue
		}
		if i := strings.Index(t, sep); i > 0 {
			t = t[:i]
			break
		}
	}
	return cut(strings.TrimSpace(t), 120)
}

var genericLabel = map[string]bool{
	"zip archive": true, "7-zip archive": true, "7z archive": true, "tar archive": true,
	"download now": true, "download": true, "free download": true, "click here": true, "click to download": true, "get file": true, "download file": true, "direct download": true, "立即获取": true,
	"下载": true, "下载地址": true, "点击下载": true, "网盘": true, "网盘下载": true, "链接": true, "点击": true,
	"百度网盘": true, "夸克网盘": true, "阿里云盘": true, "迅雷网盘": true, "uc网盘": true, "磁力链接": true, "立即下载": true, "本地下载": true}

// An explicit download prefix also disables unscoped shares and magnets.
func (c *Crawler) allowedDownload(u *url.URL) bool {
	if c.allowedOrigins == nil {
		return true
	}
	if u == nil || u.User != nil || !c.allowedOrigins[u.Scheme+"://"+strings.ToLower(u.Host)] || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(u.Path, "\\%") || strings.TrimSuffix(path.Clean(u.Path), "/") != strings.TrimSuffix(u.Path, "/") {
		return false
	}
	if len(c.Cfg.DownloadPaths) == 0 {
		return true
	}
	for _, raw := range c.Cfg.DownloadPaths {
		v, err := url.Parse(raw)
		if err == nil && v.Scheme == u.Scheme && strings.EqualFold(v.Host, u.Host) && strings.HasPrefix(u.Path, strings.TrimSuffix(v.Path, "/")+"/") {
			return true
		}
	}
	return false
}

// harvestLinks extracts netdisk/magnet links from the page into the resource library.
func (c *Crawler) harvestLinks(ctx context.Context, it item, site siteInfo, base *url.URL, doc *goquery.Document, m pageMeta, st *runStats, probe attachmentProbe, ingested *[]ingest.ItemResult) int {
	if c.Cfg.NoExtract || reJunkPage.MatchString(m.Title) {
		return 0
	}
	if probe != nil && c.allowedOrigins != nil {
		raw := probe
		probe = func(u *url.URL) *fetch.Response {
			if !c.allowedDownload(u) || c.isAutomatic(HostKey(u)) {
				return nil
			}
			return raw(u)
		}
	}
	found := pageLinks(base, doc, probe)
	if len(found) == 0 {
		return 0
	}
	// a link repeated on several pages of one site in this run is boilerplate (sidebar, footer)
	c.mu.Lock()
	seen := c.boiler[it.Host]
	if seen == nil {
		seen = map[string]int{}
		c.boiler[it.Host] = seen
	}
	kept := found[:0]
	for _, f := range found {
		if f.Link.Provider == linkid.Direct || len(c.Cfg.DownloadPaths) > 0 {
			u, err := url.Parse(f.Link.Canonical)
			if err != nil || !c.allowedDownload(u) || c.isAutomatic(it.Host) != c.isAutomatic(HostKey(u)) ||
				c.isAutomatic(it.Host) && (u.Scheme != base.Scheme || u.Host != base.Host) {
				continue
			}
		}
		k := f.Link.Provider + "|" + f.Link.Identity
		seen[k]++
		limit := 2
		if f.Link.Provider == linkid.Direct {
			limit = 1
		}
		if seen[k] <= limit {
			kept = append(kept, f)
		}
	}
	c.mu.Unlock()
	if len(kept) == 0 {
		return 0
	}
	cands := pageCandidates(it, site, kept, m)
	if c.isAutomatic(it.Host) {
		for i := range cands {
			cands[i].Automatic = true
		}
	} else if len(c.Cfg.DownloadPaths) == 0 {
		addKiwixMagnets(base, cands, probe, time.Now().UTC().YearDay())
	}
	if len(cands) == 0 {
		return 0
	}
	if c.Ingest != nil {
		var err error
		*ingested, err = c.Ingest(ctx, cands)
		if err != nil {
			return -1
		}
	}
	count := 0
	for _, cand := range cands {
		count += len(cand.Links)
	}
	st.resourcePages.Add(1)
	st.candidates.Add(int64(len(cands)))
	st.links.Add(int64(count))
	first := site.ResourcePages == 0
	_, _ = c.Pool.Exec(ctx, `UPDATE sites SET resource_pages=resource_pages+1, resource_links=resource_links+$2, updated_at=now() WHERE id=$1`, site.ID, count)
	if first {
		// newly found resource site: crawl it deeper and soon, and reclassify with the new fact
		_, _ = c.Pool.Exec(ctx, `UPDATE crawl_frontier SET priority=greatest(priority, 80) WHERE site_id=$1 AND state='queued'`, site.ID)
		_, _ = c.Pool.Exec(ctx, `UPDATE sites SET next_crawl_at=least(next_crawl_at, now() + interval '10 minutes') WHERE id=$1`, site.ID)
		_ = c.reclassifySites(ctx, []int64{site.ID})
	}
	return count
}

var compressedLog = regexp.MustCompile(`(?i)\.log\.(?:gz|bz2|xz|zst)$`)

// Keep direct downloads in their original table rows and retain the limit
// for large mirror directories. An action button is not a resource title.
func pageLinks(base *url.URL, doc *goquery.Document, probes ...attachmentProbe) []linkid.Found {
	found := addDistributions(linkid.ExtractPage(doc.Find("body"), base), base, doc, probes...)
	found = publisherLinks(base, found)
	out := found[:0]
	direct := 0
	for _, f := range found {
		if f.Link.Provider == linkid.Direct {
			if direct >= 60 || compressedLog.MatchString(linkid.FileName(f.Link)) {
				continue
			}
			direct++
			label := f.Label
			if n := len([]rune(label)); n < 4 || downloadAction.MatchString(label) || genericLabel[strings.ToLower(label)] || strings.Contains(label, "下载") && n < 8 || reFormatLabel.MatchString(label) || reVersionOnly.MatchString(label) {
				f.Label = linkid.FileTitle(f.Link)
			}
		}
		out = append(out, f)
	}
	return out
}

// reFormatLabel: anchor texts that only name a format or quality ("MP3 (320 kbps)", "Download x64").
var reFormatLabel = regexp.MustCompile(`(?i)^\s*(download|get|mirror|direct|free|下载|高速下载|本地下载|普通下载)?\s*\.?(pdf|djvu|fb2|cbz|cbr|mp3|wav|flac|ape|m4a|aac|ogg|mp4|mkv|avi|zip|rar|7z|exe|msi|apk|dmg|iso|torrent|epub|mobi|azw3|x64|x86|32|64|win|mac|linux|android|ios|amd64|arm64|aarch64|armhf|armel|i386|i686|x86_64|s390x|ppc64el|ppc64le|mips64el|riscv64|loong64|universal)?(\s*[\(（]?[\d.]+\s*(kbps|khz|mb|gb|bit)[\)）]?)*\s*(版|位|bit)?\s*$`)

// reListingPath: pages that list many works (a developer's games, a tag, a category, a
// search or archive page) rather than describing one.
var reListingPath = regexp.MustCompile(`(?i)https?://[^/]+/([a-z]{2}(-[a-z]{2})?/)?(developers?|publishers?|authors?|tags?|categor(y|ies)|topics?|labels?|lists?|listings?|search|archives?|users?|members?|studios?|genres?|sort|filter)(/|\?|$)|[/?&](page|paged)[=/]\d+`)

// reNavTitle: site navigation and portal labels that are never resource names.
var reNavTitle = regexp.MustCompile(`^\s*(友情链接|网站导航|网址导航|地图导航|导航|首页|主页|关于我们|联系我们|免责声明|广告合作|商务合作|意见反馈|留言板|网站地图|会员中心|用户中心|最新更新|热门推荐|排行榜|人民网|新华网|央视网|\d+大网盘.{0,4}|.{0,16}(抽好礼|领红包|签到|对口令|免费领会员))\s*$`)

// directHint guesses the kind of work from the files of direct links when the site has no
// category: a page of only audio files is music, only videos is a video.
func directHint(found []linkid.Found) string {
	kinds := map[string]int{}
	for _, f := range found {
		if f.Link.Provider != linkid.Direct {
			return ""
		}
		switch strings.ToLower(path.Ext(linkid.FileName(f.Link))) {
		case ".mp3", ".flac", ".ape", ".wav", ".m4a", ".ogg", ".opus", ".aac":
			kinds["音乐"]++
		case ".mkv", ".mp4", ".avi", ".rmvb", ".webm", ".m4v", ".mov":
			kinds["影视"]++
		case ".apk", ".xapk", ".apks", ".exe", ".msi", ".dmg", ".pkg", ".deb", ".rpm", ".appimage":
			kinds["软件"]++
		case ".epub", ".mobi", ".azw3", ".fb2", ".cbz", ".cbr", ".djvu", ".m4b":
			kinds["书籍"]++
		default:
			return ""
		}
	}
	if len(kinds) == 1 {
		for k := range kinds {
			return k
		}
	}
	return ""
}

// reVersionOnly: anchor texts that are just a version ("162.0.1", "v2.44").
var reVersionOnly = regexp.MustCompile(`(?i)^\s*v?\d+(\.\d+)*[a-z0-9-]{0,8}\s*$`)

// reJunkPage: page titles that are errors, empty states or account pages, never resources.
var reJunkPage = regexp.MustCompile(`(?i)nothing here|is private|not found|404|page not found|access denied|reviews on|'s profile|sign in|log in|登录|注册|页面不存在|找不到页面|无权访问`)

var reLabelNoise = regexp.MustCompile(`(?i)\s*(提取码|访问码|密码|pwd|code)\s*[:：=]?\s*[a-z0-9]{4,8}|(https?://|magnet:)\S+|[（(]?(百度|夸克|阿里|迅雷|天翼|UC|115|123)(网盘|云盘|云)[)）]?`)

// cleanLabel removes extraction codes, raw URLs and platform names from a link label.
func cleanLabel(s string) string {
	s = reLabelNoise.ReplaceAllString(s, " ")
	s = cleanTitle(s)
	return strings.Trim(strings.Join(strings.Fields(s), " "), " -_|:：、，,。")
}

var resourceURLHints = []string{"download", "down", "/s/", "pan", "share", "resource", "soft", "movie", "film", "tv", "book", "detail", "post", "article", "view", "thread", "html"}

// followLinks queues links on the page: pages of the same website within its budget, and the
// home pages of websites not seen before.
func (c *Crawler) followLinks(ctx context.Context, it item, site siteInfo, base *url.URL, doc *goquery.Document, st *runStats) int {
	pages, maxDepth, prio := site.tier(c.Cfg)
	if c.isAutomatic(it.Host) {
		// Limit fan-out per automatic domain. One large archive must not
		// starve discovery or fill the disk with pagination.
		pages = min(pages, 32)
		if site.ResourcePages == 0 {
			pages = min(pages, 6)
		}
	}
	room := min(pages-site.PagesQueued, c.followSlots(site.ResourcePages > 0))
	// A first visit should have a chance to reach an actual download even
	// when the ordinary queue is saturated. Never reserve more than two.
	explore := room <= 0 && site.ResourcePages == 0 && (it.IsHome || it.Depth == 0)
	if explore {
		room = min(2, pages-site.PagesQueued, c.freeSlots(true))
	}
	var targets []pageTarget
	var repos []string
	inSeen := map[string]int{}
	type ext struct {
		host, home string
		score      int
	}
	var exts []ext
	extSeen := map[string]int{}
	repoSeen := map[string]bool{}
	// Include pagination described only in the document head and semantic
	// JS links. Never run handlers or treat arbitrary data attributes as URLs.
	catalogTargets(base, doc).AddSelection(doc.Find(`a[href],head link[rel~="next"][href],head link[rel~="alternate"][hreflang][href],a[data-href],[role="link"][data-href],a[data-url],[role="link"][data-url],area[href]`)).EachWithBreak(func(i int, a *goquery.Selection) bool {
		if i >= 2000 {
			return false
		}
		href := strings.TrimSpace(a.AttrOr("href", ""))
		if href == "" || href == "#" {
			href = a.AttrOr("data-href", a.AttrOr("data-url", ""))
		}
		n := Normalize(base, href)
		if n == "" {
			return true
		}
		u, err := url.Parse(n)
		if err != nil || !c.crawlable(u) && (c.auto == nil || !Crawlable(u)) {
			return true
		}
		h := HostKey(u)
		if c.excluded(h) || c.excluded(u.Hostname()) || (a.Is("link") && h != it.Host) || avoidLink(a) {
			return true
		}
		if name := repoName(u); name != "" {
			if len(repos) < 60 && !repoSeen[name] {
				repoSeen[name] = true
				repos = append(repos, name)
			}
			return true
		}
		if _, err := linkid.Parse(n); err == nil {
			return true
		}
		if h == it.Host {
			if !c.crawlable(u) || c.isAutomatic(it.Host) && (u.Host != base.Host || u.Scheme != base.Scheme) {
				return true
			}
			if room <= 0 || n == it.URL {
				return true
			}
			t := scorePage(it, u, a, prio)
			if explore {
				if t.priority <= 0 || !downloadTarget(u, a) {
					return true
				}
				t.priority = 86
			}
			if t.depth > maxDepth || t.priority < 1 {
				return true
			}
			if c.Cfg.preferred(it.Host, site.Lang) {
				t.priority = min(99, t.priority+6)
			}
			if i, ok := inSeen[n]; ok {
				if t.priority > targets[i].priority {
					targets[i] = t
				}
				return true
			}
			inSeen[n] = len(targets)
			targets = append(targets, t)
			return true
		}
		if c.auto != nil {
			if _, ok := c.auto.directory.directoryRoot(nil, n); !ok {
				return true
			}
		}
		// With autonomous mode off, c.crawlable already required an
		// explicitly configured origin. Preserve links between those seeds.
		// Prioritize editorial resource links over a site's boilerplate.
		score := linkRelevance(u, a)
		if j, ok := extSeen[h]; ok {
			if score > exts[j].score {
				exts[j] = ext{h, HomeURL(u), score}
			}
			return true
		}
		extSeen[h] = len(exts)
		exts = append(exts, ext{h, HomeURL(u), score})
		return true
	})
	if len(repos) > 0 {
		c.queueRepos(ctx, it.Host, repos)
	}
	added := c.queueTargets(ctx, it, targets, room, st)
	if len(exts) == 0 {
		return added
	}
	sort.SliceStable(exts, func(i, j int) bool { return exts[i].score > exts[j].score })
	if c.auto != nil {
		entries := make([]directoryEntry, len(exts))
		for i, e := range exts {
			entries[i] = directoryEntry{Host: e.host, URL: e.home}
		}
		if err := c.offerSites(ctx, it, entries, st); err != nil {
			st.failed.Add(1)
		}
		return added
	}
	hosts := make([]string, len(exts))
	homes := make([]string, len(exts))
	for i, e := range exts {
		hosts[i], homes[i] = e.host, e.home
	}
	// Existing domains still contribute graph edges, without spending the
	// page's new-site allowance. Repeat visits can advance down a directory.
	rows, err := c.Pool.Query(ctx, `INSERT INTO sites (host, url, discovered_from)
		SELECT h, u, $3 FROM unnest($1::text[], $2::text[]) WITH ORDINALITY AS t(h, u, ord)
		WHERE NOT EXISTS (SELECT 1 FROM sites known WHERE known.host=t.h)
		ORDER BY ord LIMIT $4
		ON CONFLICT (host) DO NOTHING RETURNING id, url`, hosts, homes, it.Host, c.Cfg.NewHostsPerPage)
	if err != nil {
		return added
	}
	var newIDs []int64
	var newHomes []string
	for rows.Next() {
		var id int64
		var home string
		if rows.Scan(&id, &home) == nil {
			newIDs = append(newIDs, id)
			newHomes = append(newHomes, home)
		}
	}
	rows.Close()
	if len(newIDs) > 0 {
		hp := 55
		if site.ResourcePages > 0 {
			hp = 72 // websites linked from resource sites are often resource sites too
		} else if candidateCategories[site.Category] {
			hp = 62
		}
		if slots := min(c.followSlots(true), len(newHomes)); slots > 0 {
			newHomes = newHomes[:slots]
			newHosts := make([]string, len(newHomes))
			for i, h := range newHomes {
				pu, _ := url.Parse(h)
				newHosts[i] = HostKey(pu)
			}
			tag, err := c.Pool.Exec(ctx, `INSERT INTO crawl_frontier (url, host, site_id, depth, priority, is_home)
				SELECT u, h, id, 0, $4, true FROM unnest($1::text[], $2::text[], $3::bigint[]) AS t(u, h, id) ON CONFLICT (url) DO NOTHING`, newHomes, newHosts, newIDs[:slots], hp)
			if err == nil {
				c.queueSize.Add(tag.RowsAffected())
			}
		}
		st.newSites.Add(int64(len(newIDs)))
	}
	// link graph: inbound counts raise the priority of not-yet-crawled home pages
	_, _ = c.Pool.Exec(ctx, `WITH t AS (SELECT id FROM sites WHERE host = ANY($2::text[]) AND id <> $1),
		ins AS (INSERT INTO site_links (from_site, to_site) SELECT $1, id FROM t ON CONFLICT DO NOTHING RETURNING to_site),
		upd AS (UPDATE sites s SET inbound = inbound + 1 FROM ins WHERE s.id = ins.to_site RETURNING s.id)
		UPDATE crawl_frontier f SET priority = least(f.priority + 2, 95) FROM upd WHERE f.site_id = upd.id AND f.is_home AND f.state='queued' AND f.priority < 95`, site.ID, hosts)
	return added
}

func ExcludedHosts(input []string) []string {
	var out []string
	for _, h := range input {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			if ascii, err := idna.Lookup.ToASCII(h); err == nil {
				h = ascii
			}
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(h, "www."), "."))
		}
	}

	return out
}

// A domain auction landing page can return 200 with thousands of
// unrelated outbound links. Only match short, unambiguous sales titles.
var parkedDomain = regexp.MustCompile(`(?i)^(?:(?:哪里有|大量|低价|批量|出售|求购|购买|交易|热卖|高价|转让|收购|老|已|刚|注销|企业|个人|备案|注册|的|高权重|优质){0,12}域名(?:出售|买卖|购买|转让|交易|店铺|收购){1,4}|(?:大量|批量|低价)?(?:出售|收购|转让|求购)(?:老|已|备案|企业|个人|优质){0,5}域名|(?:this )?domain (?:is )?for sale|buy this domain|domain parked)$`)

func placeholderKind(title string) string {
	if parkedDomain.MatchString(strings.Trim(strings.TrimSpace(title), "!.！… ")) {
		return "unreachable"
	}
	switch strings.ToLower(strings.Trim(strings.TrimSpace(title), "!.！… ")) {
	case "making sure you're not a bot", "正在确认你是不是机器人", "bot detection", "checking your browser", "just a moment", "verify you are human", "attention required! | cloudflare", "verifying you are human":
		return "blocked"
	case "404 not found", "404 - page not found", "web server's default page", "iis windows server", "welcome to nginx", "apache2 ubuntu default page: it works", "apache2 debian default page: it works":
		return "unreachable"
	}
	return ""
}
