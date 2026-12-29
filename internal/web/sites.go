package web

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

// ---------------- website directory (网址) ----------------
// Websites the crawler reached, separate from the resource library.

type SiteCard struct {
	ID            int64
	Host, URL     string
	Title         string
	Description   string
	Category      string
	CategoryName  string
	CategoryIcon  string
	Inbound       int
	ResourceLinks int
	ResourcePages int
	FirstSeen     time.Time
	LastCrawled   *time.Time
	Status        string
	Tags          []string
}

// Initial and Hue keep a stable fallback while a favicon loads.
func (c SiteCard) Initial() string {
	t := strings.TrimSpace(c.Title)
	if t == "" {
		t = c.Host
	}
	r, _ := utf8.DecodeRuneInString(strings.ToUpper(t))
	return string(r)
}

func (c SiteCard) Hue() int {
	h := fnv.New32a()
	h.Write([]byte(c.Host))
	return int(h.Sum32() % 360)
}

func (c SiteCard) Name() string {
	if c.Title != "" {
		return c.Title
	}
	return c.Host
}

type SiteFilter struct {
	Preferred string
	Query     string
	Category  string
	Tag       string
	Sort      string // popular | new | resource
	Resource  bool
	Page      int
	PerPage   int
	Statuses  []string // default ok
	Public    bool
	preview   bool // first page of an unpaginated directory section
}

type SiteListing struct {
	Cards       []SiteCard
	Total       int
	Page, Pages int
	Filter      SiteFilter
}

const siteCols = `s.id, s.host, s.url, s.title, s.description, s.category, c.name, c.icon, s.inbound, s.resource_links, s.resource_pages, s.first_seen_at, s.last_crawled_at, s.status, s.tags`

func scanSites(rows pgx.Rows) ([]SiteCard, error) {
	defer rows.Close()
	var out []SiteCard
	for rows.Next() {
		var c SiteCard
		if err := rows.Scan(&c.ID, &c.Host, &c.URL, &c.Title, &c.Description, &c.Category, &c.CategoryName, &c.CategoryIcon, &c.Inbound,
			&c.ResourceLinks, &c.ResourcePages, &c.FirstSeen, &c.LastCrawled, &c.Status, &c.Tags); err != nil {
			return nil, err
		}
		c.Tags = siteTags(c.Tags)
		c.Description = siteDescription(c.Description)
		out = append(out, c)
	}
	return out, rows.Err()
}

var siteBoilerplate = regexp.MustCompile(`(?i)^(?:首页|登录|注册|导航|网站地图|联系我们|返回顶部|跳转到内容|home|menu|sign in|sign up|log in|register|login|skip to (?:main )?content|contact us|privacy policy)(?:$|\s*[:：])|^(?:©|copyright\b)|(?:锟斤拷|Ã.|â€|Â |�){2,}`)
var siteBreaks = regexp.MustCompile(`[|｜\r\n•]+|\s{3,}`)

func normalizeSiteTag(t string) string { return strings.ToLower(strings.Trim(t, " #")) }
func siteTags(tags []string) []string {
	seen := make(map[string]bool)
	var res []string
	for _, tag := range tags {
		key := normalizeSiteTag(tag)
		if key != "" && !seen[key] {
			res = append(res, key)
			seen[key] = true
		}
	}
	return res
}
func siteDescription(raw string) string {
	var summary []string
	parts := siteBreaks.Split(raw, -1)
	for _, v := range parts {
		v = strings.Join(strings.Fields(v), " ")
		if v == "" || siteBoilerplate.MatchString(v) || strings.Count(v, "�") >= 2 || len(parts) >= 4 && utf8.RuneCountInString(v) < 10 {
			continue
		}
		summary = append(summary, v)
	}
	return strings.Join(summary, " · ")
}

