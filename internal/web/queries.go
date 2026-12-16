package web

import (
	"github.com/jackc/pgx/v5"
	"regexp"
	"slices"
	"sort"
	"strconv"

	"context"
	"fmt"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/linkid"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/textsearch"
)

type Card struct {
	TaskID                                  string `json:"-"`
	Version                                 int64  `json:"-"`
	ID                                      int64
	Title                                   string
	Category                                string
	CategoryName                            string
	Tags                                    []string
	Providers                               []string
	Size                                    int64
	FirstSeen                               time.Time
	Updated                                 time.Time
	SourcePublished                         *time.Time
	Valid, Invalid                          int
	Active                                  int
	States                                  []string
	CheckedAt                               *time.Time
	Round                                   bool
	CrossLanguage                           bool
	SourceHost, PageLanguage, TitleLanguage string
	IsTest                                  bool
	Status                                  string
	Summary                                 string // first sentences of the description ("" when there is none)
}

var reSummaryNoise = regexp.MustCompile(`[◎●★☆■□◆◇▲△▼▽○【】\[\]「」『』]+|(?i)https?://\S+|(提取码|访问码|密码)\s*[:：]?\s*\w{4,8}`)

var reSummaryAd = regexp.MustCompile(`(?i)(进群|加群|加\s*vx|加微信|vx[:：]|微信号|公众号|关注我们|扫码|qq群)`)

var reSpacedLabel = regexp.MustCompile(`(?:^|\s)(译|片|年|产|类|语|字|国|地|导|编|主|简|集|片|上)\s+(名|代|地|别|言|幕|家|区|演|剧|介|数|长|映)(?:\s|$)`)

// cardSummary is a one-paragraph description for cards: noise removed, at most ~120 runes,
// empty when it would only repeat the title.
func cardSummary(desc, title string) string {
	if strings.Count(strings.ToLower(desc), "file:") >= 2 || reSummaryAd.MatchString(desc) {
		return "" // a file listing or an advert, not a description
	}
	d := reSummaryNoise.ReplaceAllString(desc, " ")
	d = strings.Join(strings.Fields(d), " ")
	// release notes write their field names letter-spaced ("◎译　　名", "年 代"): join them and
	// separate the fields, so "译名 PolarStar · 片名 北极星 · 年代 2017" reads as a summary
	d = reSpacedLabel.ReplaceAllString(d, " · $1$2 ")
	d = strings.TrimLeft(strings.Join(strings.Fields(d), " "), " ·")
	if d == "" || strings.EqualFold(strings.TrimSpace(d), strings.TrimSpace(title)) || len([]rune(d)) < 6 {
		return ""
	}
	if r := []rune(d); len(r) > 120 {
		d = string(r[:120]) + "…"
	}
	return d
}

type Filter struct {
	NativeDHT        bool
	ResourceLanguage string
	Language         string // UI language for public relevance and discovery ordering
	BrowseCategory   bool   // category pages can browse all matching resources

	Query        string
	Category     string
	Tag          string
	Genre        string // facet tags (题材 / 地区 / 年份)
	Region       string
	Year         string
	Format       string // facet tag of the 版本/格式/特性 row
	Provider     string
	Check        string
	Days         int
	Sort         string // new | updated | relevance
	Page         int
	PerPage      int
	Statuses     []string // default published
	TaskID       string
	Version      int64
	Public       bool   // visitor-facing listing: honours the "hide adult content" setting
	OriginSource string // resources created from this source (e.g. "web:<host>")
}

type Listing struct {
	Cards  []Card
	Total  int
	Capped bool
	Page   int
	Pages  int
	Filter Filter
	Empty  bool // query had no searchable terms
}

