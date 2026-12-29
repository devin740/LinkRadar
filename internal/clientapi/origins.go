package clientapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/fetch"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/jackc/pgx/v5"
)

// Sites are not search engines. Count the union of resource and seed sites
// once, matching the public status page, with the instance visibility rule.
func (a *API) origins(ctx context.Context, f search.Filter, hide bool) (out wire.Page, err error) {
	i := &wire.Inventory{Builtin: len(crawler.DefaultSeeds), Rotation: crawler.RotationHours}
	var cfg, directory crawler.Config
	err = a.Pool.QueryRow(ctx, `WITH src AS (SELECT id,kind FROM sources WHERE enabled AND kind NOT IN ('peer','federation_push','federation_pull') AND NOT config @> '{"removed":true}')
 SELECT (SELECT count(*) FROM enabled_search_sources WHERE (cooldown_until IS NULL OR cooldown_until<=now()) AND ($1 OR id<>'search-searxng')),
 (SELECT count(*) FROM sources WHERE kind='search' AND NOT config @> '{"removed":true}'),EXISTS(SELECT FROM sources WHERE id='netsearch' AND config @> '{"external_search":true}'),count(*),count(*) FILTER(WHERE kind='search'),count(*) FILTER(WHERE kind='rss'),count(*) FILTER(WHERE kind='rss' AND id LIKE 'feed-%'),
 EXISTS(SELECT FROM src WHERE id='webcrawl'),
 EXISTS(SELECT FROM src WHERE id='directory'), EXISTS(SELECT FROM src WHERE id='github'),
 coalesce((SELECT config FROM sources WHERE id='directory'),'{}'),
 coalesce((SELECT CASE WHEN jsonb_typeof(config->'prior_seeds')='array' THEN jsonb_array_length(config->'prior_seeds') END FROM sources WHERE id='webcrawl'),0),
 coalesce((SELECT jsonb_build_object('seeds',config->'seeds','no_builtin_seeds',config->'no_builtin_seeds') FROM sources WHERE id='webcrawl'),'{}')
 FROM src`, netsearch.SearxReady()).Scan(&i.Available, &i.Adapters, &i.External, &i.Sources, &i.Engines, &i.RSS, &i.Feeds, &i.Crawler, &i.Directory, &i.Github, &directory, &i.PriorSeeds, &cfg)
	if err != nil {
		return
	}
	i.DirectorySeeds = len(cfg.CustomSeeds())
	if !directory.NoBuiltinSeeds {
		i.DirectorySeeds += len(crawler.DefaultSeeds)
	}
	if !a.Settings.Get(ctx).OnlineSearchEnabled {
		i.Available = 0
	}
	i.Scheduled = i.Sources - i.Engines
	i.DefaultSeeds = !cfg.NoBuiltinSeeds
	i.Custom = len(cfg.CustomSeeds())
	i.Configured = len(cfg.AllSeeds())
	var unique int
	err = a.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE resource_pages>0),count(*) FILTER(WHERE (discovered_from='seed' OR (auto_seed_at IS NOT NULL AND status='ok'))),count(*) FILTER(WHERE resource_pages>0 OR (discovered_from='seed' OR (auto_seed_at IS NOT NULL AND status='ok'))) FROM sites WHERE NOT ($1 AND category='adult')`, hide).Scan(&i.Websites, &i.Resources, &i.Seeds, &unique)
	if err != nil {
		return
	}
	i.Total = i.Sources + unique
	out.Inventory = i
	out.Page = f.Page
	offset := (f.Page - 1) * f.PerPage
	switch f.Category {
	case "":
		return
	case "inventory", "custom":
		list := crawler.DefaultSeeds
		if f.Category == "custom" {
			list = cfg.CustomSeeds()
		}
		needle := strings.ToLower(strings.TrimSpace(f.Tag))
		for n, raw := range list {
			title := raw
			if f.Category == "custom" {
				title = publicSeed(raw)
			}
			if !strings.Contains(strings.ToLower(title), needle) {
				continue
			}
			out.Total++
			if out.Total <= offset || len(out.Items) >= f.PerPage {
				continue
			}
			u, _ := url.Parse(title)
			var host string
			if u != nil {
				host = strings.TrimPrefix(u.Hostname(), "www.")
			}
			out.Items = append(out.Items, wire.Item{ID: fmt.Sprint(n), Title: title, Info: host, URL: title, Enabled: i.Crawler && (i.DefaultSeeds || f.Category == "custom")})
		}
	case "resources", "seeds", "websites":
		rows, e := a.Pool.Query(ctx, `SELECT id::text,coalesce(nullif(title,''),host),host,url,category,status,resource_pages,pages_crawled::text,resource_links::text,(discovered_from='seed' OR (auto_seed_at IS NOT NULL AND status='ok')),coalesce(last_crawled_at::text,''),tags,count(*) OVER()
 FROM sites WHERE NOT ($1 AND category='adult') AND ($2='websites' OR $2='resources' AND resource_pages>0 OR $2='seeds' AND (discovered_from='seed' OR (auto_seed_at IS NOT NULL AND status='ok')))
 AND ($3='' OR strpos(lower(host||' '||title),lower($3))>0) AND ($4='' OR status=$4)
 ORDER BY resource_pages DESC,inbound DESC,id LIMIT $5 OFFSET $6`, hide, f.Category, f.Tag, f.Check, f.PerPage, offset)
		if e != nil {
			return out, e
		}
		defer rows.Close()
		for rows.Next() {
			var v wire.Item
			if err = rows.Scan(&v.ID, &v.Title, &v.Info, &v.URL, &v.Detail, &v.State, &v.Count, &v.Size, &v.Boundary, &v.Current, &v.Date, &v.Tags, &out.Total); err != nil {
				return
			}
			v.Origin = "web:" + v.Info
			out.Items = append(out.Items, v)
		}
		err = rows.Err()
	default:
		return out, pgx.ErrNoRows
	}
	out.Pages = (out.Total + f.PerPage - 1) / f.PerPage
	return
}

func publicSeed(raw string) string {
	u, e := (&fetch.Fetcher{}).ValidateURL(raw, nil)
	if e != nil {
		return ""
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.ForceQuery = false
	return u.String()
}

// Config.Defaults treats zero as unset for depth and host budgets.
func crawlLimits(cfg crawler.Config) []wire.CrawlLimit {
	cfg.Defaults()
	return []wire.CrawlLimit{
		{Key: "run_minutes", Value: cfg.RunMinutes, Min: 1, Max: 55},
		{Key: "site_pages", Value: cfg.SitePages, Min: 1, Max: 500},
		{Key: "max_depth", Value: cfg.MaxDepth, Min: 1, Max: 10},
		{Key: "candidate_pages", Value: cfg.CandidatePages, Min: 1, Max: 5000},
		{Key: "candidate_max_depth", Value: cfg.CandidateMaxDepth, Min: 1, Max: 20},
		{Key: "resource_site_pages", Value: cfg.ResourceSitePages, Min: 10, Max: 1000000},
		{Key: "resource_max_depth", Value: cfg.ResourceMaxDepth, Min: 1, Max: 50},
		{Key: "new_hosts_per_page", Value: cfg.NewHostsPerPage, Min: 1, Max: 500},
		{Key: "recrawl_hours", Value: cfg.RecrawlHours, Min: 1, Max: 8760},
		{Key: "resource_recrawl_hours", Value: cfg.ResourceRecrawlHours, Min: 1, Max: 720},
		{Key: "queue_cap", Value: cfg.QueueCap, Min: 1000, Max: 50000000},
	}
}

// Return only the fields this editor owns. Never serialize the config blob,
// URL secrets, userinfo or unrelated settings into the webview.
func (a *API) discovery(ctx context.Context, id string) (out wire.Page, err error) {
	if id != "webcrawl" && id != "netsearch" {
		return out, pgx.ErrNoRows
	}
	var v wire.Item
	var cfg struct {
		crawler.Config
		crawler.DesktopLimits
		Prior    []string `json:"prior_seeds"`
		External bool     `json:"external_search"`
		Topics   []string `json:"topics"`
		Batch    int      `json:"topics_per_run"`
	}
	err = a.Pool.QueryRow(ctx, `SELECT id,xmin::text,interval_seconds,page_budget,max_concurrency,
 jsonb_build_object('seeds',config->'seeds','no_builtin_seeds',config->'no_builtin_seeds','exclude_hosts',config->'exclude_hosts','topics',config->'topics','topics_per_run',config->'topics_per_run','desktop_pages',config->'desktop_pages','desktop_workers',config->'desktop_workers',
 'prior_seeds',CASE WHEN jsonb_typeof(config->'prior_seeds')='array' THEN config->'prior_seeds' END,
 'external_search',config @> '{"external_search":true}',
 'run_minutes',config->'run_minutes',
 'site_pages',config->'site_pages',
 'max_depth',config->'max_depth',
 'candidate_pages',config->'candidate_pages',
 'candidate_max_depth',config->'candidate_max_depth',
 'resource_site_pages',config->'resource_site_pages',
 'resource_max_depth',config->'resource_max_depth',
 'new_hosts_per_page',config->'new_hosts_per_page',
 'recrawl_hours',config->'recrawl_hours',
 'resource_recrawl_hours',config->'resource_recrawl_hours',
 'queue_cap',config->'queue_cap',
 'no_render',config->'no_render', 'auto_crawl',config->'auto_crawl',
 'auto_continuous',config->'auto_continuous','auto_publish',config->'auto_publish')
 FROM sources WHERE id=$1`, id).Scan(&v.ID, &v.Revision, &v.Interval, &v.PageBudget, &v.Concurrency, &cfg)
	if err != nil {
		return
	}
	if id == "webcrawl" {
		if a.LocalID != "" {
			limits := cfg.Effective(v.PageBudget, v.Concurrency)
			v.PageBudget, v.Concurrency = limits.Pages, limits.Workers
		} else {
			v.PageBudget, v.Concurrency = 0, 0
		}
		v.Tuning = crawlLimits(cfg.Config)
		v.NoRender = cfg.NoRender
		// Only the authenticated seed editor can review migrated public URLs.
		// The old list stays inert until the user chooses entries and saves.
		for _, raw := range cfg.Prior {
			if raw != "" && len(raw) <= 2048 && publicSeed(raw) == raw {
				out.Options = append(out.Options, wire.Facet{Kind: "prior_seed", Value: raw})
			}
		}
		v.AutoCrawl, v.AutoContinuous, v.AutoPublish = &cfg.AutoCrawl, &cfg.AutoContinuous, &cfg.AutoPublish
		v.Enabled = !cfg.NoBuiltinSeeds
		for _, s := range cfg.CustomSeeds() {
			if publicSeed(s) != s || s == "" {
				return out, problem{409, "已有种子含特殊参数，请在服务端管理，避免覆盖原配置"}
			}
			v.Tags = append(v.Tags, s)
		}
		v.Description = strings.Join(cfg.ExcludeHosts, "\n")
	} else {
		v.Enabled = cfg.External
		v.Tags = cfg.Topics
		v.Count = cfg.Batch
		if v.Count == 0 {
			v.Count = 6
		}
	}
	out.Items = []wire.Item{v}
	return
}

func lines(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range strings.Split(raw, "\n") {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			out = append(out, s)
			seen[s] = true
		}
	}
	return out
}

func (a *API) setDiscovery(ctx context.Context, c wire.Command) (out wire.Page, err error) {
	if c.Scope == "engine_selection" {
		return out, problem{400, "请通过采集配置管理搜索来源"}
	}
	if c.Interval < 60 || c.Interval > 86400 {
		return out, problem{400, "采集间隔应在 60 至 86400 秒之间"}
	}
	patch := map[string]any{}
	switch c.ID {
	case "webcrawl":
		if len(c.Tuning) > 0 {
			bounds := map[string]wire.CrawlLimit{}
			for _, item := range crawlLimits(crawler.Config{}) {
				bounds[item.Key] = item
			}
			for _, x := range c.Tuning {
				rule, ok := bounds[x.Key]
				if !ok || x.Value < rule.Min || x.Value > rule.Max {
					return out, problem{400, "采集参数无效或超出范围"}
				}
				patch[x.Key] = x.Value
				delete(bounds, x.Key)
			}
			patch["no_render"] = c.NoRender
		}
		// Old clients omit these fields. Saving seeds must never change consent.
		for key, val := range map[string]*bool{"auto_crawl": c.AutoCrawl, "auto_continuous": c.AutoContinuous, "auto_publish": c.AutoPublish} {
			if val != nil {
				patch[key] = *val
			}
		}
		if c.PageBudget != 0 || c.Concurrency != 0 {
			if a.LocalID == "" || c.PageBudget < 1 || c.PageBudget > 3000 || c.Concurrency < 1 || c.Concurrency > 32 {
				return out, problem{400, "本机每轮可设 1 至 3000 页，并发 1 至 32"}
			}
			patch["desktop_pages"] = c.PageBudget
			patch["desktop_workers"] = c.Concurrency
		}
		var seeds, hosts []string
		seen := map[string]bool{}
		for _, s := range lines(c.Q) {
			if !strings.Contains(s, "://") {
				s = "https://" + s
			}
			u, e := (&fetch.Fetcher{}).ValidateURL(s, nil)
			normalized := crawler.Normalize(nil, s)
			if e != nil || !crawler.Crawlable(u) || u.Port() != "" || strings.ContainsAny(u.Path, "\\%") || len(strings.Fields(s)) != 1 || u.RawQuery != "" || u.Fragment != "" || len(s) > 2048 || normalized == "" {
				return out, problem{400, "种子须为公开网站，不含账号、查询参数或片段"}
			}
			if !seen[normalized] {
				seen[normalized] = true
				seeds = append(seeds, normalized)
				if len(seeds) > crawler.ManagedSeedLimit {
					return out, problem{400, "种子网址最多 2000 个"}
				}
			}
		}
		for _, h := range lines(strings.ToLower(c.Name)) {
			u, e := url.Parse("https://" + h)
			if e != nil || u.Hostname() != h || !strings.Contains(h, ".") || strings.ContainsAny(h, "/?#@") {
				return out, problem{400, "排除列表请每行填写一个域名"}
			}
			hosts = append(hosts, h)
		}
		patch["seeds"] = seeds
		patch["exclude_hosts"] = hosts
		patch["no_builtin_seeds"] = !c.Enabled
	case "netsearch":
		if c.External != nil {
			patch["external_search"] = *c.External
		}
		if c.Batch < 1 || c.Batch > 50 {
			return out, problem{400, "每轮主题数应在 1 至 50 之间"}
		}
		topics := lines(c.Q)
		for _, t := range topics {
			if !search.SafeKeyword(t) {
				return out, problem{400, "请填写普通主题词"}
			}
		}
		patch["topics"] = topics
		patch["topics_per_run"] = c.Batch
	default:
		return out, pgx.ErrNoRows
	}
	data, e := json.Marshal(patch)
	if e != nil {
		return out, e
	}
	tag, e := a.Pool.Exec(ctx, `WITH changed AS (UPDATE sources SET config=config||$1::jsonb,interval_seconds=$2,
 page_budget=coalesce(($1::jsonb->>'desktop_pages')::int,page_budget),
 max_concurrency=coalesce(($1::jsonb->>'desktop_workers')::int,max_concurrency),
 next_run_at=CASE WHEN id='webcrawl' THEN now() ELSE next_run_at END,
 updated_at=now() WHERE id=$3 AND xmin::text=$4 RETURNING id),
 -- All CTEs see the same pre-update snapshot. Preserve legacy mixed
 -- switches on unrelated edits. A stale revision wakes neither task.
 directory_update AS (
 UPDATE sources SET next_run_at=now(),updated_at=now(),
 config=CASE WHEN (SELECT coalesce((config->>'no_builtin_seeds')::boolean,false) FROM sources WHERE id='webcrawl')
                  IS DISTINCT FROM ($1::jsonb->>'no_builtin_seeds')::boolean
             THEN jsonb_set(config,'{no_builtin_seeds}',$1::jsonb->'no_builtin_seeds') ELSE config END
 WHERE id='directory' AND EXISTS (SELECT FROM changed WHERE id='webcrawl'))
 INSERT INTO events(kind,source_id,message) SELECT 'collect_settings',id,'桌面端修改采集设置' FROM changed`, data, c.Interval, c.ID, c.Revision)
	if e != nil {
		return out, e
	}
	if tag.RowsAffected() != 1 {
		return out, problem{409, "来源已变化，请重新打开设置"}
	}
	return
}
