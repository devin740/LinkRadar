package web

import (
	"context"
	"encoding/xml"
	"fmt"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/metrics"
	"net/http"
	"slices"
	"strings"
	"time"
)

// baseURL returns the public origin used in feeds and sitemaps.
func (s *Server) baseURL(r *http.Request) string {
	if s.Cfg.PublicURL != "" {
		return s.Cfg.PublicURL
	}
	scheme := "http"
	if r.TLS != nil || (s.Cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// ---------------- status ----------------

func (s *Server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.st(ctx)
	if !st.PublicStatus && s.currentAdmin(r) == nil {
		s.notFound(w, r)
		return
	}
	o, err := s.overview(ctx, st.CollectionPaused)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	oc := *o
	oc.Detail = s.detail(ctx)
	lang, _ := langOf(r)
	s.render(w, r, "status", "运行状态", struct {
		*metrics.Overview
		Activity  Activity
		SeedCount int
		Collect   CollectStats
	}{&oc, s.activity(ctx).Localized(lang), s.seedCount(ctx), s.collectStats(ctx)})
}

// handleStatusAPI is the public JSON status (no error texts, no internals).
func (s *Server) handleStatusAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.st(ctx)
	if !st.PublicStatus && s.currentAdmin(r) == nil {
		writeJSON(w, 404, map[string]string{"error": "status page disabled"})
		return
	}
	o, err := s.overview(ctx, st.CollectionPaused)
	if err != nil {
		writeJSON(w, 503, map[string]string{"error": "unavailable"})
		return
	}
	type src struct {
		Name        string     `json:"name"`
		Level       string     `json:"level"`
		LevelText   string     `json:"level_text"`
		LastSuccess *time.Time `json:"last_success,omitempty"`
		Created24h  int        `json:"created_24h"`
	}
	lang, _ := langOf(r)
	var srcs []src
	for _, x := range o.Sources {
		if x.Enabled {
			srcs = append(srcs, src{i18n.T(lang, x.Name), x.Level, i18n.T(lang, x.LevelText), x.LastSuccess, x.Created24h})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{
		"generated_at": o.GeneratedAt, "level": o.Level, "level_text": i18n.T(lang, o.LevelText), "paused": o.Paused,
		"resources": o.Resources, "links": o.Links, "new_24h": o.New24h, "updated_24h": o.Updated24h,
		"last_run": o.LastRun, "last_run_ago": func() string {
			if o.LastRun == nil {
				return "—"
			}
			return agoIn(lang, *o.LastRun)
		}(), "sources_ok": o.SourcesOK, "sources_enabled": o.SourcesTotal,
		"discovered_sites": o.DiscoveredSites, "pending_sites": o.PendingSites, "web_sites": o.WebSites, "resource_sites": o.ResourceSites,
		"crawl_queue": o.CrawlQueue, "pages_day": o.PagesDay, "pages_hour": o.PagesHour,
		"workers_alive": o.WorkersAlive, "sources": srcs, "hourly": o.Hourly,
	})
}

// ---------------- search statistics ----------------

func (s *Server) recordSearch(ctx context.Context, q string, results int) {
	key := queryKey(q)
	if key == "" || len([]rune(key)) > 40 {
		return
	}
	_, _ = s.Pool.Exec(ctx, `INSERT INTO search_queries (query_key, keyword, last_results) VALUES ($1,$2,$3)
		ON CONFLICT (query_key) DO UPDATE SET count = search_queries.count + 1, last_results = $3, last_at = now(), keyword = $2`, key, strings.TrimSpace(q), results)
	if results > 0 && !slices.Contains(s.hotSearches(ctx, 12), strings.TrimSpace(q)) {
		s.invalidate("hot:") // a term that may now be hot: refresh the list
	}
}

// hotSearches: most searched terms of the last 7 days that returned results.
func (s *Server) hotSearchesDB(ctx context.Context, n int) []string {
	if !s.st(ctx).ShowHotSearches {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT keyword FROM search_queries WHERE last_at > now() - interval '7 days' AND last_results > 0
		ORDER BY count DESC, last_at DESC LIMIT $1`, n)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		out = append(out, k)
	}
	return out
}

// ---------------- RSS / sitemap / robots ----------------

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Category    string `xml:"category"`
}

func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	base := s.baseURL(r)
	cat := r.URL.Query().Get("cat")
	for _, sec := range sections {
		if sec.Slug == cat {
			cat = strings.Join(sec.Cats, ",")
		}
	}
	l, err := s.list(ctx, Filter{Sort: "new", PerPage: 50, Category: cat, Public: true})
	if err != nil {
		http.Error(w, "unavailable", 503)
		return
	}
	site := s.siteInfo(ctx)
	type channel struct {
		Title       string    `xml:"title"`
		Link        string    `xml:"link"`
		Description string    `xml:"description"`
		Language    string    `xml:"language"`
		Items       []rssItem `xml:"item"`
	}
	ch := channel{Title: site.Name + " · 最近新增", Link: base + "/", Description: site.Tagline, Language: "zh-cn"}
	for _, c := range l.Cards {
		var provs []string
		for _, p := range c.Providers {
			provs = append(provs, funcs["provider"].(func(string) string)(p))
		}
		ch.Items = append(ch.Items, rssItem{Title: c.Title, Link: fmt.Sprintf("%s/r/%d", base, c.ID), GUID: fmt.Sprintf("%s/r/%d", base, c.ID),
			PubDate: c.FirstSeen.UTC().Format(time.RFC1123Z), Description: c.CategoryName + " · " + strings.Join(provs, " / "), Category: c.CategoryName})
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", " ")
	_ = enc.Encode(struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		Channel channel  `xml:"channel"`
	}{Version: "2.0", Channel: ch})
}

func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	base := s.baseURL(r)
	type u struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	urls := []u{{Loc: base + "/"}, {Loc: base + "/status"}}
	cats, _ := s.publicCategories(ctx)
	for _, c := range cats {
		if c.Count > 0 {
			urls = append(urls, u{Loc: base + "/c/" + c.Slug})
		}
		for _, ch := range c.Children {
			if ch.Count > 0 {
				urls = append(urls, u{Loc: base + "/c/" + ch.Slug})
			}
		}
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, content_updated_at FROM resources WHERE status='published' AND NOT ($1 AND category='adult')
		ORDER BY content_updated_at DESC LIMIT 5000`, s.st(ctx).HideAdult)
	if err == nil {
		for rows.Next() {
			var id int64
			var t time.Time
			_ = rows.Scan(&id, &t)
			urls = append(urls, u{Loc: fmt.Sprintf("%s/r/%d", base, id), LastMod: t.UTC().Format("2006-01-02")})
		}
		rows.Close()
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []u      `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: urls})
}

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow: /admin\nDisallow: /api/\nDisallow: /internal/\nSitemap: %s/sitemap.xml\n", s.baseURL(r))
}