const cardCols = `r.id, r.title, r.category, c.name, r.tags, coalesce((r.meta->>'size')::bigint,0), r.first_seen_at, r.content_updated_at,
	r.source_published_at, r.is_test_data, r.status,
	coalesce((SELECT array_agg(DISTINCT provider ORDER BY provider) FROM resource_links WHERE resource_id=r.id AND status='active'), '{}'),
	(SELECT count(*) FROM resource_links WHERE resource_id=r.id AND status='active' AND check_state='valid'),
	(SELECT count(*) FROM resource_links WHERE resource_id=r.id AND status='active' AND check_state='invalid'),
 (SELECT array_agg(DISTINCT check_state) FROM resource_links WHERE resource_id=r.id AND status='active'),
 (SELECT count(*) FROM resource_links WHERE resource_id=r.id AND status='active'),
 (SELECT max(checked_at) FROM resource_links WHERE resource_id=r.id AND status='active'), left(r.description, 400),coalesce(r.meta->>'page_language',''),coalesce(r.meta->>'title_language',''),false AS alias_match,'' AS source_host`

func scanCards(rows interface {
	Next() bool
	Scan(...any) error
	Close()
}) ([]Card, error) {
	defer rows.Close()
	var out []Card
	for rows.Next() {
		var c Card
		if err := rows.Scan(&c.ID, &c.Title, &c.Category, &c.CategoryName, &c.Tags, &c.Size, &c.FirstSeen, &c.Updated, &c.SourcePublished, &c.IsTest, &c.Status,
			&c.Providers, &c.Valid, &c.Invalid, &c.States, &c.Active, &c.CheckedAt, &c.Summary, &c.PageLanguage, &c.TitleLanguage, &c.CrossLanguage, &c.SourceHost); err != nil {
			return nil, err
		}

		c.Summary = cardSummary(c.Summary, c.Title)
		out = append(out, c)
	}
	return out, nil
}

// Exact link lookups use the unique provider/identity index. They are
// deliberately local: share passwords and magnet trackers are not keywords.
func linkQuery(q string) (linkid.Link, bool) {
	q = strings.TrimSpace(q)
	if hash, ok := linkid.NormalizeBTIH(q); ok {
		q = "magnet:?xt=urn:btih:" + hash
	}
	low := strings.ToLower(q)
	if strings.HasPrefix(low, "btih:") || strings.HasPrefix(low, "btmh:") {
		q = "magnet:?xt=urn:" + q
	}
	l, err := linkid.Parse(q)
	if err != nil {
		if doc, ok := linkid.AttachmentIdentity(q); ok {
			return doc, true
		}
	}
	if err != nil && (strings.Contains(q, "://") || strings.Contains(low, "magnet:")) {
		// A share copied from a post often has a heading and a password.
		if links := linkid.ExtractText(q); len(links) == 1 {
			return links[0].Link, true
		}
	}
	return l, err == nil
}

func localOnly(q string) bool {
	if _, ok := linkQuery(q); ok {
		return true
	}
	l := strings.ToLower(strings.TrimSpace(q))
	return strings.Contains(l, "://") || strings.Contains(l, "magnet:") || textsearch.ParseFilters(q).Advanced()
}

