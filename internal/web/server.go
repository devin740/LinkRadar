// Package web serves the public resource library, the admin console and the versioned
// internal ingest API. Pages are server-rendered with html/template (contextual escaping);
// all crawled text is rendered as plain text.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/db"
	"github.com/devin740/LinkRadar/internal/i18n"
	"github.com/devin740/LinkRadar/internal/sources"
	"github.com/devin740/LinkRadar/internal/version"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/config"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/metrics"
	"github.com/devin740/LinkRadar/internal/settings"
	webassets "github.com/devin740/LinkRadar/web"
)

type Server struct {
	Pool     *pgxpool.Pool
	Cfg      *config.Config
	Pipeline *ingest.Pipeline
	Settings *settings.Store
	Metrics  *metrics.Collector
	pages    map[string]map[string]*template.Template // language -> page -> template
	mu       sync.Mutex
	cache    swrCache
	bk       backupState
	icons    *iconStore
}

type siteSettings struct {
	Name         string
	Tagline      string
	Logo         string
	Notice       string
	Footer       string
	Theme        string
	PublicStatus bool
	OnlineSearch bool
}

var _ embed.FS

func New(pool *pgxpool.Pool, cfg *config.Config) (*Server, error) {
	if cfg.DemoMode {
		if err := db.CheckMode(context.Background(), pool, true); err != nil {
			return nil, err
		}
	}
	s := &Server{icons: newIconStore(pool), Pool: pool, Cfg: cfg, Pipeline: ingest.New(pool, ingest.Options{AutoPublish: cfg.AutoPublish, HideAdult: cfg.HideAdult}),
		Settings: settings.NewStore(pool, cfg), Metrics: metrics.New(pool)}
	if err := s.Pipeline.ReloadRules(context.Background()); err != nil {
		return nil, err
	}
	if err := s.loadTemplates(); err != nil {
		return nil, err
	}
	return s, nil
}

