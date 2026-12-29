package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/seed"
	"github.com/jackc/pgx/v5"
)

// 采集设置: one page for everything that controls collection — the whole-web crawler, the
// keyword harvesting, each search engine, and the site sources. Values are stored on the
// source rows (and the crawler's JSON config) and take effect on the next run.

type collectSource struct {
	ID, Name, Kind, Status, BaseURL     string
	Enabled, Backfill                   bool
	IntervalMin, IntervalSec, RequestMS int
	PageBudget, Concurrency             int
	Config                              map[string]any
	LastError                           string
}

func (s *Server) loadCollectSources(r *http.Request) (map[string]*collectSource, []*collectSource, []*collectSource) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id, name, kind, status, base_url, enabled, backfill_enabled, interval_seconds, request_interval_ms,
		page_budget, max_concurrency, config, last_error FROM sources ORDER BY kind, id`)
	byID := map[string]*collectSource{}
	var engines, sites []*collectSource
	if err != nil {
		return byID, nil, nil
	}
	defer rows.Close()
	for rows.Next() {
		c := &collectSource{}
		var iv int
		var raw []byte
		if rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Status, &c.BaseURL, &c.Enabled, &c.Backfill, &iv, &c.RequestMS, &c.PageBudget, &c.Concurrency, &raw, &c.LastError) != nil {
			continue
		}
		c.IntervalSec = iv
		c.IntervalMin = max(1, iv/60)
		_ = json.Unmarshal(raw, &c.Config)
		if isNative(r.Context()) && (c.ID == "webcrawl" || c.ID == "directory") {
			var limits crawler.DesktopLimits
			_ = json.Unmarshal(raw, &limits)
			limits = limits.Effective(c.PageBudget, c.Concurrency)
			c.PageBudget, c.Concurrency = limits.Pages, limits.Workers
		}
		byID[c.ID] = c
		switch c.Kind {
		case "search":
			if c.Config["removed"] == true {
				continue
			}
			c.Name = strings.TrimPrefix(strings.TrimPrefix(c.Name, "网盘搜索 · "), "磁力搜索 · ")
			engines = append(engines, c)
		case "site", "sitemap", "rss", "bitmagnet", "native_dht", "metadata":
			sites = append(sites, c)
		}
	}
	return byID, engines, sites
}

func (s *Server) directoryReasons() map[string]int {
	return cached(s, "directory-reasons", time.Minute, func(ctx context.Context) (map[string]int, error) {
		rows, err := s.Pool.Query(ctx, `SELECT reason,count(*) FROM directory_frontier WHERE checked_at>now()-interval '24 hours' AND reason<>'' GROUP BY 1`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		reasons := map[string]int{}
		for rows.Next() {
			var reason string
			var n int
			if err := rows.Scan(&reason, &n); err != nil {
				return nil, err
			}
			reasons[reason] = n
		}
		return reasons, rows.Err()
	})
}

func (s *Server) adminDirectoryReasons(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	reasons := s.directoryReasons()
	if reasons == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	lang, _ := s.uiLanguage(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.pages[lang]["admin_collect"].ExecuteTemplate(w, "directory-reasons", reasons)
}

type automaticProgress struct {
	Checked, Productive, Pending                 int64
	Leads, Indexed, Links, Projects, NewProjects int64
}

// Attribute a link only to the automatic page that first inserted it. A
// rediscovery of a link from another provider or a manual seed is not new.
// Count pending GitHub leads separately from successful new inserts. Both
// are scoped to discovered/probed sites, excluding GitHub's own search.
func (s *Server) automaticProgress(ctx context.Context) (*automaticProgress, error) {
	var p automaticProgress
	err := s.Pool.QueryRow(ctx, `WITH recent AS (SELECT now()-interval '24 hours' AS since),
	 leads AS (SELECT d.host, s.first_seen_at FROM directory_frontier d
	  LEFT JOIN sites s ON s.host=d.host AND s.status='ok'
	  WHERE d.resource_lead AND d.queued_at >= (SELECT since FROM recent))
	 SELECT count(*), count(*) FILTER (WHERE s.auto_seed_at IS NOT NULL AND s.status='ok'),
	  (SELECT count(*) FROM crawl_frontier WHERE automatic AND state IN ('queued','running')),
	  (SELECT count(*) FROM leads),
	  (SELECT count(*) FROM leads WHERE first_seen_at >= (SELECT since FROM recent)),
	  (SELECT count(DISTINCT o.link_id) FROM link_occurrences o
	   JOIN resource_links l ON l.id=o.link_id AND l.created_at=o.first_seen_at
	   JOIN crawl_frontier f ON f.url=o.page_url AND f.automatic AND o.source_id='web:'||f.host
	   WHERE o.source_id LIKE 'web:%' AND o.first_seen_at >= (SELECT since FROM recent)),
	  (SELECT count(*) FROM repo_discoveries r JOIN directory_frontier v ON v.host=r.discovered_from
	   WHERE (v.resource_lead OR v.probed_at IS NOT NULL) AND r.discovered_at >= (SELECT since FROM recent)),
	  (SELECT coalesce(sum((stats->>'site_projects')::int),0) FROM crawl_runs
	   WHERE source_id='github' AND finished_at >= (SELECT since FROM recent))
	 FROM directory_frontier d JOIN sites s ON s.host=d.host WHERE d.probed_at IS NOT NULL`).
		Scan(&p.Checked, &p.Productive, &p.Pending, &p.Leads, &p.Indexed, &p.Links, &p.Projects, &p.NewProjects)
	return &p, err
}

func (s *Server) adminCollect(w http.ResponseWriter, r *http.Request) {
	byID, engines, sites := s.loadCollectSources(r)
	paging := workbenchPaging(r)
	if paging != nil {
		filtered := sites[:0]
		for _, site := range sites {
			if paging.matches(site.Enabled, site.ID+" "+site.Name+" "+site.Kind) {
				filtered = append(filtered, site)
			}
		}
		first, last := paging.bounds(len(filtered))
		sites = filtered[first:last]
	}
	var cc crawler.Config
	if c := byID["webcrawl"]; c != nil {
		b, _ := json.Marshal(c.Config)
		_ = json.Unmarshal(b, &cc)
	}
	var dc crawler.Config
	if c := byID["directory"]; c != nil {
		b, _ := json.Marshal(c.Config)
		_ = json.Unmarshal(b, &dc)
	}
	dc.Defaults()
	// This report scans the last day of the discovery queue. Browser
	// settings do not need it until the disclosure is opened. The native
	// workbench and no-script fallback render the report in one response.
	var reasons map[string]int
	inlineReasons := isNative(r.Context()) || r.URL.Query().Get("reasons") == "1"
	if inlineReasons {
		reasons = s.directoryReasons()
	}
	var pending int
	_ = s.Pool.QueryRow(r.Context(), "SELECT count(*) FROM repo_discoveries").Scan(&pending)
	eff := cc
	eff.Defaults()
	var auto *automaticProgress
	if byID["webcrawl"] != nil && byID["directory"] != nil {
		auto = cached(s, "automatic-progress", 30*time.Second, s.automaticProgress)
	}
	st := s.st(r.Context())
	topics := ""
	if c := byID["netsearch"]; c != nil {
		if t, ok := c.Config["topics"].([]any); ok {
			var lines []string
			for _, v := range t {
				if s, ok := v.(string); ok {
					lines = append(lines, s)
				}
			}
			topics = strings.Join(lines, "\n")
		}
	}
	s.render(w, r, "admin_collect", "采集设置", map[string]any{
		"BuiltinRev": builtinRevision(cc.NoBuiltinSeeds, dc.NoBuiltinSeeds), "MixedBuiltin": byID["directory"] != nil && cc.NoBuiltinSeeds != dc.NoBuiltinSeeds,
		"Paging": paging, "MissingRenderer": isNative(r.Context()) && s.Cfg.BrowserURL == "", "Crawler": byID["webcrawl"], "CC": eff, "AutoProgress": auto, "Seeds": strings.Join(cc.CustomSeeds(), "\n"), "Exclude": strings.Join(cc.ExcludeHosts, "\n"),
		"SearxReady": netsearch.SearxReady(), "TorznabReady": netsearch.TorznabURL() != "", "OnlineEnabled": st.OnlineSearchEnabled, "Global": st, "DC": dc, "Directory": byID["directory"], "PendingRepos": pending, "DirectoryReasons": reasons, "InlineReasons": inlineReasons, "DirectoryExclude": strings.Join(dc.ExcludeHosts, "\n"), "DownloadPaths": strings.Join(cc.DownloadPaths, "\n"), "Revision": seedRevision(cc.Seeds), "Builtin": len(crawler.DefaultSeeds), "GitHub": byID["github"], "Harvest": byID["netsearch"], "Topics": topics, "Engines": engines, "Sites": sites,
	})
}

func (s *Server) adminCollectUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效表单或内容过长", 400)
		return
	}
	num := func(k string, def, lo, hi int) int { return max(lo, min(hi, atoiDefault(r.FormValue(k), def))) }
	on := func(k string) bool { return r.FormValue(k) == "on" }
	var err error
	msg := "已保存，下一轮运行生效"
	switch r.FormValue("section") {
	case "import-collectors":
		var n int
		n, err = seed.ImportCollectors(ctx, s.Pool, r.FormValue("collectors"), on("confirm_enable"))
		msg = fmt.Sprintf("已添加 %d 个采集来源，已存在的来源保持原设置", n)
	case "seeds":
		var seeds []string
		seeds, err = parseSeeds(r.PostFormValue("seeds"))
		if err == nil {
			_, err = s.saveSeeds(r, seeds, false)
		}
	case "automatic":
		limit := atoiDefault(r.PostFormValue("auto_sites"), 0)
		if limit < 1 || limit > 96 {
			http.Error(w, "每轮新增网站数应为 1 至 96", http.StatusBadRequest)
			return
		}
		cfg := map[string]any{
			"auto_crawl": r.PostFormValue("auto_crawl") == "on", "auto_sites": limit,
			"auto_continuous": r.PostFormValue("auto_continuous") == "on",
			"auto_publish":    r.PostFormValue("auto_publish") == "on",
		}
		b, _ := json.Marshal(cfg)
		var id string
		err = s.Pool.QueryRow(ctx, `WITH changed AS (
		 UPDATE sources SET config=config||$1::jsonb,next_run_at=now(),updated_at=now()
		 WHERE id='webcrawl' AND kind='webcrawl' RETURNING id
		), wake AS (UPDATE sources SET next_run_at=now() WHERE id='directory' AND EXISTS(SELECT FROM changed))
		SELECT id FROM changed`, b).Scan(&id)
	case "directory":
		cfg := map[string]any{"no_cross": !on("cross"), "no_projects": !on("projects"), "site_pages": num("site_pages", 2, 1, 4), "max_depth": num("max_depth", 4, 1, 12), "min_quality": num("min_quality", 30, 1, 100), "new_hosts_per_page": num("breadth", 40, 1, 100), "queue_cap": num("queue_cap", 400000, 1000, 1000000), "recrawl_hours": num("recrawl_hours", 336, 6, 8760), "exclude_hosts": splitLines(strings.ToLower(r.FormValue("exclude")))}
		workers, pages := num("concurrency", 16, 1, 24), num("pages_per_run", 400, 1, 1000)
		if isNative(ctx) {
			cfg["desktop_workers"] = workers
			cfg["desktop_pages"] = pages
		}
		b, _ := json.Marshal(cfg)
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=$1,max_concurrency=$2,page_budget=$3,request_interval_ms=$4,interval_seconds=$5, config=config||$6::jsonb,next_run_at=now(),updated_at=now() WHERE id='directory' AND kind='directory'`, on("enabled"), workers, pages, num("host_interval_ms", 2000, 1000, 60000), num("run_interval", 60, 60, 3600), string(b))
	case "crawler":
		var paths []string
		for _, raw := range strings.Fields(r.FormValue("download_paths")) {
			u, e := url.Parse(raw)
			if e != nil || u.User != nil || u.Host == "" || !crawler.Crawlable(u) || u.Port() != "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") || strings.Contains(u.Path, "..") {
				http.Error(w, "下载路径需填写以 / 结尾的完整网址", 400)
				return
			}
			paths = append(paths, u.String())
		}
		cfg := map[string]any{
			"download_paths": paths, "no_extract": on("no_extract"), "review_first": on("review_first"),
			"exclude_hosts": splitLines(strings.ToLower(r.FormValue("exclude"))),
			"site_pages":    num("site_pages", 8, 1, 500), "candidate_pages": num("candidate_pages", 150, 1, 5000),
			"resource_site_pages": num("resource_site_pages", 20000, 10, 1000000), "max_depth": num("max_depth", 1, 0, 10),
			"candidate_max_depth": num("candidate_max_depth", 3, 0, 20), "resource_max_depth": num("resource_max_depth", 8, 0, 50),
			"new_hosts_per_page": num("new_hosts_per_page", 40, 0, 500), "recrawl_hours": num("recrawl_hours", 336, 1, 24*365),
			"resource_recrawl_hours": num("resource_recrawl_hours", 6, 1, 24*30), "queue_cap": num("queue_cap", 400000, 1000, 50000000),
			"run_minutes": num("run_minutes", 8, 1, 55), "no_render": !on("render"),
		}
		concurrency, pages := num("concurrency", 32, 1, 64), num("pages_per_run", 3000, 50, 50000)
		if isNative(ctx) {
			concurrency, pages = num("concurrency", 4, 1, 32), num("pages_per_run", 120, 1, 3000)
			cfg["desktop_pages"], cfg["desktop_workers"] = pages, concurrency
		}
		b, _ := json.Marshal(cfg)
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=$1, max_concurrency=$2, page_budget=$3, request_interval_ms=$4, interval_seconds=$5,
			config = (config - 'international') || $6::jsonb, next_run_at=now(),updated_at=now() WHERE id='webcrawl'`,
			on("enabled"), concurrency, pages, num("host_interval_ms", 3000, 500, 60000),
			num("run_interval", 60, 60, 3600), string(b))
	case "harvest":
		lang := r.FormValue("topic_language")
		if !validLanguage(lang) {
			http.Error(w, "无效语言", 400)
			return
		}
		topics := splitLinesKeep(r.FormValue("topics"))
		b, _ := json.Marshal(map[string]any{"topic_language": lang, "topics": topics, "topics_per_run": num("topics_per_run", 6, 1, 50)})
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=$1, interval_seconds=$2, config = config || $3::jsonb, updated_at=now() WHERE id='netsearch'`,
			on("enabled"), num("interval_min", 15, 1, 1440)*60, string(b))
	case "github":
		// Older clients submit negative checkboxes. Only invert the explicitly
		// versioned, positive choices in the new form.
		noWeb, noRelease := on("no_web_repos"), on("no_release")
		if r.PostFormValue("github_options") == "positive" {
			noWeb, noRelease = !on("web_repos"), !on("releases")
		}
		cfg := map[string]any{"admin_set": true, "no_web_repos": noWeb, "no_release": noRelease, "request_budget": num("request_budget", 80, 8, 80)}
		if tok := strings.TrimSpace(r.FormValue("token")); tok != "" {
			cfg["token"] = tok
		}
		if r.FormValue("clear_token") == "on" {
			cfg["token"] = ""
		}
		b, _ := json.Marshal(cfg)
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=$1, config = config || $2::jsonb, interval_seconds=$3,next_run_at=now(),updated_at=now() WHERE id='github'`, on("enabled"), string(b), num("github_interval", 2, 2, 1440)*60)
	case "engines":
		entries, parseErr := netsearch.ParseSources(r.FormValue("custom_search"))
		if parseErr != nil {
			err = parseErr
			break
		}
		online := on("external_search")
		_, engines, _ := s.loadCollectSources(r)
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			for _, e := range engines {
				if !r.PostForm.Has("seen_" + e.ID) {
					continue
				}
				if on("remove_" + e.ID) {
					// Keep foreign keys pointing to this source intact, erase its endpoint.
					if _, err := tx.Exec(ctx, `UPDATE sources SET enabled=false,base_url='',name='已移除',config='{"removed":true}'::jsonb,updated_at=now() WHERE id=$1 AND kind='search'`, e.ID); err != nil {
						return err
					}
					continue
				}
				if _, err := tx.Exec(ctx, `UPDATE sources SET enabled=$2, updated_at=now() WHERE id=$1`, e.ID, on("engine_"+e.ID)); err != nil {
					return err
				}
			}
			for _, cfg := range entries {
				engine := cfg.Engine()
				raw, _ := json.Marshal(cfg)
				if _, err := tx.Exec(ctx, `INSERT INTO sources(id,kind,name,base_url,config,enabled,capabilities)
                    VALUES($1,'search',$2,$3,$4,true,ARRAY['search'])
                    ON CONFLICT(id) DO UPDATE SET config=excluded.config,base_url=excluded.base_url,name=excluded.name,
                      enabled=true,updated_at=now(),cooldown_until=NULL WHERE sources.kind='search'`,
					netsearch.SourceID(engine.ID()), engine.Name(), cfg.URL, raw); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO settings(key,value) VALUES('app',jsonb_build_object('online_search_enabled',$1::boolean))
                ON CONFLICT(key) DO UPDATE SET value=settings.value||excluded.value`, online); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE sources SET config=config || jsonb_build_object('external_search',$1::boolean), updated_at=now() WHERE id='netsearch'`, on("external_search")); err != nil {
				return err
			}
			if r.FormValue("reset_cooldown") == "1" {
				msg = "已保存，并解除了所有引擎的冷却"
				_, err := tx.Exec(ctx, `UPDATE sources SET cooldown_until=NULL, consecutive_failures=0, status='idle' WHERE kind='search'`)
				return err
			}
			return nil
		})
		if err == nil && s.Settings != nil {
			s.Settings.Invalidate()
		}
	case "sites":
		_, _, sites := s.loadCollectSources(r)
		// New forms submit seconds. For old clients only apply changed minute
		// values so saving another source cannot round 20s or 90s to 1m.
		// Omitted IDs belong to other pages or were added since the view loaded.
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			for _, c := range sites {
				seconds := c.IntervalSec
				switch {
				case r.PostForm.Has("seconds_" + c.ID):
					minimum := 60
					if c.ID == "native-dht" {
						minimum = 10
					}
					seconds = num("seconds_"+c.ID, c.IntervalSec, minimum, 7*86400)
				case r.PostForm.Has("interval_" + c.ID):
					if minutes := num("interval_"+c.ID, c.IntervalMin, 1, 7*1440); minutes != c.IntervalMin {
						seconds = minutes * 60
					}
				default:
					continue
				}
				if _, e := tx.Exec(ctx, `UPDATE sources SET enabled=$2,interval_seconds=$3,backfill_enabled=$4,updated_at=now() WHERE id=$1`,
					c.ID, on("enabled_"+c.ID), seconds, on("backfill_"+c.ID)); e != nil {
					return e
				}
			}
			return nil
		})
	default:
		err = errors.New("未知设置项")
	}
	if err != nil {
		rejectFlash(w, r, "/admin/collect#"+r.FormValue("section"), "保存失败："+err.Error())
		return
	} else {
		s.event(ctx, "collect_settings", "", "管理员修改采集设置："+r.FormValue("section"), map[string]string{"by": adminName(r)})
	}
	redirectFlash(w, r, "/admin/collect#"+r.FormValue("section"), msg)
}

// splitLinesKeep splits on new lines only (keywords may contain spaces).
func splitLinesKeep(v string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range strings.Split(v, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !seen[l] && len([]rune(l)) <= 40 {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}