func (s *Server) list(ctx context.Context, f Filter) (*Listing, error) {
	if f.PerPage <= 0 || f.PerPage > 100 {
		f.PerPage = 24
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.TaskID == "" && !f.BrowseCategory && f.Page > 200 {
		f.Page = 200
	}
	var where []string
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if len(f.Statuses) == 0 {
		where = append(where, "r.status='published'")
	} else {
		where = append(where, "r.status = ANY("+arg(f.Statuses)+")")
	}
	rank := "0"
	queryTitle := strings.TrimSpace(f.Query)
	res := &Listing{Filter: f, Page: f.Page}
	if l, ok := linkQuery(f.Query); ok {
		where = append(where, "r.id IN (SELECT resource_id FROM resource_links WHERE status='active' AND provider="+arg(l.Provider)+" AND identity="+arg(l.Identity)+")")
	} else if strings.TrimSpace(f.Query) != "" {
		filters := textsearch.ParseFilters(f.Query)
		queryTitle = filters.Keywords
		q := textsearch.ParseQuery(queryTitle)
		if q.Empty() {
			res.Empty = true
			return res, nil
		}
		p := "TASK_RANK"
		if f.TaskID == "" {
			p = arg(q.TSQuery())
			where = append(where, "r.search_tsv @@ "+p+"::tsquery")
		}
		// Apply literal title filters to the full-text shortlist. strpos makes
		// %, _ and punctuation literal and all user input stays parameterized.
		const normalizedTitle = "lower(normalize(r.title, NFKC))"
		for _, phrase := range filters.Phrases {
			where = append(where, "strpos("+normalizedTitle+","+arg(phrase)+")>0")
		}
		for _, omit := range filters.Exclude {
			where = append(where, "strpos("+normalizedTitle+","+arg(omit)+")=0")
		}
		rank = "ts_rank(r.search_tsv, " + p + "::tsquery)"
	}
	var categorySet string
	if f.Category != "" {
		// a top-level category includes its subcategories; a section lists several
		cats := strings.Split(f.Category, ",")
		if f.Public {
			cats = publicMembers(cats, s.st(ctx).HideAdult)
		}
		codes := arg(cats)
		categorySet = "SELECT slug FROM categories WHERE slug = ANY(" + codes + ") OR parent = ANY(" + codes + ")"
	}
	if f.ResourceLanguage == "und" {
		where = append(where, "NOT EXISTS (SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND cardinality(rl.codes)>0)")
	} else if f.ResourceLanguage != "" {
		where = append(where, "r.id IN (SELECT resource_id FROM resource_languages WHERE codes @> ARRAY["+arg(f.ResourceLanguage)+"::text])")
	}
	if f.OriginSource != "" {
		where = append(where, "r.origin_source = "+arg(f.OriginSource))
	}
	if f.Public && s.st(ctx).HideAdult {
		where = append(where, "r.category <> 'adult'")
	}
	for _, t := range []string{f.Tag, f.Genre, f.Region, f.Year, f.Format} {
		if t != "" {
			where = append(where, "r.tags @> ARRAY["+arg(t)+"]::text[]")
		}
	}
	// A resource may have several mirrors. Both filters must match one link.
	prefix := ""
	if f.TaskID != "" {
		// Shadow the link relation for every predicate and card subquery in this statement.
		prefix = `WITH resource_links AS MATERIALIZED (SELECT l.*,e.seen,e.variant,e.host,e.trust FROM public.resource_links l JOIN
 (SELECT link_id,min(observed_at) seen,min(variant) variant,(array_agg(CASE WHEN confidence>0 THEN origin_host ELSE '' END ORDER BY variant,confidence DESC,origin_host))[1] host,max(confidence) trust FROM search_evidence WHERE task_id=` + arg(f.TaskID) + ` AND version<=` + arg(f.Version) + ` GROUP BY link_id) e ON e.link_id=l.id WHERE l.status='active') `
	}
	if f.NativeDHT || f.TaskID != "" || f.Provider != "" || f.Check != "" {
		link := "EXISTS (SELECT 1 FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'"
		if f.NativeDHT {
			link += " AND EXISTS (SELECT FROM link_occurrences o WHERE o.link_id=l.id AND o.source_id='native-dht')"
		}
		if f.Provider != "" {
			link += " AND l.provider=" + arg(f.Provider)
		}
		if f.Check != "" {
			link += " AND l.check_state=" + arg(f.Check)
		}
		where = append(where, link+")")
	}
	if f.Days > 0 {
		where = append(where, "r.content_updated_at > now() - "+arg(f.Days)+" * interval '1 day'")
	}
	baseWhere := strings.Join(where, " AND ")
	w := baseWhere
	if categorySet != "" {
		w += " AND r.category IN (" + categorySet + ")"
	}
	order := "r.created_at DESC, r.id DESC"
	switch f.Sort {
	case "updated":
		order = "r.content_updated_at DESC, r.id DESC"
	case "relevance", "":
		if rank != "0" {
			order = rank + " DESC, r.content_updated_at DESC, r.id DESC"
		}
	}
	// Cap broad searches, but keep every page reachable when browsing a category.
	const capN = 2000
	countSQL := `SELECT count(*) FROM resources r WHERE ` + w
	if f.TaskID == "" && !f.BrowseCategory {
		countSQL = `SELECT count(*) FROM (SELECT 1 FROM resources r WHERE ` + w + ` LIMIT ` + fmt.Sprint(capN+1) + `) x`
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, prefix+countSQL, args...).Scan(&res.Total); err != nil {
		return nil, err
	}
	if f.TaskID == "" && !f.BrowseCategory && res.Total > capN {
		res.Total, res.Capped = capN, true
	}
	res.Pages = (res.Total + f.PerPage - 1) / f.PerPage
	res.Page = min(res.Page, max(1, res.Pages))
	if rank != "0" && (f.Sort == "" || f.Sort == "relevance") {
		if f.TaskID != "" {
			order = strings.Replace(order, "TASK_RANK", arg(textsearch.ParseQuery(queryTitle).TSQuery()), 1)
		}
		q := arg(queryTitle)
		langQuery, evidence, quality := queryTitle, "", ""
		if f.TaskID != "" {
			langQuery = ""
			evidence = `(select min(variant) from resource_links where resource_id=r.id)>0 ASC,
 row_number() over(partition by lower(r.title) order by r.id desc), `
			quality = `(select max(trust) from resource_links where resource_id=r.id) DESC,
 (select max(case check_state when 'valid' then 2 when 'invalid' then 0 else 1 end) from resource_links where resource_id=r.id) DESC, `
		}
		// Keep exact and literal title matches ahead of body-only hits.
		order = "CASE WHEN lower(r.title)=lower(" + q + ") THEN 2 WHEN strpos(lower(r.title),lower(" + q + "))>0 THEN 1 ELSE 0 END DESC, " +
			evidence + languageOrder(langQuery, f.Language, arg) + quality + "(strpos(lower(r.title),lower(" + q + "))=1) DESC, " + order
	}
	window := ` ORDER BY ` + order + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, (res.Page-1)*f.PerPage)
	cardsSQL := `SELECT ` + cardCols + ` FROM resources r JOIN categories c ON c.slug=r.category `
	if f.Sort == "language" && f.Language != "" && f.TaskID == "" && f.Query == "" {
		// Rerank bounded, disjoint windows of recent IDs before pagination.
		// Avoid a language scan of the whole library and keep older items reachable.
		pages := max(1, 600/f.PerPage)
		offset := (res.Page - 1) / pages * pages * f.PerPage
		within := (res.Page - 1) % pages * f.PerPage
		localized := languageOrder("", f.Language, arg) + order
		size := pages * f.PerPage
		candidates := "SELECT r.id,r.title,r.meta,r.created_at FROM resources r WHERE " + w
		// With a sparse category, scanning global recency can read the whole
		// library. Take at most the required prefix per slug via the category
		// index, then apply a single global offset before language ordering.
		if f.BrowseCategory && categorySet != "" && (f.ResourceLanguage == "" || f.ResourceLanguage == "und") {
			candidates = "SELECT r.* FROM (" + categorySet + ") cat CROSS JOIN LATERAL (" +
				"SELECT r.id,r.title,r.meta,r.created_at FROM resources r WHERE r.category=cat.slug AND " + baseWhere +
				" ORDER BY " + order + fmt.Sprintf(" LIMIT %d) r", offset+size)
		}
		cardsSQL += "JOIN (SELECT r.id FROM (" + candidates +
			" ORDER BY " + order + fmt.Sprintf(" LIMIT %d OFFSET %d", size, offset) +
			") r ORDER BY " + localized + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, within) +
			") p ON p.id=r.id ORDER BY " + localized
	} else if f.BrowseCategory || res.Page > 1 {
		// Fetch link summaries for just the current page, even for deep offsets.
		cardsSQL += `JOIN (SELECT r.id FROM resources r WHERE ` + w + window + `) p ON p.id=r.id ORDER BY ` + order
	} else {
		cardsSQL += `WHERE ` + w + window
	}
	if f.TaskID != "" {
		cardsSQL = strings.Replace(cardsSQL, "false AS alias_match,'' AS source_host", `(select min(variant)>0 from resource_links where resource_id=r.id), (select host from resource_links where resource_id=r.id order by variant,trust desc,host limit 1)`, 1)
		cardsSQL = strings.Replace(cardsSQL, "r.first_seen_at,", "(select min(seen) from resource_links where resource_id=r.id),", 1)
	}
	rows, err := tx.Query(ctx, prefix+cardsSQL, args...)
	if err != nil {
		return nil, err
	}
	res.Cards, err = scanCards(rows)
	for i := range res.Cards {
		res.Cards[i].Round = f.TaskID != ""
		res.Cards[i].TaskID, res.Cards[i].Version = f.TaskID, f.Version
	}
	if err == nil {
		err = rows.Err()
	}
	return res, err
}

