package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/ingest"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

func filterFromQuery(q url.Values) Filter {
	return Filter{
		Query:    strings.TrimSpace(q.Get("q")),
		Category: q.Get("cat"),
		Tag:      q.Get("tag"),
		Level:    q.Get("level"),
		Genre:    q.Get("genre"),
		Region:   q.Get("region"),
		Year:     q.Get("year"),
		Format:   q.Get("fmt"),
		Provider: q.Get("provider"),
		Check:    q.Get("check"),
		Days:     atoiDefault(q.Get("days"), 0),
		Sort:     q.Get("sort"),
		Page:     atoiDefault(q.Get("page"), 1),
	}
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang := s.displayLanguage(r)
	recent, err := s.list(ctx, Filter{HomePreview: true, Group: true, Sort: "language", Language: lang, PerPage: 30, Public: true})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	updated, err := s.list(ctx, Filter{HomePreview: true, Sort: "updated", PerPage: 8, Public: true})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	st := s.st(ctx)
	// Grouping already has source, language, edition and lock evidence. Do not
	// discard unrelated items just because they have the same normalized title.
	cards := recent.Cards
	seen := map[int64]bool{}
	for _, c := range cards {
		seen[c.ID] = true
		for _, m := range c.Members {
			seen[m.ID] = true
		}
	}
	var more []Card
	for _, c := range updated.Cards {
		if !seen[c.ID] {
			more = append(more, c)
		}
	}
	data := map[string]any{"Recent": cards, "Updated": more, "PublicStatus": st.PublicStatus,
		"HybridDefault": st.HybridDefault, "OnlineSearch": s.canSearchOnline(ctx, st.OnlineSearchEnabled)}
	if st.PublicStatus {
		data["Overview"] = s.homeOverview(ctx, st.CollectionPaused)
		data["Paused"] = st.CollectionPaused
		ui, _ := s.uiLanguage(r)
		data["Activity"] = s.activity(ctx).Localized(ui)
		data["Collect"] = s.collectStats(ctx)
	}
	if !s.Cfg.DemoMode {
		featured := s.availableApps(ctx)
		data["ShopCount"] = len(featured)
		data["Featured"] = featured[:min(4, len(featured))]
	}
	s.render(w, r, "home", "", data)
}

// section is a top-navigation entry: one link type made of one or more top-level categories.
type section struct {
	Slug, Name string
	Cats       []string
	Narrow     bool // hidden on narrow screens
}

// sections are the link types in the header. Finer categories (电影/电视剧…, genres, regions)
// are chosen on each section's page.
var sections = []section{
	{"video", "影视", []string{"video"}, false},
	{"game", "游戏", []string{"game"}, false},
	{"software", "软件", []string{"software"}, false},
	{"course", "课程", []string{"course"}, false},
	{"book", "书籍", []string{"book"}, false},
	{"document", "文档", []string{"document"}, true},
	{"music", "音乐", []string{"music"}, true},
	// everything that is not one of the above kinds: datasets, other files, not yet classified
	{"files", "文件", []string{"material", "dataset", "os-image", "source-archive", "binary-archive", "other", "uncategorized"}, true},
}

// sectionOf returns the section a top-level category belongs to.
func sectionOf(top string) string {
	if top == "adult" {
		return "video"
	}
	for _, sec := range sections {
		for _, c := range sec.Cats {
			if c == top {
				return sec.Slug
			}
		}
	}
	return ""
}