// Use exactly the listing's scope for tag counts, except the selected tag.
func (s *Server) sitePredicate(ctx context.Context, f SiteFilter) (string, []any, string) {
	var where []string
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if len(f.Statuses) == 0 {
		f.Statuses = []string{"ok"}
	}
	where = append(where, "s.status = ANY("+arg(f.Statuses)+")")
	rank := ""
	if q := strings.TrimSpace(f.Query); q != "" {
		pq := textsearch.ParseQuery(q)
		if pq.Empty() {
			return "false", nil, ""
		}
		p := arg(pq.TSQuery())
		where = append(where, "(s.search_tsv @@ "+p+"::tsquery OR s.host ILIKE "+arg("%"+strings.ToLower(q)+"%")+")")
		rank = "ts_rank(s.search_tsv, " + p + "::tsquery) DESC, "
	}
	if f.Category != "" { // a top-level category includes its subcategories
		where = append(where, "s.category IN (SELECT slug FROM site_categories WHERE slug="+arg(f.Category)+" OR parent=$"+fmt.Sprint(len(args))+")")
	}
	if f.Tag != "" {
		where = append(where, "EXISTS (SELECT FROM unnest(s.tags) tag WHERE lower(btrim(tag,' #'))="+arg(normalizeSiteTag(f.Tag))+")")
	}
	if f.Resource {
		where = append(where, "s.resource_pages > 0")
	}
	if f.Public && s.st(ctx).HideAdult {
		where = append(where, "s.category <> 'adult'")
	}
	w := strings.Join(where, " AND ")
	return w, args, rank
}

func (s *Server) siteList(ctx context.Context, f SiteFilter) (*SiteListing, error) {
	if f.PerPage <= 0 || f.PerPage > 200 {
		f.PerPage = 30
	}
	f.Page = max(1, f.Page)
	w, args, rank := s.sitePredicate(ctx, f)
	order := "s.inbound DESC, s.resource_pages DESC, s.id"
	switch f.Sort {
	case "new":
		order = "s.first_seen_at DESC, s.id DESC"
	case "resource":
		order = "s.resource_links DESC, s.inbound DESC, s.id"
	}
	res := &SiteListing{Filter: f, Page: f.Page}
	if f.preview {
		res.Page = 1
	} else {
		if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM sites s WHERE `+w, args...).Scan(&res.Total); err != nil {
			return nil, err
		}
		res.Pages = (res.Total + f.PerPage - 1) / f.PerPage
		res.Page = min(res.Page, max(1, res.Pages))
	}
	if f.Preferred != "" && (f.Sort == "" || f.preview) && f.Query == "" {
		args = append(args, f.Preferred)
		order = "(split_part(lower(replace(s.lang,'_','-')),'-',1)=" + fmt.Sprintf("$%d", len(args)) + ") DESC, " + order
	}
	if f.Sort != "new" && f.Sort != "resource" {
		if !f.Resource {
			order = "(s.resource_pages>0) DESC, " + order
		}
		order = rank + order
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+siteCols+` FROM sites s JOIN site_categories c ON c.slug=s.category WHERE `+w+
		` ORDER BY `+order+fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, (res.Page-1)*f.PerPage), args...)
	if err != nil {
		return nil, err
	}
	res.Cards, err = scanSites(rows)
	return res, err
}

type SiteCategoryCount struct {
	Slug, Name, Icon, Parent string
	Count                    int // including subcategories
	Children                 []SiteCategoryCount
}

// Only the three fixed public directory previews are cached. Searches,
// pagination and administrator listings always use the live query.
func (s *Server) directoryPreview(ctx context.Context, f SiteFilter) *SiteListing {
	key := fmt.Sprintf("sitepreview:%t:%s:%s", s.st(ctx).HideAdult, f.Preferred, f.Sort)
	return cached(s, key, time.Minute, func(ctx context.Context) (*SiteListing, error) {
		return s.siteList(ctx, f)
	})
}

// siteCategories returns top-level website categories with their subcategories nested.
func (s *Server) siteCategories(ctx context.Context, public bool) []SiteCategoryCount {
	if !public {
		out, _ := s.siteCategoriesDB(ctx, false)
		return out
	}
	hide := s.st(ctx).HideAdult
	return cached(s, "sitecategories:"+strconv.FormatBool(hide), time.Minute, func(ctx context.Context) ([]SiteCategoryCount, error) {
		return s.siteCategoriesDB(ctx, hide)
	})
}

func (s *Server) siteCategoriesDB(ctx context.Context, hide bool) ([]SiteCategoryCount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT c.slug, c.name, c.icon, coalesce(c.parent,''), count(s.id) FROM site_categories c
		LEFT JOIN sites s ON s.category=c.slug AND s.status='ok' WHERE NOT ($1 AND c.slug='adult')
		GROUP BY c.slug, c.name, c.icon, c.parent, c.sort ORDER BY c.sort`, hide)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var flat []SiteCategoryCount
	for rows.Next() {
		var c SiteCategoryCount
		if err := rows.Scan(&c.Slug, &c.Name, &c.Icon, &c.Parent, &c.Count); err != nil {
			return nil, err
		}
		flat = append(flat, c)
	}
	idx := map[string]int{}
	var out []SiteCategoryCount
	for _, c := range flat {
		if c.Parent == "" {
			idx[c.Slug] = len(out)
			out = append(out, c)
		}
	}
	for _, c := range flat {
		if i, ok := idx[c.Parent]; ok && c.Parent != "" {
			out[i].Children = append(out[i].Children, c)
			out[i].Count += c.Count
		}
	}
	return out, rows.Err()
}