var funcs = template.FuncMap{
	"previewText": func(key string) string {
		variants := make(map[string]string, len(i18n.Langs))
		for _, l := range i18n.Langs {
			variants[l.Code] = i18n.T(l.Code, key)
		}
		b, _ := json.Marshal(variants)
		return string(b)
	},
	"intent": func() string { return randomHex(16) },
	"number": number, "shortNum": shortNum,
	"perOptions":    perOptions,
	"languageColor": languageColor,
	"size":          humanSize,
	"ago":           ago,
	"date":          func(t any) string { return fmtTime(t, "2006-01-02") },
	"datetime":      func(t any) string { return fmtTime(t, "2006-01-02 15:04 UTC-07") },
	"provider": func(p string) string {
		if n, ok := linkid.ProviderNames[p]; ok {
			return n
		}
		return p
	},
	"checkLabel": checkLabel,
	"statusLabel": func(s string) string {
		return map[string]string{"published": "已发布", "pending": "待审核", "hidden": "已隐藏", "deleted": "已删除", "merged": "已合并"}[s]
	},
	"zeroLabel": zeroLabel,
	"magnetHref": func(raw string) template.URL {
		// Only well-formed magnet URIs become links; anything else is rendered as text.
		if _, err := linkid.ParseMagnet(raw); err == nil && !strings.ContainsAny(raw, "\"'<> \n") {
			return template.URL(raw)
		}
		return ""
	},
	"dict_filters": func(action string, p page, showQ, showCat bool) map[string]any {
		d, _ := p.Data.(map[string]any)
		return map[string]any{"Action": action, "Q": p.Query, "Categories": d["Categories"], "Providers": d["Providers"], "ShowQ": showQ, "ShowCat": showCat,
			"Checks": []string{"unchecked", "valid", "invalid", "needs_code", "needs_login", "restricted", "unknown", "unsupported"}}
	},
	"dict_pager": func(l any, q url.Values) map[string]any { return map[string]any{"L": l, "Q": q} },
	"json":       func(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) },
	"add":        func(a, b int) int { return a + b },
	"hasPrefix":  strings.HasPrefix,
	"hasSuffix":  strings.HasSuffix,
	"dur":        humanDur,
	"runLabel":   runLabel,
	"asset":      asset,
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[fmt.Sprint(kv[i])] = kv[i+1]
		}
		return m
	},
	"clampPct":  func(p int) int { return max(0, min(100, p)) },
	"usageText": usageText,
	"usageLevel": func(p int) string {
		switch {
		case p >= 90:
			return "critical"
		case p >= 75:
			return "warning"
		}
		return "good"
	},
	"rate": func(b float64) string {
		if b <= 0 {
			return "0 B/s"
		}
		return humanSize(b) + "/s"
	},
	"days":         func(sec float64) int { return int(sec / 86400) },
	"resourceIcon": resourceIcon,
	"list":         func(v ...string) []string { return v },
	"siteStatus": func(st string) string {
		return map[string]string{"ok": "正常", "pending": "待抓取", "unreachable": "无法访问", "blocked": "禁止抓取/受限", "hidden": "已隐藏"}[st]
	},
	"navSections": func() []section { return sections },
	"dict_cat": func(root any, c CategoryCount, parent string) map[string]any {
		return map[string]any{"Root": root, "C": c, "Parent": parent}
	},
	"dict_sort":    func(q url.Values, showRel bool) map[string]any { return map[string]any{"Q": q, "ShowRel": showRel} },
	"ring":         ring,
	"usageRing":    usageRing,
	"msToS":        func(ms int) float64 { return float64(ms) / 1000 },
	"mul":          func(a, b int) int { return a * b },
	"sparkline":    sparkline,
	"statusBadge":  statusBadge,
	"since":        since,
	"compact":      compact,
	"slice_locks":  func() []string { return []string{"title", "description", "category", "tags", "status"} },
	"slice_status": func() []string { return []string{"", "published", "pending", "hidden", "deleted", "merged", "all"} },
	"stat": func(m map[string]any, k string) any {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
		return 0
	},
	"sub": func(a, b int) int { return a - b },
	"has": func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	},
	"pct": func(a, b int) string {
		if b == 0 {
			return "—"
		}
		return fmt.Sprintf("%.0f%%", float64(a)*100/float64(b))
	},
	// pageNums lists the page links to show around cur: first, last, cur±2, 0 marks a gap.
	"pageNums": func(cur, total int) []int {
		var out []int
		for p := 1; p <= total; p++ {
			if p == 1 || p == total || (p >= cur-2 && p <= cur+2) {
				out = append(out, p)
			} else if len(out) > 0 && out[len(out)-1] != 0 {
				out = append(out, 0)
			}
		}
		return out
	},
	"qs": func(base url.Values, kv ...string) string {
		v := url.Values{}
		for k, vs := range base {
			v[k] = append([]string(nil), vs...)
		}
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "" {
				v.Del(kv[i])
			} else {
				v.Set(kv[i], kv[i+1])
			}
		}
		if e := v.Encode(); e != "" || len(kv) > 0 {
			return "?" + e
		}
		return ""
	},
}

// loadTemplates parses every page once per interface language, with the translation
// functions bound to that language (no per-request template work).
func (s *Server) loadTemplates() error {
	pages, err := fs.Glob(webassets.FS, "templates/*.html")
	if err != nil {
		return err
	}
	s.pages = map[string]map[string]*template.Template{}
	for _, l := range i18n.Langs {
		base, err := template.New("").Funcs(funcs).Funcs(langFuncs(l.Code)).ParseFS(webassets.FS, "templates/_*.html")
		if err != nil {
			return err
		}
		set := map[string]*template.Template{}
		for _, p := range pages {
			name := strings.TrimSuffix(strings.TrimPrefix(p, "templates/"), ".html")
			if strings.HasPrefix(name, "_") {
				continue
			}
			t, err := base.Clone()
			if err != nil {
				return err
			}
			if _, err := t.ParseFS(webassets.FS, p); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			set[name] = t
		}
		s.pages[l.Code] = set
	}
	return nil
}

