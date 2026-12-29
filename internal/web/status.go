package web

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/metrics"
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
	a := s.currentAdmin(r)
	if !st.PublicStatus && (a == nil || a.MustChange) {
		s.notFound(w, r)
		return
	}
	lang, _ := s.uiLanguage(r)
	// Cold scans of million-row libraries must not delay live activity.
	// Give small databases a chance to finish in the original request.
	first, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	s.loadOverview(st.CollectionPaused, false)
	var seeds *seedPanel
	if a != nil && !a.MustChange {
		view := s.seedProgress(r, true)
		seeds = &view
	}
	pending := s.coldPending(first, "overview:"+strconv.FormatBool(st.CollectionPaused))
	if !pending {
		s.loadDetail(false)
		loadCached(s, "resource-distribution", 3*time.Minute, false, s.distributionDB)
		pending = s.coldPending(first, "detail", "resource-distribution")
	}
	if pending {
		w.Header().Set("X-LR-Pending", "1")
		s.render(w, r, "status", "运行状态", map[string]any{"Loading": true, "Seeds": seeds, "Activity": s.activity(ctx).Localized(lang)})
		return
	}
	o := s.loadOverview(st.CollectionPaused, false)
	if o == nil {
		s.fail(w, r, errors.New("overview unavailable"))
		return
	}
	oc := *o
	oc.LastRun = s.latestRun(o.LastRun)
	oc.Sources = publicSources(o.Sources)
	oc.SiteSources = nil
	searchHosts := s.searchHosts(ctx)
	for _, site := range o.SiteSources {
		if !searchHosts[site.Key] {
			oc.SiteSources = append(oc.SiteSources, site)
		}
	}
	oc.Detail = s.detail(ctx)
	activity, collect := s.activity(ctx).Localized(lang), s.collectStats(ctx)
	breakdown := s.distribution(lang, true)
	seedCount := 0
	if breakdown != nil {
		// The overview is refreshed more often. Use one timestamp for all
		// resource totals, the delta and the calendar sparkline on this page.
		if oc.Engines.Code.Total+oc.Engines.Resources.Total == 0 {
			applyDistribution(&oc, breakdown)
		}
		seedCount = breakdown.All.Seeds
	} else {
		for _, n := range s.seedCounts() {
			seedCount += n
		}
	}
	s.render(w, r, "status", "运行状态", struct {
		Loading bool
		Seeds   *seedPanel
		*metrics.Overview
		Activity     Activity
		SeedCount    int
		Collect      CollectStats
		Distribution *resourceDistribution
	}{false, seeds, &oc, activity, seedCount, collect, breakdown})
}

func applyDistribution(oc *metrics.Overview, breakdown *resourceDistribution) {
	oc.Resources, oc.New24h, oc.NewPrev24h = breakdown.All.Total, breakdown.All.Day, breakdown.PreviousDay
	oc.Daily30 = make([]int, len(breakdown.All.Days))
	for i, n := range breakdown.All.Days {
		oc.Daily30[len(oc.Daily30)-1-i] = n
	}
}

// handleStatusAPI is the public JSON status (no error texts, no internals).
func (s *Server) handleStatusAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.st(ctx)
	if a := s.currentAdmin(r); !st.PublicStatus && (a == nil || a.MustChange) {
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
	lang, _ := s.uiLanguage(r)
	var srcs []src
	for _, x := range publicSources(o.Sources) {
		if x.Enabled {
			srcs = append(srcs, src{i18n.T(lang, x.Name), x.Level, i18n.T(lang, x.LevelText), x.LastSuccess, x.Created24h})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	last := s.latestRun(o.LastRun)
	daily := o.New24h
	body := map[string]any{
		"generated_at": o.GeneratedAt, "level": o.Level, "level_text": i18n.T(lang, o.LevelText), "paused": o.Paused || o.DiskPaused, "disk_paused": o.DiskPaused,
		"engines": o.Engines, "repositories": o.Repositories, "published_resources": o.Engines.Resources.Total, "resources": o.Resources, "links": o.Links, "updated_24h": o.Updated24h,
		"last_run": last, "last_run_ago": func() string {
			if last == nil {
				return "—"
			}
			return agoIn(lang, *last)
		}(), "sources_ok": o.SourcesOK, "sources_enabled": o.SourcesTotal,
		"discovered_sites": o.DiscoveredSites, "pending_sites": o.PendingSites, "web_sites": o.WebSites, "resource_sites": o.ResourceSites,
		"crawl_queue": o.CrawlQueue, "pages_day": o.PagesDay, "pages_hour": o.PagesHour,
		"workers_alive": o.WorkersAlive, "sources": srcs, "hourly": o.Hourly,
	}
	if st.PublicStatus && r.Header.Get("X-LR-Partial") == "home" {
		data := map[string]any{"Overview": o, "Collect": s.collectStats(ctx)}
		for _, fragment := range []string{"home-stats", "home-graphs"} {
			var buf bytes.Buffer
			if err := s.pages[lang]["home"].ExecuteTemplate(&buf, fragment, data); err == nil {
				body[fragment] = buf.String()
			}
		}
	}
	if r.URL.Query().Get("breakdown") == "1" {
		if d := s.distribution(lang, false); d != nil {
			body["breakdown"] = d
			if o.Engines.Code.Total+o.Engines.Resources.Total == 0 {
				body["resources"], daily = d.All.Total, d.All.Day
			}
			// Refresh all four cards and their chart with the same generation as
			// the language totals. The normal API remains JSON data only.
			if r.Header.Get("X-LR-Partial") == "1" {
				summary := *o
				if o.Engines.Code.Total+o.Engines.Resources.Total == 0 {
					applyDistribution(&summary, d)
				}
				var buf bytes.Buffer
				if err := s.pages[lang]["status"].ExecuteTemplate(&buf, "status-summary", &summary); err == nil {
					body["summary_html"] = buf.String()
				}
			}
		}
	}
	body["new_24h"], body["new_24h_display"] = daily, compactIn(lang, daily)
	writeJSON(w, 200, body)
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
	if ctx.Value(desktopReader{}) == true {
		ch.Link = s.publicURL(r, "/api/v1/resources")
	}
	for _, c := range l.Cards {
		var provs []string
		for _, p := range c.Providers {
			provs = append(provs, funcs["provider"].(func(string) string)(p))
		}
		link := fmt.Sprintf("%s/r/%d", base, c.ID)
		if ctx.Value(desktopReader{}) == true {
			link = s.publicURL(r, fmt.Sprintf("/r/%d", c.ID))
		}
		ch.Items = append(ch.Items, rssItem{Title: c.Title, Link: link, GUID: link,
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
	urls := []u{{Loc: base + "/"}}
	if s.st(ctx).PublicStatus {
		urls = append(urls, u{Loc: base + "/status"})
	}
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
	rows, err := s.Pool.Query(ctx, `SELECT id, content_updated_at FROM resources r WHERE status='published' AND resource_content_visible(r,$1)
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