func (s *Server) handleCategory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := r.PathValue("slug")
	lang := categoryLanguage(r.URL.Query().Get("resource_lang"))
	cats, _ := s.publicCategoriesFor(ctx, lang)
	var name string
	var top *CategoryCount
	members := []string{slug}
	// Keep the virtual Files section available when browsing one of its members.
	cur, top := findCategory(cats, slug)
	if cur != nil {
		name = cur.Name
	}
	for _, sec := range sections {
		if len(sec.Cats) <= 1 || sec.Slug != slug && !slices.Contains(sec.Cats, slug) {
			continue
		}
		top = &CategoryCount{Slug: sec.Slug, Name: sec.Name}
		for _, key := range sec.Cats {
			if child, _ := findCategory(cats, key); child != nil {
				top.Children = append(top.Children, *child)
				top.Count += child.Count
			}
		}
		if sec.Slug == slug {
			name, members = sec.Name, sec.Cats
		}
		break
	}
	// A newly created category may not be in the counts cache yet.
	if name == "" {
		if err := s.Pool.QueryRow(ctx, `SELECT name FROM categories WHERE slug=$1`, slug).Scan(&name); err != nil {
			s.notFound(w, r)
			return
		}
	}
	if s.st(ctx).HideAdult && (slug == "adult") {
		s.notFound(w, r)
		return
	}
	f := filterFromQuery(r.URL.Query())
	f.PerPage = pageSize(r, s.st(ctx).PageSize)
	f.Category = strings.Join(members, ",")
	f.BrowseCategory = true
	// Reuse the public category tree this request has already fetched. The
	// virtual Files page uses the sum of its public members, not a single leaf.
	if cur != nil {
		f.BrowseTotal = cur.Count
	} else if top != nil && top.Slug == slug {
		f.BrowseTotal = top.Count
	}
	f.Group = true
	f.Public = true
	f.Query = ""
	f.Language = s.displayLanguage(r)
	f.ResourceLanguage = lang
	if f.Sort == "" {
		f.Sort = "language"
	}
	l, err := s.list(ctx, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	section := sectionFor(slug)
	if top != nil {
		section = sectionFor(top.Slug)
	}
	members = publicMembers(members, s.st(ctx).HideAdult)
	groups, tags := categoryOptions(s.facetGroups(ctx, section, members, lang), otherTags(section, s.topTags(ctx, members, lang)), section, r.URL.Query())
	narrowed := f.Tag != "" || f.Level != "" || f.Genre != "" || f.Region != "" || f.Year != "" || f.Format != "" ||
		f.Provider != "" || f.Check != "" || f.Days > 0
	if !narrowed && top != nil {
		top = categoryListingCount(top, slug, l.Total)
	}
	filtered := narrowed || f.ResourceLanguage != "" || (top != nil && top.Slug != slug)
	clear := r.URL.Query()
	for _, key := range refinements {
		clear.Del(key.key)
	}
	clear.Del("page")
	dest := "/c/" + slug
	if top != nil {
		dest = "/c/" + top.Slug
	}
	if len(clear) > 0 {
		dest += "?" + clear.Encode()
	}
	s.render(w, r, "list", name, map[string]any{"Heading": name, "Listing": l, "Top": top, "Providers": s.providers(ctx), "Slug": slug,
		"Tags": tags, "Facets": groups, "Filtered": filtered, "Active": s.appliedFilters(r), "Clear": dest,
		"Category": f.Category})
}

// The menu snapshot can lag a live listing during a bulk import. Keep the
// selected count in sync without modifying cached siblings for other visitors.
func categoryListingCount(top *CategoryCount, slug string, total int) *CategoryCount {
	v := *top
	if v.Slug == slug {
		v.Count = total
	} else {
		for i, child := range v.Children {
			if child.Slug == slug && child.Count != total {
				v.Children = slices.Clone(v.Children)
				v.Children[i].Count = total
				v.Count += total - child.Count
				break
			}
		}
	}
	return &v
}

// Keep bookmarked filters visible even when a value falls out of the popular
// choices or a narrower category has no matches. Never mutate cached slices.
func categoryOptions(groups []FacetGroup, tags []string, section string, q url.Values) ([]FacetGroup, []string) {
	if tag := q.Get("tag"); tag != "" && !slices.Contains(tags, tag) {
		tags = append([]string{tag}, tags...)
	}
	var out []FacetGroup
	for _, d := range classify.Sections[section] {
		g := FacetGroup{Key: d.Key, Label: d.Label}
		for _, group := range groups {
			if group.Key == d.Key {
				g = group
				break
			}
		}
		if section == "document" && d.Key == "genre" {
			g.Values = slices.DeleteFunc(slices.Clone(g.Values), func(v Facet) bool { return v.Value == "论文" || v.Value == "报告" })
		}
		if selected := q.Get(d.Key); selected != "" && !slices.ContainsFunc(g.Values, func(v Facet) bool { return v.Value == selected }) {
			g.Values = append([]Facet{{Value: selected}}, g.Values...)
		}
		if len(g.Values) > 0 {
			out = append(out, g)
		}
	}
	return out, tags
}