// langFuncs are the template functions whose output is text in the interface language.
func langFuncs(lang string) template.FuncMap {
	tr := func(v string) string { return i18n.T(lang, v) }
	formatCount := func(n int) string { return compactIn(lang, n) }
	return template.FuncMap{
		"resourceLabel": resourceLabeler(lang),
		"t":             tr,
		"tf":            func(f string, a ...any) string { return i18n.Tf(lang, f, a...) },
		"lang":          func() string { return lang },
		"compact":       formatCount,
		"ago":           func(t any) string { return agoIn(lang, t) },
		"since": func(t *time.Time) string {
			if t == nil {
				return "—"
			}
			return agoIn(lang, *t)
		},
		"size": func(v any) string {
			if h := humanSize(v); h != "未知" {
				return h
			}
			return tr("未知")
		},
		"provider": func(p string) string {
			if n, ok := linkid.ProviderNames[p]; ok {
				return tr(n)
			}
			return p
		},
		"checkLabel":    func(k string) string { return tr(checkLabel(k)) },
		"statusBadge":   func(level, text string) template.HTML { return statusBadge(level, tr(text)) },
		"resourceHours": resourceHours,
		"hourlyChart":   func(p []metrics.HourPoint, upd bool) template.HTML { return hourlyChart(tr, formatCount, p, upd) },
		"hourlyTable":   func(p []metrics.HourPoint) template.HTML { return hourlyTable(tr, p) },
		"hbars": func(items []metrics.NamedCount, n int, prefix string) template.HTML {
			return hbars(tr, formatCount, items, n, prefix)
		},
		"runBar":    func(ok, partial, failed int) template.HTML { return runBar(tr, ok, partial, failed) },
		"deltaText": func(cur, prev int) template.HTML { return deltaText(tr, cur, prev) },
		"siteStatus": func(st string) string {
			return tr(map[string]string{"ok": "正常", "pending": "待抓取", "unreachable": "无法访问", "blocked": "禁止抓取/受限", "hidden": "已隐藏"}[st])
		},
	}
}

