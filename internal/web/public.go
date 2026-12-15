package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

func filterFromQuery(q url.Values) Filter {
	return Filter{
		Query:    strings.TrimSpace(q.Get("q")),
		Category: q.Get("cat"),
		Tag:      q.Get("tag"),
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

var reCardKeyNoise = regexp.MustCompile(`^\s*\d{1,4}\s*[.、．]\s*|[\s《》【】\[\]（）()·:：,，.。!！?？_-]+`)

// distinctCards keeps the first card of each title (the same work shared by several sites
// arrives as several resources), up to n.
func distinctCards(cards []Card, n int) []Card {
	seen := map[string]bool{}
	out := make([]Card, 0, n)
	for _, c := range cards {
		k := strings.ToLower(reCardKeyNoise.ReplaceAllString(c.Title, ""))
		if k != "" && seen[k] {
			continue
		}
		seen[k] = true
		if out = append(out, c); len(out) == n {
			break
		}
	}
	return out
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cats, err := s.publicCategories(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	recent, err := s.list(ctx, Filter{Sort: "new", PerPage: 40, Public: true})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	updated, err := s.list(ctx, Filter{Sort: "updated", PerPage: 8, Public: true})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	st := s.st(ctx)
	lang, _ := langOf(r)
	o, _ := s.overview(ctx, st.CollectionPaused)
	s.render(w, r, "home", "", map[string]any{
		"Categories": cats, "Recent": distinctCards(recent.Cards, 18), "Updated": distinctCards(updated.Cards, 8), "Stats": s.libraryStats(ctx), "Providers": s.providers(ctx),
		"Overview": o, "Hot": s.hotSearches(ctx, 12), "PublicStatus": st.PublicStatus,
		"Activity": s.activity(ctx).Localized(lang), "OnlineSearch": st.OnlineSearchEnabled, "Engines": s.engineCount(ctx), "Collect": s.collectStats(ctx),
	})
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
	{"files", "文件", []string{"material", "dataset", "other", "uncategorized"}, true},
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
	cats, _ := s.publicCategories(ctx)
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
	f.Public = true
	f.Query = ""
	if f.Sort == "" {
		f.Sort = "new"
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
	groups, tags := categoryOptions(s.facetGroups(ctx, section, members), otherTags(section, s.topTags(ctx, members)), section, r.URL.Query())
	filtered := f.Tag != "" || f.Genre != "" || f.Region != "" || f.Year != "" || f.Format != "" ||
		f.Provider != "" || f.Check != "" || f.Days > 0 || (top != nil && top.Slug != slug)
	s.render(w, r, "list", name, map[string]any{"Heading": name, "Listing": l, "Top": top, "Providers": s.providers(ctx), "Slug": slug,
		"Tags": tags, "Facets": groups, "Filtered": filtered})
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
		if selected := q.Get(d.Key); selected != "" && !slices.ContainsFunc(g.Values, func(v Facet) bool { return v.Value == selected }) {
			g.Values = append([]Facet{{Value: selected}}, g.Values...)
		}
		if len(g.Values) > 0 {
			out = append(out, g)
		}
	}
	return out, tags
}

func (s *Server) topTagsDB(ctx context.Context, cats []string) []string {
	rows, err := s.Pool.Query(ctx, `SELECT t FROM (SELECT unnest(tags) t FROM resources WHERE status='published'
		AND category IN (SELECT slug FROM categories WHERE slug = ANY($1) OR parent = ANY($1))
		ORDER BY created_at DESC LIMIT 2000) x GROUP BY t ORDER BY count(*) DESC LIMIT 20`, cats)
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

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := s.st(ctx)
	f := filterFromQuery(r.URL.Query())
	f.PerPage = pageSize(r, st.PageSize)
	f.Public = true
	limit := 60
	local := localOnly(f.Query)
	if local {
		limit = 160
		if strings.Contains(f.Query, "://") || strings.Contains(strings.ToLower(f.Query), "magnet:") {
			limit = 4096
		}
	}
	if utf8.RuneCountInString(f.Query) > limit {
		f.Query = string([]rune(f.Query)[:limit])
	}
	// Live refreshes of the result list (sent by the page while its online search runs) only
	// read the database: they never start upstream work and do not count as a search.
	partial := r.Header.Get("X-LR-Partial") == "1"
	if !s.allow(ctx, "local:"+s.clientIP(r), st.LocalSearchPerMinute, time.Minute) {
		w.WriteHeader(http.StatusTooManyRequests)
		s.render(w, r, "error", "请求过于频繁", map[string]string{"Message": "搜索过于频繁，请稍后再试。"})
		return
	}
	if f.Sort == "" && f.Query == "" {
		f.Sort = "new"
	}
	// Online search runs by default for every keyword search: the page starts (or reuses) a
	// durable search task and refreshes its list as the worker files new results.
	var online onlineState
	if f.Query != "" && !local && !textsearch.ParseQuery(f.Query).Empty() && st.OnlineSearchEnabled {
		online.Enabled = true
		if partial || f.Page > 1 {
			online.TaskID, online.Status = s.findOnlineTask(ctx, queryKey(f.Query))
		} else {
			online.TaskID, online.Status, online.Note = s.ensureOnlineTask(ctx, f.Query, s.clientIP(r))
		}
		f.TaskID = online.TaskID
	}
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	l, err := s.list(qctx, f)
	cancel()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if f.Query != "" && !local && f.Page == 1 && !l.Empty && !partial {
		s.recordSearch(ctx, f.Query, l.Total)
	}
	cats, _ := s.publicCategories(ctx)
	s.render(w, r, "search", cmp.Or(f.Query, "全部资源"), map[string]any{"Listing": l, "Filter": f, "Categories": cats, "Providers": s.providers(ctx),
		"Online": online, "Hot": s.hotSearches(ctx, 12), "OnlineSearch": st.OnlineSearchEnabled, "Engines": s.engineCount(ctx)})
}

type onlineState struct {
	Enabled bool
	TaskID  string
	Status  string
	Note    string // why no task was started (rate limit, queue full)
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
		r.merged_into, r.manual_locks, r.is_test_data, r.source_published_at, r.first_seen_at, r.content_updated_at, r.created_at, r.origin_source
		FROM resources r JOIN categories c ON c.slug=r.category WHERE r.id=$1`, id).Scan(&v.ID, &v.Title, &v.Description, &v.Category, &v.CategoryName,
		&v.Confidence, &v.Tags, &meta, &v.Status, &v.StatusReason, &v.MergedInto, &v.Locks, &v.IsTest, &v.SourcePublished, &v.FirstSeen, &v.Updated, &v.Created, &v.OriginSource)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(meta, &v.Meta)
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
	if errors.Is(err, pgx.ErrNoRows) || err == nil && v.Category == "adult" && s.st(r.Context()).HideAdult {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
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
	s.render(w, r, "resource", v.Title, v)
}

// ---------------- online supplementary search ----------------

func queryKey(q string) string {
	return strings.Join(strings.Fields(textsearch.Normalize(q)), " ")
}

func (s *Server) handleOnlineSearchCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !sameOrigin(r) {
		writeJSON(w, 403, map[string]string{"error": "跨站请求被拒绝"})
		return
	}
	q := strings.TrimSpace(r.FormValue("q"))
	if q == "" {
		var body struct {
			Q string `json:"q"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		q = strings.TrimSpace(body.Q)
	}
	if n := utf8.RuneCountInString(q); n == 0 || n > 40 || localOnly(q) || textsearch.ParseQuery(q).Empty() {
		writeJSON(w, 400, map[string]string{"error": "关键词无效（1-40 个字符）"})
		return
	}
	if !s.st(ctx).OnlineSearchEnabled {
		writeJSON(w, 503, map[string]string{"error": "在线搜索未启用"})
		return
	}
	id, status, note := s.ensureOnlineTask(ctx, q, s.clientIP(r))
	if id == "" {
		writeJSON(w, 429, map[string]string{"error": note})
		return
	}
	writeJSON(w, 202, map[string]any{"task_id": id, "status": status})
}

// onlineReuseWindow: a finished online search that found results is reused this long
// so repeated visits cause no new upstream traffic.
const onlineReuseWindow = "30 minutes"

func (s *Server) findOnlineTask(ctx context.Context, key string) (id, status string) {
	// an empty or failed search is retried after a few minutes rather than reused for long
	_ = s.Pool.QueryRow(ctx, `SELECT id::text, status FROM search_tasks WHERE query_key=$1 AND
		(status IN ('queued','running')
		 OR finished_at > now() - interval '`+onlineReuseWindow+`' AND found > 0 AND status <> 'failed'
		 OR finished_at > now() - interval '3 minutes')
		ORDER BY created_at DESC LIMIT 1`, key).Scan(&id, &status)
	return id, status
}

// ensureOnlineTask returns the running or recent task for q, or starts a new one. When no
// task can be started (rate limit, busy queue) it returns an empty id and a reason.
func (s *Server) ensureOnlineTask(ctx context.Context, q, ip string) (id, status, note string) {
	if utf8.RuneCountInString(q) > 40 {
		q = string([]rune(q)[:40])
	}
	key := queryKey(q)
	if id, status = s.findOnlineTask(ctx, key); id != "" {
		return id, status, ""
	}
	if !s.allow(ctx, "online:"+ip, s.st(ctx).OnlineSearchPerMinute, time.Minute) {
		return "", "", "联网搜索过于频繁，本次只显示本地结果，请稍后再试"
	}
	var active int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM search_tasks WHERE status IN ('queued','running')`).Scan(&active)
	if active >= 30 {
		return "", "", "联网搜索队列繁忙，本次只显示本地结果"
	}
	id = uuid.NewString()
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		jobID, created, err := jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "online_search", Lane: jobs.LaneInteractive, Priority: 20,
			Payload: map[string]string{"task_id": id}, DedupeKey: "online_search:" + key, MaxAttempts: 2})
		if err != nil {
			return err
		}
		if !created {
			// A concurrent request created the job first; point at its task.
			return tx.QueryRow(ctx, `SELECT payload->>'task_id' FROM jobs WHERE id=$1`, jobID).Scan(&id)
		}
		_, err = tx.Exec(ctx, `INSERT INTO search_tasks (id, query_key, keyword, job_id) VALUES ($1,$2,$3,$4)`, id, key, q, jobID)
		return err
	})
	if err != nil {
		slog.Error("create online search task", "err", err)
		return "", "", "联网搜索暂时不可用，本次只显示本地结果"
	}
	return id, "queued", ""
}

func (s *Server) handleSearchTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeJSON(w, 404, map[string]string{"error": "not found"})
		return
	}
	var t struct {
		Status   string           `json:"status"`
		Keyword  string           `json:"keyword"`
		Found    int              `json:"found"`
		NewLinks int              `json:"new_links"`
		Progress json.RawMessage  `json:"progress"`
		Error    string           `json:"error,omitempty"`
		Created  time.Time        `json:"created_at"`
		Finished *time.Time       `json:"finished_at,omitempty"`
		Results  []map[string]any `json:"results"`
	}
	err := s.Pool.QueryRow(ctx, `SELECT status, keyword, found, new_links, progress, error, created_at, finished_at FROM search_tasks WHERE id=$1`, id).
		Scan(&t.Status, &t.Keyword, &t.Found, &t.NewLinks, &t.Progress, &t.Error, &t.Created, &t.Finished)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "not found"})
		return
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+cardCols+` FROM search_task_results t JOIN resources r ON r.id=t.resource_id JOIN categories c ON c.slug=r.category
		WHERE t.task_id=$1 AND r.status='published' AND NOT ($2 AND r.category='adult') ORDER BY t.created_at LIMIT 100`, id, s.st(ctx).HideAdult)
	if err == nil {
		cards, _ := scanCards(rows)
		for _, c := range cards {
			names := []string{}
			for _, p := range c.Providers {
				names = append(names, funcs["provider"].(func(string) string)(p))
			}
			t.Results = append(t.Results, map[string]any{"id": c.ID, "title": c.Title, "category": c.CategoryName, "providers": names,
				"check": checkSummary(c), "first_seen": ago(c.FirstSeen)})
		}
	}
	if t.Results == nil {
		t.Results = []map[string]any{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, t)
}

func checkSummary(c Card) string {
	switch {
	case c.Valid > 0:
		return "有效"
	case c.Invalid > 0 && c.Valid == 0:
		return "已失效"
	}
	return "待检查"
}

// apiResources is a small read-only JSON API over the local library.
func (s *Server) apiResources(w http.ResponseWriter, r *http.Request) {
	if !s.allow(r.Context(), "local:"+s.clientIP(r), s.st(r.Context()).LocalSearchPerMinute, time.Minute) {
		writeJSON(w, 429, map[string]string{"error": "rate limited"})
		return
	}
	f := filterFromQuery(r.URL.Query())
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