type CategoryCount struct {
	Slug, Name, Parent string
	Count              int // including subcategories
	Own                int // resources classified at this level only
	Children           []CategoryCount
}

// categoryCounts returns top-level categories (with their subcategories nested) and counts
// of published resources; a top-level count includes its subcategories.
func (s *Server) categoryCountsDB(ctx context.Context) ([]CategoryCount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT c.slug, c.name, coalesce(c.parent,''), (SELECT count(*) FROM resources r WHERE r.category=c.slug AND r.status='published')
		FROM categories c ORDER BY c.sort, c.slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var flat []CategoryCount
	for rows.Next() {
		var c CategoryCount
		if err := rows.Scan(&c.Slug, &c.Name, &c.Parent, &c.Own); err != nil {
			return nil, err
		}
		c.Count = c.Own
		flat = append(flat, c)
	}
	idx := map[string]int{}
	var out []CategoryCount
	for _, c := range flat {
		if c.Parent == "" {
			idx[c.Slug] = len(out)
			out = append(out, c)
		}
	}
	for _, c := range flat {
		if c.Parent == "" {
			continue
		}
		i, ok := idx[c.Parent]
		if !ok { // orphan: show as top-level
			out = append(out, c)
			continue
		}
		out[i].Children = append(out[i].Children, c)
		out[i].Count += c.Count
	}
	return out, nil
}