// agoIn is a relative time in the interface language.
func agoIn(lang string, t any) string {
	tt, ok := toTime(t)
	if !ok {
		return i18n.T(lang, "未知")
	}
	d := time.Since(tt)
	switch {
	case d < time.Minute:
		return i18n.T(lang, "刚刚")
	case d < time.Hour:
		return i18n.Tf(lang, "%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.Tf(lang, "%d 小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return i18n.Tf(lang, "%d 天前", int(d.Hours()/24))
	}
	return tt.In(cst).Format("2006-01-02")
}

// st returns runtime settings and keeps the import pipeline's publication options in sync.
func (s *Server) st(ctx context.Context) settings.Settings {
	v := s.Settings.Get(ctx)
	if s.Cfg.DemoMode {
		v.PublicStatus = false
		v.OnlineSearchEnabled = false
	}
	s.Pipeline.SetOptions(ingest.Options{AutoPublish: v.AutoPublish, HideAdult: v.HideAdult})
	return v
}

func (s *Server) siteInfo(ctx context.Context) siteSettings {
	v := s.st(ctx)
	return siteSettings{Name: v.SiteName, Tagline: v.Tagline, Logo: v.Logo, Notice: v.Notice, Footer: v.FooterText, Theme: v.Theme,
		PublicStatus: v.PublicStatus, OnlineSearch: v.OnlineSearchEnabled}
}

// StatusStrip is the compact live status shown in the public header.
type StatusStrip struct {
	Level     string
	Text      string
	LastRun   *time.Time
	New24h    int
	Resources int
	SourcesOK int
	Sources   int
	Collect   int // configured sources + collection websites
}

func (s *Server) statusStrip(ctx context.Context) *StatusStrip {
	o := s.loadOverview(s.st(ctx).CollectionPaused, false)
	if o == nil {
		return nil
	}
	return &StatusStrip{Level: o.Level, Text: o.LevelText, LastRun: s.latestRun(o.LastRun), New24h: o.New24h, Resources: o.Resources, SourcesOK: o.SourcesOK, Sources: o.SourcesTotal,
		Collect: s.collectStats(ctx).Total}
}

type page struct {
	Status                             *StatusStrip
	Site                               siteSettings
	Title                              string
	Admin                              *adminCtx
	Demo                               bool
	Data                               any
	Flash                              string
	Query                              url.Values
	Path                               string
	Nav                                string // top navigation section: home | <top category slug> | sites | status
	Year                               int
	L                                  string // interface language
	ResourceLangs                      []resourceLang
	FirstVisit                         bool
	PrefCSRF                           string
	OfferDHT, DHTActive, DiscoveryOnly bool
	DisplayLanguage                    string
	LangSet                            bool // chosen explicitly (cookie) rather than from the browser
	Langs                              []i18n.Lang
	JS                                 map[string]string // translations for strings that scripts display
	Menu                               []MenuItem
	Repo                               string
	ViewHome, ViewList                 string // card layout: list | grid
	Version                            string
}

// jsStrings are the texts app.js displays (translated per page into page.JS).
var jsStrings = []string{"保存失败，请刷新后重试", "已切换到深色主题", "已切换到浅色主题", "已复制到剪贴板", "无法自动复制，请手动复制", "刚刚", "%d 分钟前", "%d 小时前", "数据更新于",
	"结果刷新失败，请刷新结果", "该搜索已失效，请重新搜索",
	"%d/%d 个来源正常", "Worker %d 个在线", "可用", "正在工作",
	"合并 %d 个资源", "新增链接 %d 条", "已用 %d 秒"}

// Only a saved choice suppresses the first-visit prompt. A detected
// language is a suggestion, never a change to the instance settings.
func langOf(r *http.Request) (string, bool) {
	if c, err := r.Cookie("lr-lang"); err == nil {
		if i18n.Valid(c.Value) {
			return c.Value, true
		}
		if c.Value == "auto" {
			return browserLanguage(r), true
		}
	}
	return i18n.Default, false
}

func browserLanguage(r *http.Request) string {
	if l := i18n.Match(r.Header.Get("Accept-Language")); l != "" {
		return l
	}
	return i18n.Default
}

func (s *Server) handleLang(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Query().Get("next")
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		next = "/"
	}
	l := r.URL.Query().Get("l")
	if l == "auto" || i18n.Valid(l) {
		http.SetCookie(w, &http.Cookie{Name: "lr-lang", Value: l, Path: "/", MaxAge: 365 * 86400, SameSite: http.SameSiteLaxMode})
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, title string, data any) {
	lang, set := s.uiLanguage(r)
	if name == "setup" && i18n.Valid(r.PostForm.Get("ui")) {
		// Keep the selected language when a setup error requires another try.
		lang = r.PostForm.Get("ui")
	}
	t, ok := s.pages[lang][name]
	if !ok {
		http.Error(w, "template not found", 500)
		return
	}
	p := page{Site: s.siteInfo(r.Context()), Title: i18n.T(lang, title), Data: data, Query: r.URL.Query(), Path: r.URL.Path, Demo: s.Cfg.DemoMode,
		Year: time.Now().Year(), L: lang, LangSet: set, Langs: i18n.Langs, JS: map[string]string{}}
	for _, k := range jsStrings {
		p.JS[k] = i18n.T(lang, k)
	}
	if !strings.HasPrefix(r.URL.Path, "/admin") {
		p.Menu = s.menu(r.Context())
		if name == "home" && !p.Demo {
			fields, _ := data.(map[string]any)
			if o, _ := fields["Overview"].(*metrics.Overview); o != nil {
				// Never mutate the cached menu shared with other requests.
				p.Menu = append([]MenuItem(nil), p.Menu...)
				counts := map[string]int{"code": o.Repositories, "sites": o.WebSites}
				for _, c := range o.Categories {
					if c.Key != "code" && !(c.Key == "adult" && s.st(r.Context()).HideAdult) {
						counts[sectionOf(c.Key)] += c.Count
					}
				}
				for i := range p.Menu {
					p.Menu[i].Count = counts[p.Menu[i].Key]
					p.Menu[i].Pending = false
				}
			}
		}
		if p.Demo {
			var menus []MenuItem
			for _, item := range p.Menu {
				if strings.HasPrefix(item.Href, "/c/") {
					menus = append(menus, item)
				}
			}
			p.Menu = menus
		}
	}
	p.Repo = RepoURL
	p.Version = version.Version
	p.ResourceLangs = localizedLanguages(lang)
	p.DisplayLanguage = s.displayLanguage(r)
	if !strings.HasPrefix(r.URL.Path, "/admin") {
		guide, _ := r.Cookie("lr-guided")
		path := r.URL.Path
		entry := path == "/" || strings.HasPrefix(path, "/c/") || path == "/apps" || path == "/code" || path == "/sites"
		replay := path == "/" && r.URL.Query().Get("guide") == "sources"
		// Keep the Chinese choices together at the front of the welcome grid.
		p.Langs = append([]i18n.Lang(nil), i18n.Langs...)
		p.Langs[0], p.Langs[1], p.Langs[2] = p.Langs[1], p.Langs[2], p.Langs[0]
		p.DiscoveryOnly = replay
		p.FirstVisit = replay || (path == "/" && r.URL.Query().Get("guide") == "welcome") || (entry && (guide == nil || guide.Value == "1" && !isNative(r.Context())))
		if a := s.currentAdmin(r); a != nil && !a.MustChange {
			p.PrefCSRF = a.CSRF
		}
		w.Header().Set("Cache-Control", "private, no-store")
	}
	p.ViewHome, p.ViewList = "list", "grid" // home reads best as a list, category pages as a grid
	if c, err := r.Cookie("lr-view-home"); err == nil && (c.Value == "list" || c.Value == "grid") {
		p.ViewHome = c.Value
	}
	if c, err := r.Cookie("lr-view-list"); err == nil && (c.Value == "list" || c.Value == "grid") {
		p.ViewList = c.Value
	}
	w.Header().Set("Content-Language", lang)
	w.Header().Add("Vary", "Accept-Language, Cookie")
	if a, ok := r.Context().Value(adminKey{}).(*adminCtx); ok {
		p.Admin = a
		if !a.MustChange {
			p.PrefCSRF = a.CSRF
		}
	}
	if (p.FirstVisit || name == "admin_settings" || name == "admin_collect") && !p.Demo && sources.NativeDHTEnabled() && !isNative(r.Context()) {
		if err := s.Pool.QueryRow(r.Context(), `SELECT enabled FROM sources WHERE id='native-dht' AND kind='native_dht'`).Scan(&p.DHTActive); err == nil {
			p.OfferDHT = !p.DHTActive
		}
	}
	if p.PrefCSRF != "" && name != "preferences" {
		p.DisplayLanguage = s.defaultResourceLanguage(r)
	}
	switch path := r.URL.Path; {
	case path == "/":
		p.Nav = "home"
	case path == "/apps" || strings.HasPrefix(path, "/apps/"):
		p.Nav = "software"
	case path == "/code" || strings.HasPrefix(path, "/code/"):
		p.Nav = "code"
	case path == "/settings":
		p.Nav = "settings"
	case strings.HasPrefix(path, "/c/"):
		p.Nav = strings.TrimPrefix(path, "/c/")
		_ = s.Pool.QueryRow(r.Context(), `SELECT coalesce(parent, slug) FROM categories WHERE slug=$1`, p.Nav).Scan(&p.Nav)
		if sec := sectionOf(p.Nav); sec != "" {
			p.Nav = sec
		}
	case strings.HasPrefix(path, "/sites"):
		p.Nav = "sites"
	case path == "/status":
		p.Nav = "status"
	}
	if p.Site.PublicStatus && (p.Admin == nil || !strings.HasPrefix(r.URL.Path, "/admin")) {
		p.Status = s.statusStrip(r.Context())
	}
	p.Flash = r.URL.Query().Get("flash")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// render fully before writing, so a template error is a clean 500 instead of half a page
	var buf bytes.Buffer
	target := name + ".html"
	if name == "search" && r.Header.Get("X-LR-Partial") == "1" {
		target = "round"
	}
	if err := t.ExecuteTemplate(&buf, target, p); err != nil {
		slog.Error("render", "page", name, "err", err)
		http.Error(w, "页面渲染失败", http.StatusInternalServerError)
		return
	}
	_, _ = buf.WriteTo(w)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/client/v1/", &clientapi.API{Pool: s.Pool, Settings: s.Settings, Workbench: s.Workbench(false)})
	static, _ := fs.Sub(webassets.FS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServer(http.FS(static)))))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", s.handleReady)

	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /lang", s.handleLang)
	mux.HandleFunc("GET /setup", s.setup)
	mux.HandleFunc("POST /setup", s.setup)
	mux.HandleFunc("POST /preferences", s.preferences)
	mux.HandleFunc("GET /admin/guide", s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/?guide=sources", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /admin/preferences", s.requireAdmin(s.preferences))
	mux.HandleFunc("GET /c/{slug}", s.handleCategory)
	mux.HandleFunc("GET /sites", s.handleSites)
	mux.HandleFunc("GET /sites/{id}", s.handleSite)
	mux.HandleFunc("GET /apps", s.handleApps)
	mux.HandleFunc("GET /apps/{owner}/{repo}", s.handleApps)
	mux.HandleFunc("GET /code", s.handleCode)
	mux.HandleFunc("GET /code/rank", s.handleCode)
	mux.HandleFunc("GET /code/{owner}/{repo}", s.handleRepo)
	mux.HandleFunc("GET /icon/{kind}/{id}", s.handleIcon)
	mux.HandleFunc("POST /search", s.handleOnlineSearchCreate)
	mux.HandleFunc("GET /search", s.handleSearch)
	mux.HandleFunc("GET /r/{id}", s.handleResource)
	mux.HandleFunc("POST /r/{id}/feedback", s.resourceFeedback)
	mux.HandleFunc("POST /personal/titles", s.personalTitles)
	mux.HandleFunc("POST /api/search/online", s.handleOnlineSearchCreate)
	mux.HandleFunc("GET /api/search/tasks/{id}", s.handleSearchTask)
	mux.HandleFunc("GET /api/v1/resources", s.apiResources)
	mux.HandleFunc("GET /status", s.handleStatusPage)
	mux.HandleFunc("GET /api/status", s.handleStatusAPI)
	mux.HandleFunc("GET /api/activity", s.handleActivityAPI)
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("GET /api/v1/search", s.apiSearchV1)
	mux.HandleFunc("GET /api/v1/resources/{id}", s.apiResourceV1)
	mux.HandleFunc("GET /api/v1/categories", s.apiCategoriesV1)
	mux.HandleFunc("GET /ai", s.handleAIPage)
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		s.render(w, r, "preferences", "显示偏好", nil)
	})
	mux.HandleFunc("GET /feed.xml", s.handleFeed)
	mux.HandleFunc("GET /sitemap.xml", s.handleSitemap)
	mux.HandleFunc("GET /robots.txt", s.handleRobots)

	mux.HandleFunc("POST /internal/v1/ingest", s.handleInternalIngest)

	s.adminRoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		s.render(w, r, "error", "页面不存在", map[string]string{"Message": "页面不存在"})
	})
	s.restoreDashboard(context.Background())
	if !s.Cfg.DemoMode {
		go s.warm()
	}
	return s.middleware(gzipText(mux))
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			// URLs carry a content hash (asset), so a new deploy always loads new files
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		h.ServeHTTP(w, r)
	})
}

