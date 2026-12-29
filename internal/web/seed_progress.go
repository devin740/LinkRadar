package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/linkid"
)

type seedRow struct {
	Host, Domain                       string
	Scope, Publisher                   string
	Entries                            []string
	Custom, Loading, Published         bool
	Directory, Stage, Level, Failure   string
	HTTP, Pages, Queued, Failed, Found int
	Seen, Next                         *time.Time
	seedCounts
}

// The catalogue endpoint can be distinct from the publisher on a
// resource's source link. Label that relationship without double counting.
var feedPublisher = map[string]string{
	"api.github.com":                "github.com",
	"dl.flathub.org":                "flathub.org",
	"edgeupdates.microsoft.com":     "microsoft.com",
	"naturalearth.s3.amazonaws.com": "naturalearthdata.com",
	"ebi.ac.uk":                     "europepmc.org",
	"rss.arxiv.org":                 "arxiv.org",
	"api.archives-ouvertes.fr":      "hal.science",
}

type seedCounts struct {
	Resources, Direct, Cloud, Magnet, Other, Valid, Invalid, Pending, Unverified int
}

type seedPanel struct {
	Origin, Availability                     string
	All, With, Without, User, Builtin, Pages int
	Catalogue, Homepage                      int

	Rows                            []seedRow
	Total, Page, Prev, Next         int
	Query, Batch                    string
	Stale, Waiting, Paused          bool
	Recent, Unavailable, Refreshing bool
}

func (s *Server) seedProgress(r *http.Request, recent bool) seedPanel {
	p := seedPanel{Recent: recent, Page: 1}
	q := r.URL.Query()
	if recent && (r.URL.Path == "/admin/add-site" || r.URL.Path == "/admin/seed-progress") {
		p.Batch = q.Get("batch")
	}
	if !recent {
		p.Query = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(q.Get("seed_q"))), "www.")
		if v := q.Get("origin"); v == "custom" || v == "builtin" || v == "catalogue" || v == "homepage" {
			p.Origin = v
		}
		if v := q.Get("resources"); v == "with" || v == "without" {
			p.Availability = v
		}
	}
	if !recent || p.Batch != "" {
		n, _ := strconv.Atoi(q.Get("seed_page"))
		p.Page = max(1, n)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.loadSeedProgress(ctx, &p, s.st(ctx).CollectionPaused); err != nil {
		p.Stale = err == errStaleSeeds
		p.Unavailable = true
		p.Batch = ""
	}
	return p
}

func seedHosts(p *seedPanel, cfg crawler.Config) {
	index := map[string]int{}
	add := func(raw string, custom bool) {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if !strings.Contains(host, p.Query) {
			return
		}
		i, ok := index[host]
		if !ok {
			i = len(p.Rows)
			index[host] = i
			p.Rows = append(p.Rows, seedRow{Host: host, Domain: crawler.HostKey(u), Custom: custom})
		}
		// A dedicated reader takes priority if a site also has a homepage
		// probe. Operator entries always remain in the custom facet.
		row := &p.Rows[i]
		if !row.Custom {
			if !crawler.HomepageSeed(raw) {
				row.Scope = "资源目录"
			} else if row.Scope == "" {
				row.Scope = "仅检查首页"
			}
		}
		// Paths and queries can contain credentials. Do not display them.
		if !slices.Contains(p.Rows[i].Entries, raw) {
			p.Rows[i].Entries = append(p.Rows[i].Entries, raw)
		}
	}
	for i := len(cfg.Seeds) - 1; i >= 0; i-- {
		add(cfg.Seeds[i], true)
	}
	if !p.Recent {
		for _, raw := range crawler.DefaultSeeds {
			add(raw, false)
		}
	}
}

func seedInventory(p *seedPanel, cfg crawler.Config) {
	seedHosts(p, cfg)
	p.paginate()
}

func (p *seedPanel) paginate() {
	size := 24
	if p.Recent {
		size = 6
	}
	p.Total = len(p.Rows)
	p.Pages = max(1, (p.Total+size-1)/size)
	p.Page = min(max(1, p.Page), p.Pages)
	if p.Page > 1 {
		p.Prev = p.Page - 1
	}
	if p.Page*size < p.Total {
		p.Next = p.Page + 1
	}
	p.Rows = p.Rows[(p.Page-1)*size : min(p.Total, p.Page*size)]
}