func (s *Server) topTagsDB(ctx context.Context, cats []string, lang string) []string {
	// Select recent rows per indexed category before expanding the tags.
	rows, err := s.Pool.Query(ctx, `SELECT unnest(tags) t FROM (
	SELECT r.tags FROM categories c CROSS JOIN LATERAL
	(SELECT r.tags,r.created_at FROM resources r WHERE r.status='published' AND r.category=c.slug AND `+facetLanguage+` AND `+publicVisibility(s.st(ctx).HideAdult)+` AND `+withoutDeadResources+`
	 ORDER BY r.created_at DESC LIMIT 500) r
	WHERE c.slug=ANY($2) OR c.parent=ANY($2)
	ORDER BY r.created_at DESC LIMIT 500) recent
	GROUP BY t ORDER BY count(*) DESC,t LIMIT 20`, pgx.QueryExecModeExec, lang, cats)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		_ = rows.Scan(&t)
		out = append(out, t)
	}
	return out
}

type LinkView struct {
	ID           int64
	Provider     string
	Identity     string
	URL          string
	RawURI       string
	Code         string
	CodeSource   string
	Codes        []CodeView
	CheckState   string
	CheckReason  string
	CheckedAt    *time.Time
	FirstSeen    time.Time
	LastSeen     time.Time
	Magnet       map[string]any
	TorrentState map[string]any
	Status       string
}

type CodeView struct {
	Code    string
	Sources []string
	Seen    int
}

type OccurrenceView struct {
	LinkID     int64
	SourceID   string
	SourceName string
	PageURL    string
	PageIsWeb  bool
	RawTitle   string
	Evidence   string
	Published  *time.Time
	FirstSeen  time.Time
	LastSeen   time.Time
	SeenCount  int
	SourceCat  string
}

type ResourceView struct {
	ParentCategory  string `json:"-"`
	hasRelease      bool
	contentRating   classify.Rating
	Editions        []Card `json:"-"`
	ID              int64
	Title           string
	Description     string
	Category        string
	CategoryName    string
	Confidence      float32
	Tags            []string
	Meta            ingest.Meta
	Status          string
	StatusReason    string
	MergedInto      *int64
	Locks           []string
	IsTest          bool
	SourcePublished *time.Time
	FirstSeen       time.Time
	Updated         time.Time
	Created         time.Time
	OriginSource    string
	Links           []LinkView
	Occurrences     []OccurrenceView
}