// Adult remains an independent rule and moderation category. Only the
// visitor tree nests it under Video. Do not mutate shared cached slices.
func (s *Server) publicCategories(ctx context.Context) ([]CategoryCount, error) {
	cats, err := s.categoryCounts(ctx)
	if err != nil {
		return nil, err
	}
	hide := s.st(ctx).HideAdult
	out := make([]CategoryCount, 0, len(cats))
	var adult CategoryCount
	for _, c := range cats {
		if c.Slug == "adult" {
			adult = c
			continue
		}
		out = append(out, c)
	}
	if !hide && adult.Slug != "" {
		if video, _ := findCategory(out, "video"); video != nil {
			adult.Parent = "video"
			video.Children = append(slices.Clone(video.Children), adult)
			video.Count += adult.Count
		}
	}
	return out, nil
}

// Keep the member list in the facet cache key and use it for RSS, search
// and the UI, so counts match the actual publicly visible result set.
func publicMembers(slugs []string, hide bool) []string {
	if !hide && slices.Contains(slugs, "video") && !slices.Contains(slugs, "adult") {
		return append(slices.Clone(slugs), "adult")
	}
	return slugs
}

// Facet is one value of a facet with its count in the current category.
type Facet struct {
	Value string
	Count int
}

// FacetGroup is one facet row of a section page (题材 / 用途 / 类型 / 格式 / 年份 …).
type FacetGroup struct {
	Key, Label string
	Values     []Facet
}

// sectionFor is the vocabulary section of a category page (virtual 文件 uses 素材's).
func sectionFor(slug string) string {
	if slug == "adult" {
		return "video"
	}
	if slug == "files" {
		return "material"
	}
	if p := classify.BuiltinParents[slug]; p != "" {
		return p
	}
	return slug
}

// facetGroupsDB counts the facet tags of a section's resources, grouped by the section's own
// dimensions; tags of other sections never appear.
func (s *Server) facetGroupsDB(ctx context.Context, section string, slugs []string) []FacetGroup {
	rows, err := s.Pool.Query(ctx, `SELECT t, count(*) FROM (SELECT unnest(tags) t FROM resources
		WHERE status='published' AND category IN (SELECT slug FROM categories WHERE slug = ANY($1) OR parent = ANY($1))) x
		GROUP BY t ORDER BY 2 DESC, t LIMIT 400`, slugs)
	if err != nil {
		return nil
	}
	byKey := map[string][]Facet{}
	for rows.Next() {
		var f Facet
		if rows.Scan(&f.Value, &f.Count) != nil {
			continue
		}
		k := classify.DimensionOf(section, f.Value)
		if k == "year" {
			if y, _ := strconv.Atoi(f.Value); y < 1900 || y > time.Now().Year()+1 {
				continue
			}
		}
		if k != "" {
			byKey[k] = append(byKey[k], f)
		}
	}
	rows.Close()
	var out []FacetGroup
	for _, d := range classify.Sections[section] {
		vals := byKey[d.Key]
		if len(vals) == 0 {
			continue
		}
		if d.Key == "year" {
			sort.Slice(vals, func(i, j int) bool { return vals[i].Value > vals[j].Value })
		}
		out = append(out, FacetGroup{Key: d.Key, Label: d.Label, Values: vals})
	}
	return out
}