// Use the same publisher and visibility rules as countSeedResources. Stop at
// the first visible resource per host instead of counting the entire library.
func (s *Server) filterSeeds(ctx context.Context, p *seedPanel) error {
	hosts := make([]string, 0, len(p.Rows))
	for _, r := range p.Rows {
		hosts = append(hosts, r.Host)
	}
	rows, err := s.Pool.Query(ctx, `SELECT h FROM unnest($1::text[]) hosts(h) CROSS JOIN LATERAL (
 SELECT 1 FROM link_occurrences o
 CROSS JOIN LATERAL (SELECT resource_id FROM resource_links WHERE id=o.link_id AND status='active' LIMIT 1) l
 CROSS JOIN LATERAL (SELECT 1 FROM resources WHERE id=l.resource_id AND status='published' LIMIT 1) r
 WHERE (o.source_id='webcrawl' OR o.source_id LIKE 'web:%')
 AND regexp_replace(lower(split_part(o.page_url,'/',3)),'^www[.]','')=h LIMIT 1
) seen`, hosts)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return err
		}
		found[host] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	filtered := p.Rows[:0]
	for _, row := range p.Rows {
		has := found[row.Host]
		row.Published = has
		matchOrigin := p.Origin == "" ||
			p.Origin == "custom" && row.Custom ||
			p.Origin == "builtin" && !row.Custom ||
			p.Origin == "catalogue" && row.Scope == "资源目录" ||
			p.Origin == "homepage" && row.Scope == "仅检查首页"
		matchResource := p.Availability == "" || (p.Availability == "with") == has
		if matchOrigin {
			p.All++
			if has {
				p.With++
			} else {
				p.Without++
			}
		}
		if matchResource {
			if row.Custom {
				p.User++
			} else {
				p.Builtin++
				if row.Scope == "资源目录" {
					p.Catalogue++
				} else {
					p.Homepage++
				}
			}
		}
		if matchOrigin && matchResource {
			filtered = append(filtered, row)
		}
	}
	p.Rows = filtered
	return nil
}

