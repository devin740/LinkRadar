package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/devin740/LinkRadar/internal/crawler"
)

type crawlerAdminStats struct {
	Sites, OK, Pending, Unreachable, Blocked, Hidden, ResourceSites, New24h int
	Queued, Running, Done, Failed, Skipped                                  int
	Pages1h, Pages24h, ResourcePages24h                                     int
}

func (s *Server) crawlerStats(r *http.Request) crawlerAdminStats {
	ctx := r.Context()
	var st crawlerAdminStats
	_ = s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='ok'), count(*) FILTER (WHERE status='pending'),
		count(*) FILTER (WHERE status='unreachable'), count(*) FILTER (WHERE status='blocked'), count(*) FILTER (WHERE status='hidden'),
		count(*) FILTER (WHERE resource_pages > 0), count(*) FILTER (WHERE first_seen_at > now() - interval '24 hours') FROM sites`).
		Scan(&st.Sites, &st.OK, &st.Pending, &st.Unreachable, &st.Blocked, &st.Hidden, &st.ResourceSites, &st.New24h)
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='queued'), count(*) FILTER (WHERE state='running'), count(*) FILTER (WHERE state='done'),
		count(*) FILTER (WHERE state='failed'), count(*) FILTER (WHERE state='skipped'),
		count(*) FILTER (WHERE fetched_at > now() - interval '1 hour'), count(*) FILTER (WHERE fetched_at > now() - interval '24 hours'),
		count(*) FILTER (WHERE fetched_at > now() - interval '24 hours' AND found_links > 0) FROM crawl_frontier`).
		Scan(&st.Queued, &st.Running, &st.Done, &st.Failed, &st.Skipped, &st.Pages1h, &st.Pages24h, &st.ResourcePages24h)
	return st
}

func (s *Server) adminSites(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	statuses := []string{"ok", "pending", "unreachable", "blocked", "hidden"}
	if st := q.Get("status"); st != "" {
		statuses = []string{st}
	}
	f := SiteFilter{Query: strings.TrimSpace(q.Get("q")), Category: q.Get("cat"), Sort: q.Get("sort"), Resource: q.Get("resource") == "1",
		Page: atoiDefault(q.Get("page"), 1), PerPage: pageSize(r, 48), Statuses: statuses}
	l, err := s.siteList(ctx, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var cfg crawler.Config
	var raw []byte
	var enabled bool
	_ = s.Pool.QueryRow(ctx, `SELECT config, enabled FROM sources WHERE id='webcrawl'`).Scan(&raw, &enabled)
	_ = json.Unmarshal(raw, &cfg)
	type hostRow struct {
		Host  string
		Pages int
	}
	var recent []hostRow
	rows, err := s.Pool.Query(ctx, `SELECT host, count(*) FROM crawl_frontier WHERE fetched_at > now() - interval '1 hour' GROUP BY host ORDER BY 2 DESC LIMIT 12`)
	if err == nil {
		for rows.Next() {
			var h hostRow
			if rows.Scan(&h.Host, &h.Pages) == nil {
				recent = append(recent, h)
			}
		}
		rows.Close()
	}
	s.render(w, r, "admin_sites", "网址库", map[string]any{
		"Stats": s.crawlerStats(r), "Listing": l, "Filter": f, "Categories": s.siteCategories(ctx, false),
		"Seeds": strings.Join(cfg.CustomSeeds(), "\n"), "Exclude": strings.Join(cfg.ExcludeHosts, "\n"), "Enabled": enabled, "RecentHosts": recent,
	})
}

func splitLines(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ' ' }) {
		l = strings.TrimSpace(l)
		if l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

func (s *Server) adminSitesUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	back := "/admin/sites"
	if ref := r.FormValue("back"); strings.HasPrefix(ref, "/admin/sites") {
		back = ref
	}
	var err error
	msg := "已保存"
	switch r.FormValue("action") {
	case "seeds":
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
		exclude := splitLines(strings.ToLower(r.FormValue("exclude")))
		if len(seeds) > 2000 {
			err = errors.New("种子网址最多 2000 个")
			break
		}
		sj, _ := json.Marshal(seeds)
		ej, _ := json.Marshal(exclude)
		_, err = s.Pool.Exec(ctx, `UPDATE sources SET config = jsonb_set(jsonb_set(config, '{seeds}', $1::jsonb), '{exclude_hosts}', $2::jsonb),
			next_run_at = now(), updated_at=now() WHERE id='webcrawl'`, string(sj), string(ej))
		msg = "种子已保存，下一轮爬取（1 分钟内）注入队列"
		if len(bad) > 0 {
			msg += "；忽略无效网址：" + strings.Join(bad, " ")
		}
	case "site":
		id := atoiDefault(r.FormValue("id"), 0)
		cat := r.FormValue("category")
		status := r.FormValue("status")
		if status != "ok" && status != "hidden" && status != "" {
			err = errors.New("状态无效")
			break
		}
		_, err = s.Pool.Exec(ctx, `UPDATE sites SET
			category = CASE WHEN $2 = '' THEN category ELSE $2 END,
			status = CASE WHEN $3 = '' THEN status ELSE $3 END,
			manual_locks = (SELECT coalesce(array_agg(DISTINCT x), '{}') FROM unnest(manual_locks
				|| CASE WHEN $2 <> '' THEN ARRAY['category'] ELSE '{}'::text[] END
				|| CASE WHEN $3 <> '' THEN ARRAY['status'] ELSE '{}'::text[] END) x),
			updated_at=now() WHERE id=$1`, id, cat, status)
	case "unlock":
		_, err = s.Pool.Exec(ctx, `UPDATE sites SET manual_locks='{}' WHERE id=$1`, atoiDefault(r.FormValue("id"), 0))
		msg = "已解除人工锁定，下次抓取时重新自动分类"
	case "recrawl":
		_, err = s.Pool.Exec(ctx, `UPDATE crawl_frontier SET state='queued', next_at=now(), priority=95 WHERE site_id=$1 AND is_home`, atoiDefault(r.FormValue("id"), 0))
		msg = "已加入抓取队列"
	default:
		err = errors.New("未知操作")
	}
	if err != nil {
		rejectFlash(w, r, back, "失败："+err.Error())
		return
	} else {
		s.event(ctx, "sites_changed", "webcrawl", "管理员修改网址库："+r.FormValue("action"), map[string]string{"by": adminName(r)})
	}
	redirectFlash(w, r, back, msg)
}