func (s *Server) loadResource(ctx context.Context, id int64) (*ResourceView, error) {
	var v ResourceView
	var meta []byte
	err := s.Pool.QueryRow(ctx, `SELECT r.id, r.title, r.description, r.category, c.name, r.category_confidence, r.tags, r.meta, r.status, r.status_reason,
		r.merged_into, r.manual_locks, r.is_test_data, r.source_published_at, r.first_seen_at, r.content_updated_at, r.created_at, r.origin_source,
		coalesce((SELECT rating FROM resource_content_flags WHERE resource_id=r.id),''),coalesce(c.parent,'')
		FROM resources r JOIN categories c ON c.slug=r.category WHERE r.id=$1`, id).Scan(&v.ID, &v.Title, &v.Description, &v.Category, &v.CategoryName,
		&v.Confidence, &v.Tags, &meta, &v.Status, &v.StatusReason, &v.MergedInto, &v.Locks, &v.IsTest, &v.SourcePublished, &v.FirstSeen, &v.Updated, &v.Created, &v.OriginSource, &v.contentRating, &v.ParentCategory)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(meta, &v.Meta)
	if v.Category == "software" || v.ParentCategory == "software" {
		var m struct{ Project, Platform, Arch, Version string }
		v.hasRelease = json.Unmarshal(meta, &m) == nil && m.Project != "" && m.Platform != "" && m.Arch != "" && m.Version != ""
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, provider, identity, canonical_url, raw_uri, share_code, code_source, check_state, check_reason, checked_at,
		first_seen_at, last_seen_at, coalesce(magnet,'{}'), coalesce(torrent_state,'{}'), status FROM resource_links WHERE resource_id=$1 ORDER BY provider, id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l LinkView
		var mg, ts []byte
		if err := rows.Scan(&l.ID, &l.Provider, &l.Identity, &l.URL, &l.RawURI, &l.Code, &l.CodeSource, &l.CheckState, &l.CheckReason, &l.CheckedAt,
			&l.FirstSeen, &l.LastSeen, &mg, &ts, &l.Status); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(mg, &l.Magnet)
		_ = json.Unmarshal(ts, &l.TorrentState)
		v.Links = append(v.Links, l)
	}
	rows.Close()
	for i := range v.Links {
		crow, err := s.Pool.Query(ctx, `SELECT code, sources, seen_count FROM link_codes WHERE link_id=$1 ORDER BY cardinality(sources) DESC, seen_count DESC`, v.Links[i].ID)
		if err == nil {
			for crow.Next() {
				var c CodeView
				_ = crow.Scan(&c.Code, &c.Sources, &c.Seen)
				v.Links[i].Codes = append(v.Links[i].Codes, c)
			}
			crow.Close()
		}
	}
	orows, err := s.Pool.Query(ctx, `SELECT o.link_id, o.source_id, coalesce(s.name, o.source_id), o.page_url, o.raw_title, o.evidence, o.source_published_at,
		o.first_seen_at, o.last_seen_at, o.seen_count, o.source_category
		FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id LEFT JOIN sources s ON s.id=o.source_id
		WHERE l.resource_id=$1 ORDER BY o.first_seen_at LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	for orows.Next() {
		var o OccurrenceView
		if err := orows.Scan(&o.LinkID, &o.SourceID, &o.SourceName, &o.PageURL, &o.RawTitle, &o.Evidence, &o.Published, &o.FirstSeen, &o.LastSeen, &o.SeenCount, &o.SourceCat); err != nil {
			orows.Close()
			return nil, err
		}
		o.PageIsWeb = strings.HasPrefix(o.PageURL, "https://") || strings.HasPrefix(o.PageURL, "http://")
		if strings.HasPrefix(o.SourceID, "web:") {
			o.SourceName = "全网爬虫 · " + strings.TrimPrefix(o.SourceID, "web:")
		}
		v.Occurrences = append(v.Occurrences, o)
	}
	orows.Close()
	return &v, nil
}

func (s *Server) handleResource(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return
	}
	v, err := s.loadResource(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && v.hiddenFromPublic(s.st(r.Context()).HideAdult) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if r.URL.Query().Has("task") && !s.roundDetail(w, r, v) {
		s.notFound(w, r)
		return
	}
	if v.Status == "merged" && v.MergedInto != nil {
		http.Redirect(w, r, fmt.Sprintf("/r/%d", *v.MergedInto), http.StatusMovedPermanently)
		return
	}
	if v.Status != "published" {
		w.WriteHeader(http.StatusNotFound)
		s.render(w, r, "error", "资源不可用", map[string]string{"Message": "该资源当前不公开（已隐藏、待审核或已删除）。"})
		return
	}
	var active []LinkView
	for _, l := range v.Links {
		if l.Status == "active" {
			active = append(active, l)
		}
	}
	v.Links = active
	// Other versions are local navigation, never evidence for an online task.
	if v.hasRelease && !r.URL.Query().Has("task") && len(v.Locks) == 0 {
		rows, err := s.Pool.Query(r.Context(), `SELECT other.id,other.title FROM resources current_item
 JOIN resources other ON other.origin_source=current_item.origin_source AND other.category=current_item.category
 AND other.meta->>'project'=current_item.meta->>'project' AND other.meta->>'platform'=current_item.meta->>'platform'
 AND other.meta->>'arch'=current_item.meta->>'arch' AND other.meta->>'version'<>current_item.meta->>'version'
 WHERE current_item.id=$1 AND current_item.origin_source<>'' AND current_item.meta->>'project'<>''
 AND current_item.meta->>'platform'<>'' AND current_item.meta->>'arch'<>'' AND current_item.meta->>'version'<>''
 AND other.meta->>'version'<>'' AND other.status='published' AND resource_content_visible(other,$2) AND cardinality(other.manual_locks)=0
 AND EXISTS (SELECT FROM resource_links WHERE resource_id=other.id AND status='active')
 ORDER BY other.id DESC LIMIT 12`, v.ID, s.st(r.Context()).HideAdult)
		if err == nil {
			v.Editions, _ = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Card, error) {
				var c Card
				err := row.Scan(&c.ID, &c.Title)
				return c, err
			})
		}
	}
	v.publicOccurrences()
	s.render(w, r, "resource", v.Title, v)
}

// ---------------- online supplementary search ----------------

func queryKey(q string) string {
	return strings.Join(strings.Fields(textsearch.Normalize(q)), " ")
}

func checkSummary(c Card) string {
	switch {
	case c.Valid > 0:
		return fmt.Sprintf("有效 %d/%d", c.Valid, c.Active)
	case c.Active == 0:
		return "无可见链接"
	case c.Invalid == c.Active:
		return "已失效"
	}
	if len(c.Providers) == 1 && c.Providers[0] == "magnet" {
		return "磁力元数据，未验证可下载性"
	}
	var names []string
	for _, v := range c.States {
		names = append(names, checkLabel(v))
	}
	return strings.Join(names, " · ")
}

// apiResources is a small read-only JSON API over the local library.
func (s *Server) apiResources(w http.ResponseWriter, r *http.Request) {
	if !s.allow(r.Context(), "local:"+s.clientIP(r), s.st(r.Context()).LocalSearchPerMinute, time.Minute) {
		writeJSON(w, 429, map[string]string{"error": "rate limited"})
		return
	}
	f := filterFromQuery(r.URL.Query())
	f.Language = s.displayLanguage(r)
	f.Public = true
	l, err := s.list(r.Context(), f)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "query failed"})
		return
	}
	writeJSON(w, 200, map[string]any{"total": l.Total, "page": l.Page, "items": l.Cards})
}

// sameOrigin is the CSRF origin check for state-changing requests. Browsers set
// Sec-Fetch-Site themselves (pages cannot forge it); Origin/Referer are the fallback.
// An "Origin: null" (sent under strict referrer policies) is not trusted on its own.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "cross-site", "same-site":
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "null" {
		// opaque origin (sandboxed frame, strict referrer policy): require a same-origin Referer
		origin = r.Header.Get("Referer")
		if origin == "" {
			return false
		}
	}
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "" {
		return r.Header.Get("Sec-Fetch-Site") == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		host = fh
	}
	return strings.EqualFold(u.Host, host)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(404)
	s.render(w, r, "error", "未找到", map[string]string{"Message": "没有找到该内容。"})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return // The visitor left while the page was loading.
	}
	w.WriteHeader(500)
	s.render(w, r, "error", "出错了", map[string]string{"Message": "服务暂时出现问题，请稍后再试。"})
	logErr(r, err)
}

// otherTags keeps the tags that have no facet row of their own in this section and are
// not another section's vocabulary (a film genre is not a tag of software).
func otherTags(section string, tags []string) []string {
	foreign := map[string]bool{}
	for _, v := range append(append([]string{}, classify.Genres...), classify.Regions...) {
		foreign[v] = true
	}
	for sec := range classify.Sections {
		for _, d := range classify.Sections[sec] {
			for _, t := range d.Terms {
				foreign[t.Tag] = true
			}
		}
	}
	var out []string
	for _, t := range tags {
		if foreign[t] || classify.DimensionOf(section, t) != "" || len(t) == 4 && t[0] >= '0' && t[0] <= '9' {
			continue
		}
		out = append(out, t)
	}
	return out
}

// Cards opened from a round keep the same visibility boundary on the detail
// page. An expired or foreign task must not fall back to all known mirrors.
func (s *Server) roundDetail(w http.ResponseWriter, r *http.Request, v *ResourceView) bool {
	q := r.URL.Query()
	version, err := strconv.ParseInt(q.Get("v"), 10, 64)
	if err != nil || version < 1 || v.Status != "published" {
		return false
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT e.link_id,max(e.observed_at)
 FROM search_evidence e JOIN search_tasks t ON t.id=e.task_id JOIN resource_links l ON l.id=e.link_id
 WHERE t.id=$1 AND t.principal=$2 AND t.scope='online' AND t.expires_at>now() AND $3<=t.result_version
 AND e.version<=$3 AND l.resource_id=$4 AND l.status='active' GROUP BY e.link_id`, q.Get("task"), s.searchOwner(w, r), version, v.ID)
	if err != nil {
		return false
	}
	defer rows.Close()
	allowed := make(map[int64]time.Time)
	for rows.Next() {
		var id int64
		var observed time.Time
		if rows.Scan(&id, &observed) != nil {
			return false
		}
		allowed[id] = observed
	}
	if rows.Err() != nil {
		return false
	}
	var current []LinkView
	for _, link := range v.Links {
		if seen, ok := allowed[link.ID]; ok && link.Status == "active" {
			link.LastSeen = seen
			link.Codes = nil
			current = append(current, link)
		}
	}
	v.Links = current
	v.Occurrences = nil
	w.Header().Set("Cache-Control", "private, no-store")
	return len(current) > 0
}