func (s *Server) loadSeedProgress(ctx context.Context, p *seedPanel, paused bool) error {
	p.Paused = paused
	var cfg, dir crawler.Config
	var enabled, dirEnabled bool
	var cooldown, nextRun *time.Time
	if err := s.Pool.QueryRow(ctx, `SELECT w.config,w.enabled,w.cooldown_until,w.next_run_at,coalesce(d.config,'{}'::jsonb),coalesce(d.enabled,false)
 FROM sources w LEFT JOIN sources d ON d.id='directory' WHERE w.id='webcrawl'`).Scan(&cfg, &enabled, &cooldown, &nextRun, &dir, &dirEnabled); err != nil {
		return err
	}
	if p.Batch != "" {
		selected, err := batchSeeds(cfg.Seeds, p.Batch)
		if err != nil {
			return err
		}
		cfg.Seeds = selected
	}
	now := time.Now()
	seedHosts(p, cfg)
	if !p.Recent {
		if err := s.filterSeeds(ctx, p); err != nil {
			return err
		}
	}
	p.paginate()
	if len(p.Rows) == 0 {
		return nil
	}
	cfg.Defaults()
	hosts, domains := []string{}, []string{}
	byHost := map[string]*seedRow{}
	for i := range p.Rows {
		row := &p.Rows[i]
		hosts = append(hosts, row.Host)
		domains = append(domains, row.Domain)
		byHost[row.Host] = row
	}
	// Directory entries use the registrable domain. Page history and occurrences
	// are scoped to the actual publisher host, so sibling services stay distinct.
	rows, err := s.Pool.Query(ctx, `SELECT h,coalesce(s.status,''),coalesce(d.reason,''),d.checked_at,
 a.pages,a.queued,a.failed,a.succeeded,a.found,a.seen,a.due,coalesce(a.http,0),coalesce(a.state,''),coalesce(a.reason,''),
 EXISTS(SELECT FROM site_activity WHERE host=h AND engine='webcrawl' AND started_at>now()-interval '5 minutes') OR a.running,
 EXISTS(SELECT FROM site_activity WHERE host=h AND engine='directory' AND started_at>now()-interval '1 minute')
 FROM unnest($1::text[],$2::text[]) x(h,k)
 LEFT JOIN sites s ON s.host=k LEFT JOIN directory_frontier d ON d.host=k
 CROSS JOIN LATERAL (
 SELECT count(*) FILTER(WHERE fetched_at IS NOT NULL) pages,count(*) FILTER(WHERE state='queued') queued,
 count(*) FILTER(WHERE state='failed') failed,count(*) FILTER(WHERE state='done') succeeded,coalesce(sum(found_links),0) found,max(fetched_at) seen,
 min(next_at) FILTER(WHERE state='queued' OR validator_profile='publisher-v2') due,
 (array_agg(http_status ORDER BY fetched_at DESC NULLS LAST) FILTER(WHERE fetched_at IS NOT NULL OR error<>''))[1] http,
 (array_agg(state ORDER BY fetched_at DESC NULLS LAST) FILTER(WHERE fetched_at IS NOT NULL OR state IN ('skipped','failed') OR error<>''))[1] state,
 (array_agg(left(error,300) ORDER BY fetched_at DESC NULLS LAST) FILTER(WHERE fetched_at IS NOT NULL OR state IN ('skipped','failed') OR error<>''))[1] reason,
 coalesce(bool_or(state='running' AND lease_until>now()),false) running
 FROM crawl_frontier WHERE host=k AND regexp_replace(lower(split_part(url,'/',3)),'^www[.]','')=h
 ) a`, hosts, domains)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var host, status, reason, state, failure string
		var checked *time.Time
		var running, probing bool
		var succeeded int
		var a seedRow
		if err := rows.Scan(&host, &status, &reason, &checked, &a.Pages, &a.Queued, &a.Failed, &succeeded, &a.Found, &a.Seen, &a.Next, &a.HTTP, &state, &failure, &running, &probing); err != nil {
			return err
		}
		old := byHost[host]
		a.Host, a.Domain, a.Custom, a.Entries = host, old.Domain, old.Custom, old.Entries
		a.Published = old.Published
		if !a.Custom {
			a.Scope = old.Scope
			if a.Found > 0 {
				a.Publisher = feedPublisher[a.Host]
			}
			// Removed custom URLs can still exist in the historical frontier.
			a.Queued = 0
		}
		switch {
		case status == "hidden":
			a.Directory = "已隐藏"
		case status == "blocked":
			a.Directory = "已阻止"
		case probing:
			a.Directory = "检查中"
		case status == "ok":
			a.Directory = "已收录"
		case !dirEnabled || (!a.Custom && dir.NoBuiltinSeeds):
			a.Directory = "已停用"
		case excludedSeed(a, dir):
			a.Directory = "已排除"
		case reason == "robots":
			a.Directory = "按 robots.txt 跳过"
		case reason == "noindex":
			a.Directory = "noindex"
		case reason == "quality":
			a.Directory = "质量不足"
		case reason == "duplicate":
			a.Directory = "重复"
		case checked != nil && reason != "" || status == "unreachable":
			a.Directory = "访问失败"
		case status == "pending":
			a.Directory = "已登记"
		default:
			a.Directory = "待检查"
		}
		switch {
		case status == "hidden" || status == "blocked":
			a.Stage = a.Directory
		case excludedSeed(a, cfg):
			a.Stage = "已排除"
		case running:
			a.Stage = "采集中"
			a.Level = "live"
		case paused:
			a.Stage = "已暂停"
		case !enabled || cfg.NoExtract || (!a.Custom && cfg.NoBuiltinSeeds):
			a.Stage = "已停用"
		case cooldown != nil && cooldown.After(now):
			a.Stage = "冷却中"
		case a.Queued > 0:
			a.Stage = "排队中"
		case state == "skipped" && failure == "noindex":
			a.Stage = "noindex"
		case state == "skipped" && strings.Contains(failure, "robots"):
			a.Stage = "按 robots.txt 跳过"
		case state == "skipped":
			a.Stage = "已跳过"
		case state == "failed" && failure == "robots fetch failed" && succeeded == 0:
			a.Stage = "robots.txt 读取失败"
			a.Level = "bad"
		case state == "failed" && succeeded > 0:
			a.Stage = "部分页面失败"
		case state == "failed":
			a.Stage = "访问失败"
			a.Level = "bad"
		case a.Seen == nil:
			a.Stage = "待检查"
		case a.Found == 0:
			a.Stage = "未发现资源链接"
		default:
			a.Stage = "已发现链接"
			a.Level = "good"
		}
		if state == "failed" || state == "queued" || state == "skipped" {
			a.Failure = seedFailure(failure)
			if a.Failure == a.Stage {
				a.Failure = ""
			}
		}
		if a.Stage == "排队中" || a.Stage == "冷却中" {
			p.Waiting = true
			for _, due := range []*time.Time{nextRun, cooldown} {
				if due != nil && (a.Next == nil || due.After(*a.Next)) {
					a.Next = due
				}
			}
		} else {
			a.Next = nil
		}
		if a.Next != nil && !a.Next.After(now) {
			a.Next = nil
		}
		*old = a
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.inventoryCounts(ctx, p, byHost, hosts)
	return nil
}