// assetVersions are short content hashes of the static files.
var assetVersions = func() map[string]string {
	m := map[string]string{}
	_ = fs.WalkDir(webassets.FS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := webassets.FS.ReadFile(p)
		sum := sha256.Sum256(b)
		m[strings.TrimPrefix(p, "static/")] = hex.EncodeToString(sum[:])[:10]
		return nil
	})
	return m
}()

// asset is the cache-busting URL of a static file.
func asset(name string) string { return "/static/" + name + "?v=" + assetVersions[name] }

func demoRoute(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == "POST" {
		return p == "/search" || p == "/preferences"
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	switch p {
	case "/", "/search", "/lang", "/healthz", "/readyz":
		return true
	}
	return strings.HasPrefix(p, "/static/") || strings.HasPrefix(p, "/c/") || strings.HasPrefix(p, "/r/")
}

func (s *Server) middleware(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		if !strings.HasPrefix(r.URL.Path, "/static/") || s.Cfg.DemoMode {
			hd.Set("Cache-Control", "private, no-store")
		}
		if s.Cfg.DemoMode && !demoRoute(r) {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/admin" || r.URL.Path == "/admin/login") && s.needsSetup(r) {
			hd.Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		if r.URL.Path == "/admin" || strings.HasPrefix(r.URL.Path, "/admin/") {
			hd.Set("Cache-Control", "private, no-store")
		}
		if s.Cfg.PrivateMode && r.URL.Path != "/setup" && !strings.HasPrefix(r.URL.Path, "/static/") && r.URL.Path != "/healthz" && r.URL.Path != "/readyz" {
			hd.Set("Cache-Control", "private, no-store")
			hd.Add("Vary", "Cookie")
			if r.URL.Path != "/admin/login" {
				a := s.currentAdmin(r)
				if a == nil || (a.MustChange && r.URL.Path != "/admin/password" && r.URL.Path != "/admin/logout") {
					if strings.Contains(r.Header.Get("Accept"), "text/html") || r.URL.Path == "/admin" || strings.HasPrefix(r.URL.Path, "/admin/") {
						target := "/admin/login"
						if a != nil {
							target = "/admin/password"
						}
						http.Redirect(w, r, target, http.StatusSeeOther)
					} else {
						http.Error(w, "authentication required", http.StatusUnauthorized)
					}
					return
				}
			}
		}
		if r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/search" {
			hd.Set("Cache-Control", "private, no-store")
		}
		if (!strings.HasPrefix(r.URL.Path, "/static/") && strings.Contains(r.Header.Get("Accept"), "text/html")) || r.URL.Path == "/search" || r.URL.Path == "/api/search/online" {
			searchSession(w, r)
		}
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "same-origin") // external links (netdisk pages, sources) get no referrer
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; style-src-attr 'unsafe-inline'; script-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic", "err", rec, "path", r.URL.Path)
				http.Error(w, "internal error", 500)
			}
		}()
		h.ServeHTTP(w, r)
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if pending, err := db.Pending(ctx, s.Pool); err != nil || len(pending) > 0 {
		http.Error(w, "database not ready", 503)
		return
	}
	w.Write([]byte("ready"))
}