// facets returns genre, region and year facet values of published resources in a category
// (with its subcategories), most frequent first (years newest first).
func (s *Server) facetsDB(ctx context.Context, slugs []string) (genres, regions, years []Facet) {
	rows, err := s.Pool.Query(ctx, `SELECT t, count(*) FROM (SELECT unnest(tags) t FROM resources
		WHERE status='published' AND category IN (SELECT slug FROM categories WHERE slug = ANY($1) OR parent = ANY($1))) x
		WHERE t = ANY($2) OR t ~ '^(19|20)[0-9]{2}$' GROUP BY t ORDER BY 2 DESC`, slugs, append(append([]string{}, classify.Genres...), classify.Regions...))
	if err != nil {
		return
	}
	defer rows.Close()
	isRegion := map[string]bool{}
	for _, r := range classify.Regions {
		isRegion[r] = true
	}
	for rows.Next() {
		var f Facet
		if rows.Scan(&f.Value, &f.Count) != nil {
			continue
		}
		switch {
		case isRegion[f.Value]:
			regions = append(regions, f)
		case len(f.Value) == 4 && f.Value[0] >= '0' && f.Value[0] <= '9':
			if y, _ := strconv.Atoi(f.Value); y >= 1900 && y <= time.Now().Year()+1 {
				years = append(years, f)
			}
		default:
			genres = append(genres, f)
		}
	}
	sort.Slice(years, func(i, j int) bool { return years[i].Value > years[j].Value })
	if len(years) > 16 {
		years = years[:16]
	}
	return
}

// findCategory returns the category and its top-level parent from a categoryCounts result.
func findCategory(cats []CategoryCount, slug string) (cur, top *CategoryCount) {
	for i := range cats {
		if cats[i].Slug == slug {
			return &cats[i], &cats[i]
		}
		for j := range cats[i].Children {
			if cats[i].Children[j].Slug == slug {
				return &cats[i].Children[j], &cats[i]
			}
		}
	}
	return nil, nil
}

type LibraryStats struct {
	Resources  int
	Links      int
	New24h     int
	Updated24h int
	Providers  []struct {
		Provider string
		Count    int
	}
	LastRun *time.Time
}

func (s *Server) libraryStatsDB(ctx context.Context) LibraryStats {
	var st LibraryStats
	_ = s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE created_at > now() - interval '24 hours'),
		count(*) FILTER (WHERE content_updated_at > now() - interval '24 hours' AND created_at <= now() - interval '24 hours') FROM resources WHERE status='published'`).
		Scan(&st.Resources, &st.New24h, &st.Updated24h)
	rows, err := s.Pool.Query(ctx, `SELECT l.provider, count(*) FROM resource_links l JOIN resources r ON r.id=l.resource_id
		WHERE r.status='published' AND l.status='active' GROUP BY l.provider ORDER BY 2 DESC`)
	if err == nil {
		for rows.Next() {
			var p struct {
				Provider string
				Count    int
			}
			_ = rows.Scan(&p.Provider, &p.Count)
			st.Links += p.Count
			st.Providers = append(st.Providers, p)
		}
		rows.Close()
	}
	_ = s.Pool.QueryRow(ctx, `SELECT max(finished_at) FROM crawl_runs WHERE status IN ('completed','partial','no_updates')`).Scan(&st.LastRun)
	return st
}

// providers lists provider ids that exist in the library (for filters).
func (s *Server) providersDB(ctx context.Context) []string {
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT provider FROM resource_links WHERE status='active' ORDER BY 1`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		out = append(out, p)
	}
	return out
}