// Fetch errors may include a full URL, tokens and local network details.
// Render only a known reason and the numeric HTTP status.
func seedFailure(raw string) string {
	msg := strings.ToLower(raw)
	switch {
	case strings.Contains(msg, "robots.txt disallows"):
		return "按 robots.txt 跳过"
	case strings.HasPrefix(msg, "robots"):
		return "robots.txt 读取失败"
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"):
		return "访问超时"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "dns"):
		return "域名解析失败"
	case strings.Contains(msg, "certificate"), strings.Contains(msg, "x509"):
		return "证书验证失败"
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "connection reset"), strings.Contains(msg, "network is unreachable"):
		return "网络连接失败"
	}
	return ""
}

// The expensive first-page publisher totals are already warmed and persisted.
// Reuse them for every overlapping view, including searches and filtered pages.
// A live existence probe overrides a stale zero (or stale positive) snapshot.
func (s *Server) inventoryCounts(ctx context.Context, p *seedPanel, byHost map[string]*seedRow, hosts []string) {
	if p.Recent {
		s.applySeedCounts(ctx, p, byHost, hosts, false)
		return
	}
	publishers := firstPublisherHosts()
	visible := make(map[string]*seedRow)
	var other []string
	for _, h := range hosts {
		row := byHost[h]
		if !row.Published {
			continue
		}
		if !row.Custom && slices.Contains(publishers, h) {
			visible[h] = row
		} else {
			other = append(other, h)
		}
	}
	if len(visible) > 0 {
		s.applySeedCounts(ctx, p, visible, publishers, true)
		for _, h := range publishers {
			if row := visible[h]; row != nil && !row.Loading && row.Resources == 0 {
				other = append(other, h)
			}
		}
	}
	if len(other) > 0 {
		s.applySeedCounts(ctx, p, byHost, other, false)
	}
}

func firstPublisherHosts() []string {
	p := seedPanel{Page: 1}
	seedInventory(&p, crawler.Config{})
	hosts := make([]string, 0, len(p.Rows))
	for _, row := range p.Rows {
		hosts = append(hosts, row.Host)
	}
	return hosts
}

// Only this fixed list of built-in publishers is persisted. Never include a
// submitted URL, an administrator's filter or a list of private seed hosts.
type publisherSnapshot struct {
	Revision string
	Counts   map[string]seedCounts
}