// clientIP returns the caller address; X-Forwarded-For is trusted only when configured.
func (s *Server) clientIP(r *http.Request) string {
	if s.Cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// allow implements a fixed-window counter stored in PostgreSQL (shared by all web replicas).
func (s *Server) allow(ctx context.Context, key string, limit int, window time.Duration) bool {
	if limit <= 0 {
		return true
	}
	start := time.Now().Truncate(window)
	var n int
	err := s.Pool.QueryRow(ctx, `INSERT INTO rate_counters (key, window_start, count) VALUES ($1,$2,1)
		ON CONFLICT (key, window_start) DO UPDATE SET count = rate_counters.count + 1 RETURNING count`, key, start).Scan(&n)
	if err != nil {
		return true // fail open for availability; the queue still bounds upstream load
	}
	return n <= limit
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func atoiDefault(s string, d int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return d
}

func humanSize(v any) string {
	var n float64
	switch x := v.(type) {
	case int64:
		n = float64(x)
	case int:
		n = float64(x)
	case uint64:
		n = float64(x)
	case float64:
		n = x
	}
	if n <= 0 {
		return "未知"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := int(math.Min(math.Floor(math.Log(n)/math.Log(1024)), 4))
	return fmt.Sprintf("%.1f %s", n/math.Pow(1024, float64(i)), units[i])
}

func toTime(t any) (time.Time, bool) {
	switch x := t.(type) {
	case time.Time:
		return x, !x.IsZero()
	case *time.Time:
		if x != nil {
			return *x, !x.IsZero()
		}
	}
	return time.Time{}, false
}

var cst = time.FixedZone("CST", 8*3600)

func fmtTime(t any, layout string) string {
	tt, ok := toTime(t)
	if !ok {
		return "未知"
	}
	return tt.In(cst).Format(layout)
}

func ago(t any) string {
	tt, ok := toTime(t)
	if !ok {
		return "未知"
	}
	d := time.Since(tt)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
	return tt.In(cst).Format("2006-01-02")
}

func checkLabel(s string) string { return search.CheckLabel(s) }

func zeroLabel(s string) string {
	m := map[string]string{"no_updates": "没有更新", "structure_changed": "页面结构变化", "login_required": "需要登录", "access_restricted": "访问受限/验证",
		"parse_error": "解析错误", "network_error": "网络错误", "rate_limited": "被限流", "no_links_in_details": "详情页无链接"}
	if v, ok := m[s]; ok {
		return v
	}
	return s
}

func resourceIcon(slug string) string {
	switch slug {
	case "dataset":
		return "data"
	case "os-image", "source-archive", "binary-archive", "other", "uncategorized", "files":
		return "files"
	}
	if sectionFor(slug) == "material" {
		return "image"
	}
	return sectionFor(slug)
}

func humanDur(v any) string {
	var sec int
	switch x := v.(type) {
	case int:
		sec = x
	case int64:
		sec = int(x)
	case float64:
		sec = int(x)
	}
	switch {
	case sec <= 0:
		return "—"
	case sec%86400 == 0:
		return fmt.Sprintf("%d 天", sec/86400)
	case sec%3600 == 0:
		return fmt.Sprintf("%d 小时", sec/3600)
	case sec >= 60:
		return fmt.Sprintf("%d 分钟", sec/60)
	}
	return fmt.Sprintf("%d 秒", sec)
}

func runLabel(v any) string {
	s := fmt.Sprint(v)
	if l, ok := map[string]string{"completed": "完成", "partial": "部分完成", "no_updates": "无更新", "failed": "失败", "timeout": "超时", "running": "运行中"}[s]; ok {
		return l
	}
	return s
}
