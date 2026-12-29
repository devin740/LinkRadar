package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/fetch"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/settings"
	"github.com/devin740/LinkRadar/internal/sysstat"
)

func (s *Server) adminDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.st(ctx)
	o, err := s.overview(ctx, st.CollectionPaused)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var staged struct{ Pending, Failed int }
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='pending'), count(*) FILTER (WHERE state='failed') FROM staged_items`).Scan(&staged.Pending, &staged.Failed)
	pending, migrationErr := db.Pending(ctx, s.Pool)
	var engines int
	engineErr := s.Pool.QueryRow(ctx, `SELECT count(*) FROM enabled_search_sources WHERE coalesce(cooldown_until<=now(),true)`).Scan(&engines)
	s.render(w, r, "admin_dashboard", "仪表盘", map[string]any{
		"Migrated": migrationErr == nil && len(pending) == 0, "Engines": engines, "Known": engineErr == nil, "O": o, "Detail": s.detail(ctx), "Windows": []WindowStats{s.windowStats(ctx, "最近 24 小时", 24*time.Hour), s.windowStats(ctx, "最近 7 天", 7*24*time.Hour)},
		"Events": s.recentEvents(ctx, 12), "Staged": staged, "Settings": st,
		"RunSuccess": pctInt(o.Runs24h-o.RunsFailed24h, o.Runs24h), "CheckValid": pctInt(o.ChecksValid7d, o.Checks7d),
		"Coverage": pctInt(o.Resources-o.Uncategorized, o.Resources),
	})
}

func pctInt(a, b int) string {
	if b <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", float64(a)*100/float64(b))
}

// adminOverviewAPI feeds the dashboard's live refresh.
func (s *Server) adminOverviewAPI(w http.ResponseWriter, r *http.Request) {
	o, err := s.overview(r.Context(), s.st(r.Context()).CollectionPaused)
	if err != nil {
		writeJSON(w, 503, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	counts := cached(s, "admin-source-counts", time.Minute, s.Metrics.SourceResourceCounts)
	copyOverview := *o
	copyOverview.Sources = append([]metrics.SourceHealth(nil), o.Sources...)
	for i := range copyOverview.Sources {
		source := &copyOverview.Sources[i]
		source.Resources = counts[source.ID]
	}
	w.Write(copyOverview.JSON())
}

func (s *Server) adminEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	level := r.URL.Query().Get("level")
	kind := r.URL.Query().Get("kind")
	rows, err := s.Pool.Query(ctx, `SELECT id, level, kind, source_id, message, created_at,coalesce(data->>'resource_id','') FROM events
		WHERE ($1='' OR level=$1) AND ($2='' OR kind=$2) ORDER BY id DESC LIMIT 300`, level, kind)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var list []EventRow
	for rows.Next() {
		var e EventRow
		_ = rows.Scan(&e.ID, &e.Level, &e.Kind, &e.Source, &e.Message, &e.Created, &e.ResourceID)
		list = append(list, e)
	}
	rows.Close()
	var kinds []string
	krows, _ := s.Pool.Query(ctx, `SELECT DISTINCT kind FROM events ORDER BY 1`)
	for krows != nil && krows.Next() {
		var k string
		_ = krows.Scan(&k)
		kinds = append(kinds, k)
	}
	if krows != nil {
		krows.Close()
	}
	s.render(w, r, "admin_events", "事件日志", map[string]any{"Events": list, "Kinds": kinds, "Level": level, "Kind": kind})
}

// ---------------- settings ----------------

func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get(r.Context())
	var recent []string
	if st.ShowHotSearches {
		rows, err := s.Pool.Query(r.Context(), "SELECT keyword FROM search_queries ORDER BY last_at DESC LIMIT 30")
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var word string
				if rows.Scan(&word) == nil {
					recent = append(recent, word)
				}
			}
		}
	}
	s.render(w, r, "admin_settings", "设置", map[string]any{"Storage": sysstat.StorageSnapshot(r.Context(), s.Pool, st, false, true), "Recent": recent, "S": st, "D": s.Settings.Defaults(), "EnvProxy": s.Cfg.FetchProxy != "",
		"Env": map[string]any{"llm": s.Cfg.LLMProvider, "internal_api": s.Cfg.InternalToken != "",
			"workers": fmt.Sprintf("%d / %d / %d / %d", s.Cfg.WorkersBackground, s.Cfg.WorkersInteractive, s.Cfg.WorkersCheck, s.Cfg.WorkersMaintenance),
			"proxy":   s.Cfg.FetchProxy != ""}})
}

func (s *Server) adminSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cur := s.Settings.Get(ctx)
	n := func(k string, d int) int {
		if v, err := strconv.Atoi(strings.TrimSpace(r.FormValue(k))); err == nil {
			return v
		}
		return d
	}
	on := func(k string) bool { return r.FormValue(k) == "on" }
	section := r.FormValue("section")
	next := cur
	var fields []string
	switch section {
	case "statistics":
		fields = []string{"reuse_searches", "public_status", "show_hot_searches"}
		next.ReuseSearches = on("reuse_searches")
		next.PublicStatus, next.ShowHotSearches = on("public_status"), on("show_hot_searches")
	case "pause":
		fields = []string{"collection_paused"}
		next.CollectionPaused = on("collection_paused")
	case "collection":
		fields = []string{"crawler_cpu", "collection_paused", "auto_publish", "hide_adult"}
		next.CrawlerCPU = n("crawler_cpu", cur.CrawlerCPU)
		next.CollectionPaused, next.AutoPublish, next.HideAdult = on("collection_paused"), on("auto_publish"), !on("show_adult")
	case "search":
		fields = []string{"online_search_enabled", "online_search_per_minute", "local_search_per_minute", "search_budget_seconds"}
		if r.Form.Has("hybrid_default_present") {
			next.HybridDefault = on("hybrid_default")
			fields = append(fields, "hybrid_default")
		}
		next.OnlineSearchEnabled = on("online_search_enabled")
		next.OnlineSearchPerMinute, next.LocalSearchPerMinute = n("online_search_per_minute", cur.OnlineSearchPerMinute), n("local_search_per_minute", cur.LocalSearchPerMinute)
		next.SearchBudgetSeconds = n("search_budget_seconds", cur.SearchBudgetSeconds)
	case "check":
		fields = []string{"link_check_enabled", "check_interval_days", "check_batch"}
		next.LinkCheckEnabled = on("link_check_enabled")
		next.CheckIntervalDays, next.CheckBatch = n("check_interval_days", cur.CheckIntervalDays), n("check_batch", cur.CheckBatch)
	case "ai":
		fields = []string{"ai_enabled"}
		next.AIEnabled = on("ai_enabled")
		if token := strings.TrimSpace(r.FormValue("ai_token")); token != "" {
			next.AIToken = token
			fields = append(fields, "ai_token")
		} else if on("clear_token") || on("clear_ai_token") {
			next.AIToken = ""
			fields = append(fields, "ai_token")
		}
	case "proxy":
		fields = []string{"proxy_mode"}
		next.ProxyMode = r.FormValue("proxy_mode")
		next.ProxyURL = strings.TrimSpace(r.FormValue("proxy_url"))
		if next.ProxyURL == "" && r.FormValue("keep_proxy") == "1" {
			next.ProxyURL = cur.ProxyURL // password field left blank: keep the saved address
		} else {
			fields = append(fields, "proxy_url")
		}
		if next.ProxyMode != "off" && next.ProxyURL != "" {
			if _, err := fetch.ParseProxy(next.ProxyURL); err != nil {
				rejectFlash(w, r, "/admin/settings#proxy", err.Error())
				return
			}
		}
		if r.FormValue("test") == "1" {
			msg := testProxy(ctx, next.ProxyURL, s.Cfg.FetchProxy)
			redirectFlash(w, r, "/admin/settings#proxy", msg)
			return
		}
	case "retention":
		fields = []string{"budget_mib", "reserve_mib", "retain_runs_days", "retain_events_days", "retain_jobs_days"}
		next.BudgetMiB = n("budget_mib", cur.BudgetMiB)
		next.ReserveMiB = n("reserve_mib", cur.ReserveMiB)
		next.RetainRunsDays, next.RetainEventsDays, next.RetainJobsDays = n("retain_runs_days", cur.RetainRunsDays), n("retain_events_days", cur.RetainEventsDays), n("retain_jobs_days", cur.RetainJobsDays)
	case "reset":
		next = s.Settings.Defaults()
	default:
		rejectFlash(w, r, "/admin/settings", "未知的设置分组")
		return
	}
	saved := next
	var err error
	if section == "reset" {
		saved, err = s.Settings.Save(ctx, next)
	} else {
		saved, err = s.Settings.SaveFields(ctx, next, fields...)
	}
	if err != nil {
		rejectFlash(w, r, "/admin/settings", "保存失败："+err.Error())
		return
	}
	msg := "已保存，所有进程将在 10 秒内生效"
	if (section == "collection" || section == "pause") && saved.CollectionPaused != cur.CollectionPaused {
		if saved.CollectionPaused {
			msg = "已暂停全部自动采集（手动“立即运行”仍可执行）"
		} else {
			msg = "已恢复自动采集"
		}
	}
	b, _ := json.Marshal(map[string]any{"section": section, "by": adminName(r)})
	_, _ = s.Pool.Exec(ctx, `INSERT INTO events (level, kind, message, data) VALUES ('info','settings_changed',$1,$2)`, "管理员修改设置："+sectionName(section), b)
	redirectFlash(w, r, "/admin/settings#"+section, msg)
}

func sectionName(s string) string {
	return map[string]string{"statistics": "运行与统计", "ai": "AI 接入", "proxy": "网络代理", "collection": "采集与发布", "pause": "自动采集", "search": "搜索", "check": "链接检查", "retention": "数据保留", "reset": "恢复默认"}[s]
}

// ---------------- create source ----------------

var reSourceID = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,30}$`)