func (s *Server) applySeedCounts(ctx context.Context, p *seedPanel, byHost map[string]*seedRow, hosts []string, front bool) {
	ttl := 5 * time.Second
	if !p.Recent && len(hosts) > 6 {
		ttl = time.Minute
	}
	revision := seedRevision(hosts)
	key := "seed-counts:" + revision
	if !p.Recent {
		key += "-visible"
	}
	if front {
		key = "seed-counts:publishers"
	}
	cachedValue(s, key, ttl, false, true, func(ctx context.Context) (map[string]seedCounts, error) {
		at := time.Now()
		counts, err := s.countSeedResources(ctx, hosts)
		if front && err == nil {
			s.saveDashboard(ctx, "publishers", at, publisherSnapshot{revision, counts})
		}
		return counts, err
	})
	s.cache.mu.Lock()
	entry := s.cache.m[key]
	var ready chan struct{}
	if entry != nil && entry.refreshing && (!front || entry.v == nil) {
		ready = entry.ready
	}
	s.cache.mu.Unlock()
	if ready != nil {
		select {
		case <-ready:
		case <-ctx.Done():
		case <-time.After(180 * time.Millisecond):
		}
	}
	var counts map[string]seedCounts
	var pending bool
	s.cache.mu.Lock()
	if e := s.cache.m[key]; e != nil {
		counts, _ = e.v.(map[string]seedCounts)
		pending = e.refreshing
	}
	s.cache.mu.Unlock()
	p.Refreshing = p.Refreshing || pending
	for _, host := range hosts {
		row := byHost[host]
		if row == nil || front && row.Custom {
			continue
		}
		if counts == nil {
			row.Loading = true
			if !pending {
				row.Stage = "暂时无法读取采集进度"
			}
			continue
		}
		row.seedCounts = counts[host]
		if row.Resources > 0 && (row.Stage == "已发现链接" || row.Stage == "未发现资源链接" || row.Stage == "待检查") {
			row.Stage = "已收录"
			row.Level = "good"
		}
	}
}

func excludedSeed(a seedRow, cfg crawler.Config) bool {
	for _, h := range crawler.ExcludedHosts(cfg.ExcludeHosts) {
		if a.Host == h || strings.HasSuffix(a.Host, "."+h) {
			return true
		}
	}
	return false
}

func (s *Server) countSeedResources(ctx context.Context, hosts []string) (map[string]seedCounts, error) {
	var drives []string
	for provider := range linkid.ProviderNames {
		if provider != linkid.Direct && provider != linkid.Magnet && provider != linkid.ED2K && !linkid.IsLandingPage(provider) {
			drives = append(drives, provider)
		}
	}
	// Small batches need point lookups. Large inventories can account for
	// most of a library, so allow a single hash or merge join instead.
	joins := ` JOIN resource_links l ON l.id=o.link_id AND l.status='active'
	JOIN resources r ON r.id=l.resource_id AND r.status='published'`
	if len(hosts) <= 6 {
		joins = ` CROSS JOIN LATERAL (SELECT resource_id,provider,check_state FROM resource_links
                     WHERE id=o.link_id AND status='active' LIMIT 1) l
 CROSS JOIN LATERAL (SELECT id FROM resources WHERE id=l.resource_id AND status='published' LIMIT 1) r
`
	}
	rows, err := s.Pool.Query(ctx, `WITH origins AS MATERIALIZED (
 SELECT h,l.link_id FROM unnest($1::text[]) AS hosts(h)
 CROSS JOIN LATERAL (
 SELECT DISTINCT link_id FROM link_occurrences WHERE (source_id='webcrawl' OR source_id LIKE 'web:%')
 AND regexp_replace(lower(split_part(page_url,'/',3)),'^www[.]','')=h
 ) l)
 SELECT h,count(DISTINCT r.id),count(*) FILTER(WHERE provider='direct'),
 count(*) FILTER(WHERE provider=ANY($2)),count(*) FILTER(WHERE provider='magnet'),count(*),
 count(*) FILTER(WHERE check_state='valid'),count(*) FILTER(WHERE check_state='invalid'),
 count(*) FILTER(WHERE check_state='unchecked' AND provider<>'magnet')
 FROM origins o
`+joins+` GROUP BY h`, hosts, drives)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]seedCounts{}
	for rows.Next() {
		var h string
		var n int
		var v seedCounts
		if err := rows.Scan(&h, &v.Resources, &v.Direct, &v.Cloud, &v.Magnet, &n, &v.Valid, &v.Invalid, &v.Pending); err != nil {
			return nil, err
		}
		v.Other = n - v.Direct - v.Cloud - v.Magnet
		v.Unverified = n - v.Valid - v.Invalid - v.Pending
		out[h] = v
	}
	return out, rows.Err()
}

func (s *Server) recentSeeds(w http.ResponseWriter, r *http.Request) {
	lang, _ := s.uiLanguage(r)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	name := "seed-table"
	if r.URL.Query().Get("inventory") == "1" {
		name = "seed-inventory"
	}
	_ = s.pages[lang]["status"].ExecuteTemplate(w, name, s.seedProgress(r, name == "seed-table"))
}
