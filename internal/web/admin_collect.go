package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/jackc/pgx/v5"
)

// 采集设置: one page for everything that controls collection — the whole-web crawler, the
// keyword harvesting, each search engine, and the site sources. Values are stored on the
// source rows (and the crawler's JSON config) and take effect on the next run.

type collectSource struct {
	ID, Name, Kind, Status, BaseURL string
	Enabled, Backfill               bool
	IntervalMin, RequestMS          int
	PageBudget, Concurrency         int
	Config                          map[string]any
	LastError                       string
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
		c.IntervalMin = iv / 60
		_ = json.Unmarshal(raw, &c.Config)
		if isNative(r.Context()) && c.ID == "webcrawl" {
			var limits crawler.DesktopLimits
			_ = json.Unmarshal(raw, &limits)
			limits = limits.Effective(c.PageBudget, c.Concurrency)
			c.PageBudget, c.Concurrency = limits.Pages, limits.Workers
		}
		byID[c.ID] = c
		switch c.Kind {
		case "search":
			c.Name = strings.TrimPrefix(strings.TrimPrefix(c.Name, "网盘搜索 · "), "磁力搜索 · ")
			engines = append(engines, c)
		case "site", "sitemap", "rss", "bitmagnet", "native_dht":
			sites = append(sites, c)
		}
	}
	return byID, engines, sites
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
	eff := cc
	eff.Defaults()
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
		"Paging": paging, "MissingRenderer": isNative(r.Context()) && s.Cfg.BrowserURL == "", "Crawler": byID["webcrawl"], "CC": eff, "Seeds": strings.Join(cc.CustomSeeds(), "\n"), "Exclude": strings.Join(cc.ExcludeHosts, "\n"),
		"SearxReady": netsearch.SearxReady(), "TorznabReady": netsearch.TorznabURL() != "", "Builtin": len(crawler.DefaultSeeds), "GitHub": byID["github"], "Harvest": byID["netsearch"], "Topics": topics, "Engines": engines, "Sites": sites,
	})
}

func (s *Server) adminCollectUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	num := func(k string, def, lo, hi int) int { return max(lo, min(hi, atoiDefault(r.FormValue(k), def))) }
	on := func(k string) bool { return r.FormValue(k) == "on" }
	var err error
	msg := "已保存，下一轮运行生效"
	switch r.FormValue("section") {
	case "crawler":
		var seeds, bad []string
		for _, l := range splitLines(r.FormValue("seeds")) {
			if !strings.Contains(l, "://") {
				l = "https://" + l
			}
			u, e := url.Parse(crawler.Normalize(nil, l))
			if e != nil || u.Host == "" || !crawler.Crawlable(u) {
				bad = append(bad, l)
				continue
			}
			seeds = append(seeds, u.String())
		}
		cfg := map[string]any{
			"seeds": seeds, "exclude_hosts": splitLines(strings.ToLower(r.FormValue("exclude"))),
			"site_pages": num("site_pages", 8, 1, 500), "candidate_pages": num("candidate_pages", 150, 1, 5000),
			"resource_site_pages": num("resource_site_pages", 20000, 10, 1000000), "max_depth": num("max_depth", 1, 0, 10),
			"candidate_max_depth": num("candidate_max_depth", 3, 0, 20), "resource_max_depth": num("resource_max_depth", 8, 0, 50),
			"new_hosts_per_page": num("new_hosts_per_page", 40, 0, 500), "recrawl_hours": num("recrawl_hours", 336, 1, 24*365),
			"resource_recrawl_hours": num("resource_recrawl_hours", 6, 1, 24*30), "queue_cap": num("queue_cap", 400000, 1000, 50000000),
			"run_minutes": num("run_minutes", 8, 1, 55), "no_render": !on("render"), "no_builtin_seeds": !on("builtin_seeds"),
		}
		concurrency, pages := num("concurrency", 32, 1, 64), num("pages_per_run", 3000, 50, 50000)
		if isNative(ctx) {
			concurrency, pages = num("concurrency", 4, 1, 32), num("pages_per_run", 120, 1, 3000)
			cfg["desktop_pages"], cfg["desktop_workers"] = pages, concurrency
		}
		b, _ := json.Marshal(cfg)
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=$1, max_concurrency=$2, page_budget=$3, request_interval_ms=$4, interval_seconds=$5,
			config = (config - 'international') || $6::jsonb, updated_at=now() WHERE id='webcrawl'`,
			on("enabled"), concurrency, pages, num("host_interval_ms", 3000, 500, 60000),
			num("run_interval", 60, 60, 3600), string(b))
		if len(bad) > 0 {
			msg += "；忽略无效种子：" + strings.Join(bad, " ")
		}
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
		cfg := map[string]any{"admin_set": true}
		if tok := strings.TrimSpace(r.FormValue("token")); tok != "" {
			cfg["token"] = tok
		}
		if r.FormValue("clear_token") == "on" {
			cfg["token"] = ""
		}
		b, _ := json.Marshal(cfg)
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET enabled=$1, config = config || $2::jsonb, updated_at=now() WHERE id='github'`, on("enabled"), string(b))
	case "engines":
		_, engines, _ := s.loadCollectSources(r)
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			for _, e := range engines {
				if _, err := tx.Exec(ctx, `UPDATE sources SET enabled=$2, updated_at=now() WHERE id=$1`, e.ID, on("engine_"+e.ID)); err != nil {
					return err
				}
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
	case "sites":
		_, _, sites := s.loadCollectSources(r)
		// The interval input is submitted even when the checkboxes are off.
		// Omitted IDs belong to other pages or were added since the view loaded.
		err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			for _, c := range sites {
				if !r.PostForm.Has("interval_" + c.ID) {
					continue
				}
				if _, e := tx.Exec(ctx, `UPDATE sources SET enabled=$2,interval_seconds=$3,backfill_enabled=$4,updated_at=now() WHERE id=$1`,
					c.ID, on("enabled_"+c.ID), num("interval_"+c.ID, c.IntervalMin, 1, 7*1440)*60, on("backfill_"+c.ID)); e != nil {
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