// adminSourceCreate adds an RSS/Atom feed or a sitemap source from the UI.
func (s *Server) adminSourceCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.FormValue("id"))
	kind := r.FormValue("kind")
	name := strings.TrimSpace(r.FormValue("name"))
	feed := strings.TrimSpace(r.FormValue("url"))
	hint := strings.TrimSpace(r.FormValue("category_hint"))
	fail := func(msg string) { rejectFlash(w, r, "/admin/sources", "新增失败："+msg) }
	if !reSourceID.MatchString(id) {
		fail("ID 需为小写字母开头的 2-31 位字母、数字、-、_")
		return
	}
	u, err := url.Parse(feed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		fail("地址必须是 http/https URL")
		return
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	var cfg map[string]any
	var caps []string
	switch kind {
	case "rss":
		cfg = map[string]any{"feed_url": feed, "hosts": []string{host}, "category_hint": hint}
		caps = []string{"rss", "latest"}
	case "sitemap":
		pattern := strings.TrimSpace(r.FormValue("url_pattern"))
		if pattern != "" {
			if _, err := regexp.Compile(pattern); err != nil {
				fail("URL 正则无效")
				return
			}
		}
		cfg = map[string]any{"sitemap_url": feed, "url_pattern": pattern, "title_selector": strings.TrimSpace(r.FormValue("title_selector")),
			"content_selector": strings.TrimSpace(r.FormValue("content_selector")), "category_hint": hint, "hosts": []string{host}, "overlap_hours": 24}
		caps = []string{"sitemap", "latest", "backfill", "detail"}
	default:
		fail("类型只支持 rss 与 sitemap")
		return
	}
	if name == "" {
		name = id
	}
	interval := n0(r.FormValue("interval_minutes"), 60) * 60
	if interval < 300 {
		interval = 300
	}
	b, _ := json.Marshal(cfg)
	tag, err := s.Pool.Exec(ctx, `INSERT INTO sources (id, kind, name, base_url, capabilities, config, enabled, interval_seconds, backfill_enabled,
		request_interval_ms, page_budget, item_budget, timeout_seconds, cooldown_seconds)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,3000,5,20,30,1800) ON CONFLICT (id) DO NOTHING`,
		id, kind, name, u.Scheme+"://"+u.Host, caps, b, r.FormValue("enabled") == "on", interval, kind == "sitemap")
	if err != nil {
		fail(err.Error())
		return
	}
	if tag.RowsAffected() == 0 {
		fail("ID 已存在")
		return
	}
	if r.FormValue("enabled") == "on" {
		_, _, _ = jobs.Enqueue(ctx, s.Pool, jobs.Spec{Kind: "discover", Lane: jobs.LaneBackground, Priority: 50,
			Payload: map[string]string{"source_id": id, "mode": "incremental"}, DedupeKey: "discover:" + id + ":incremental", MaxAttempts: 2})
	}
	s.event(ctx, "source_created", id, fmt.Sprintf("管理员新增来源 %s（%s）", id, kind), map[string]string{"by": adminName(r), "url": feed})
	redirectFlash(w, r, "/admin/sources/"+id, "来源已创建"+map[bool]string{true: "，已触发首次运行", false: ""}[r.FormValue("enabled") == "on"])
}