// siteTagCounts returns the most used website tags (optionally within a category).
func (s *Server) siteTagCountsDB(ctx context.Context, cat string, n int) []Facet {
	return s.scopedSiteTags(ctx, SiteFilter{Public: true, Category: cat}, n)
}

func (s *Server) scopedSiteTags(ctx context.Context, filter SiteFilter, n int) []Facet {
	filter.Tag = ""
	where, args, _ := s.sitePredicate(ctx, filter)
	ctx, cancel := context.WithTimeout(ctx, 950*time.Millisecond)
	defer cancel()
	rows, err := s.Pool.Query(ctx, `SELECT t,count(*) FROM sites s CROSS JOIN LATERAL
 (SELECT DISTINCT lower(btrim(tag,' #')) AS t FROM unnest(s.tags) tag) tags
 WHERE t<>'' AND `+where+fmt.Sprintf(" GROUP BY t ORDER BY 2 DESC,t LIMIT %d", n), args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Facet
	for rows.Next() {
		var f Facet
		if rows.Scan(&f.Value, &f.Count) == nil {
			out = append(out, f)
		}
	}
	return out
}

type DirectoryStats struct {
	Sites, ResourceSites, New24h, Crawled24h, Queued int
}

func (s *Server) directoryStatsDB(ctx context.Context) DirectoryStats {
	var d DirectoryStats
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='ok'), count(*) FILTER (WHERE status='ok' AND resource_pages > 0),
		count(*) FILTER (WHERE status='ok' AND first_seen_at > now() - interval '24 hours') FROM sites`).Scan(&d.Sites, &d.ResourceSites, &d.New24h)
	_ = s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM crawl_frontier WHERE fetched_at > now() - interval '24 hours')+(SELECT count(*) FROM directory_frontier WHERE fetched_at>now()-interval '24 hours')`).Scan(&d.Crawled24h)
	_ = s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM crawl_frontier WHERE state='queued')+(SELECT count(*) FROM directory_frontier WHERE next_at<=now())`).Scan(&d.Queued)
	return d
}

func (s *Server) handleSites(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if ctx.Err() != nil {
		return
	}
	q := r.URL.Query()
	f := SiteFilter{Preferred: collectionLanguage(s.displayLanguage(r)), Query: strings.TrimSpace(q.Get("q")), Category: q.Get("cat"), Tag: normalizeSiteTag(q.Get("tag")), Sort: q.Get("sort"), Resource: q.Get("resource") == "1",
		PerPage: pageSize(r, 24), Page: atoiDefault(q.Get("page"), 1), Public: true}
	if utf8.RuneCountInString(f.Query) > 60 {
		f.Query = string([]rune(f.Query)[:60])
	}
	if f.Category == "adult" && s.st(ctx).HideAdult {
		f.Category = ""
	}
	data := map[string]any{"Filter": f, "Categories": s.siteCategories(ctx, true), "Stats": s.directoryStats(ctx)}
	browsing := q.Has("sort") || q.Has("per_page") || f.Query != "" || f.Category != "" || f.Tag != "" || f.Resource || f.Page > 1
	if browsing {
		if !s.allow(ctx, "local:"+s.clientIP(r), s.st(ctx).LocalSearchPerMinute, time.Minute) {
			w.WriteHeader(http.StatusTooManyRequests)
			s.render(w, r, "error", "请求过于频繁", map[string]string{"Message": "请求过于频繁，请稍后再试。"})
			return
		}
		qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		l, err := s.siteList(qctx, f)
		cancel()
		if err != nil {
			s.fail(w, r, err)
			return
		}
		data["Listing"] = l
		for _, c := range data["Categories"].([]SiteCategoryCount) {
			if c.Slug == f.Category {
				data["CatName"], data["CatIcon"], data["Top"] = c.Name, c.Icon, c
			}
			for _, ch := range c.Children {
				if ch.Slug == f.Category {
					data["CatName"], data["CatIcon"], data["Top"] = ch.Name, c.Icon, c
				}
			}
		}
		data["Tags"] = s.scopedSiteTags(ctx, f, 24)
	} else {
		for _, section := range []struct {
			key    string
			filter SiteFilter
		}{
			{"Popular", SiteFilter{PerPage: 24}},
			{"Recent", SiteFilter{Sort: "new", PerPage: 12}},
		} {
			section.filter.Preferred = f.Preferred
			section.filter.Public, section.filter.preview = true, true
			listing := s.directoryPreview(ctx, section.filter)
			if listing == nil {
				s.fail(w, r, fmt.Errorf("directory preview unavailable"))
				return
			}
			data[section.key] = listing.Cards
		}
		data["Tags"] = s.siteTagCounts(ctx, "", 30)
	}
	title := "网站"
	if f.Query != "" {
		title = "搜索网站 " + f.Query
	}
	if ctx.Err() == nil {
		s.render(w, r, "sites", title, data)
	}
}

func (s *Server) handleSite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+siteCols+` FROM sites s JOIN site_categories c ON c.slug=s.category WHERE s.id=$1 AND s.status IN ('ok','unreachable','blocked')`, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cards, err := scanSites(rows)
	if err != nil || len(cards) == 0 || cards[0].Category == "adult" && s.st(ctx).HideAdult {
		s.notFound(w, r)
		return
	}
	site := cards[0]
	var extra struct {
		Keywords, Lang, From, Error string
		Pages                       int
		HTTP                        int
	}
	_ = s.Pool.QueryRow(ctx, `SELECT keywords, lang, discovered_from, error, pages_crawled, http_status FROM sites WHERE id=$1`, id).
		Scan(&extra.Keywords, &extra.Lang, &extra.From, &extra.Error, &extra.Pages, &extra.HTTP)
	related := func(q string) []SiteCard {
		rows, err := s.Pool.Query(ctx, `SELECT `+siteCols+` FROM sites s JOIN site_categories c ON c.slug=s.category `+q+
			` AND s.status='ok' AND NOT ($2 AND s.category='adult') ORDER BY s.inbound DESC LIMIT 12`, id, s.st(ctx).HideAdult)
		if err != nil {
			return nil
		}
		out, _ := scanSites(rows)
		return out
	}
	var fromID int64
	if extra.From != "" && extra.From != "seed" {
		_ = s.Pool.QueryRow(ctx, `SELECT id FROM sites WHERE host=$1`, extra.From).Scan(&fromID)
	}
	hosts := []string{site.Host}
	if other := feedPublisher[site.Host]; other != "" {
		hosts = append(hosts, other)
	}
	base := Filter{Public: true, BrowseCategory: true, Sort: "new", PerPage: 12, PublisherHosts: hosts, Page: atoiDefault(r.URL.Query().Get("page"), 1)}
	if r.URL.Query().Get("check") == "valid" {
		base.Check = "valid"
	}
	resources, err := s.list(ctx, base)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	totals := map[string]int{base.Check: resources.Total}
	other := base
	other.Page, other.PerPage = 1, 1
	if base.Check == "" {
		other.Check = "valid"
	} else {
		other.Check = ""
	}
	if resources.Total == 0 && base.Check == "" {
		totals["valid"] = 0
	} else {
		short, cancel := context.WithTimeout(ctx, time.Second)
		if l, err := s.list(short, other); err == nil {
			totals[other.Check] = l.Total
		}
		cancel()
	}
	s.render(w, r, "site", site.Name(), map[string]any{
		"Totals": totals,
		"S":      site, "X": extra, "FromID": fromID,
		"LinksIn":   related(`JOIN site_links l ON l.from_site=s.id WHERE l.to_site=$1`),
		"LinksOut":  related(`JOIN site_links l ON l.to_site=s.id WHERE l.from_site=$1`),
		"SameCat":   related(`WHERE s.category=(SELECT category FROM sites WHERE id=$1) AND s.category<>'uncategorized' AND s.id<>$1`),
		"Resources": resources,
	})
}