func n0(v string, d int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
		return n
	}
	return d
}

var _ = errors.New
var _ settings.Settings

// testProxy reaches a well-known international endpoint through the proxy (or directly).
func testProxy(ctx context.Context, proxyURL, envProxy string) string {
	if proxyURL == "" {
		proxyURL = envProxy
	}
	f := fetch.New(nil, 1<<20, "LinkRadar proxy check", false)
	if proxyURL != "" {
		if err := f.SetProxy(proxyURL, fetch.ProxyAll); err != nil {
			return err.Error()
		}
	}
	var parts []string
	for _, u := range []string{"https://www.google.com/generate_204", "https://github.com/", "https://www.baidu.com/"} {
		t := time.Now()
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		_, err := f.Do(ctx, u, fetch.Options{Timeout: 10 * time.Second, MaxBytes: 1 << 20})
		cancel()
		host, _, _ := strings.Cut(strings.TrimPrefix(u, "https://"), "/")
		if err != nil && !strings.Contains(err.Error(), "status 2") {
			var fe *fetch.Error
			if errors.As(err, &fe) && fe.Status > 0 && fe.Status < 500 {
				parts = append(parts, fmt.Sprintf("%s 可达（HTTP %d，%d ms）", host, fe.Status, time.Since(t).Milliseconds()))
				continue
			}
			parts = append(parts, host+" 不可达")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s 可达（%d ms）", host, time.Since(t).Milliseconds()))
	}
	via := "直连"
	if proxyURL != "" {
		via = "经代理"
	}
	return "连通性测试（" + via + "）：" + strings.Join(parts, "；")
}
