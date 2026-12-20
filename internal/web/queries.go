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
	Members                                 []Card     `json:"-"`
	Chapters                                int        `json:"-"`
	Origin                                  string     `json:"-"`
	Observed                                *time.Time `json:"-"`
	NativeVerified                          bool       `json:"-"`
	Languages                               []string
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

// A result observed by an online source may not have been probed at all.
// Show the best surviving mirror, without claiming that a magnet was tested.
func (c Card) Availability() string {
	if c.Valid > 0 {
		return "有效"
	}
	if c.Active > 0 && c.Invalid == c.Active {
		return "已失效"
	}
	for _, state := range []string{"needs_code", "needs_login", "restricted", "unknown", "unchecked"} {
		if state == "unchecked" && !c.Round && c.Origin == "" {
			continue
		}
		if slices.Contains(c.States, state) {
			return checkLabel(state)
		}
	}
	return ""
}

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
	homePreview      bool // bounded home sections only, no total or pagination
	group            bool
	browseTotal      int // public navigation count, never used to select or cache rows
	HybridTask       string
	withFacets       bool
	Before           time.Time
	NativeDHT        bool
	ResourceLanguage string
	Language         string // UI language for public relevance and discovery ordering
	BrowseCategory   bool   // category pages can browse all matching resources

	Query        string
	Category     string
	Tag          string
	Level        string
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
	Groups, LinkCount int `json:"-"`
	categories        []CategoryCount
	providers         []string
	Cards             []Card
	Total             int
	Capped            bool
	Page              int
	Pages             int
	Filter            Filter
	Empty             bool // query had no searchable terms
}

const cardCols = `r.id, r.title, r.category, c.name, r.tags, coalesce((r.meta->>'size')::bigint,0), r.first_seen_at, r.content_updated_at,
	r.source_published_at, r.is_test_data, r.status,
	lc.providers, lc.valid, lc.invalid, lc.states, lc.active, lc.checked_at, left(r.description, 400),coalesce(r.meta->>'page_language',''),coalesce(r.meta->>'title_language',''),false AS alias_match,'' AS source_host, coalesce(nullif((SELECT codes FROM resource_languages WHERE resource_id=r.id),'{}'),
 CASE WHEN r.meta->'languages' @> '[{"source":"opds_language","aspect":"catalog","language":"mul"}]' THEN ARRAY['mul'] END)`

const linkSummary = ` CROSS JOIN LATERAL (
 SELECT coalesce(array_agg(DISTINCT provider ORDER BY provider),'{}') providers,
 count(*) FILTER (WHERE check_state='valid') valid, count(*) FILTER (WHERE check_state='invalid') invalid,
 array_agg(DISTINCT check_state) states, count(*) active, coalesce(max(checked_at) FILTER (WHERE check_state='valid'),max(checked_at)) checked_at
 FROM resource_links WHERE resource_id=r.id AND status='active') lc `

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
			&c.Providers, &c.Valid, &c.Invalid, &c.States, &c.Active, &c.CheckedAt, &c.Summary, &c.PageLanguage, &c.TitleLanguage, &c.CrossLanguage, &c.SourceHost, &c.Languages); err != nil {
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

// Home reads only the newest rows. Probe each selected resource's links by
// resource_id instead of collecting all dead links for each preview. As in
// withoutDeadResources, a resource with no active links remains visible.
const homeVisibleLinks = `coalesce((SELECT bool_or(link.check_state <> 'invalid')
 FROM resource_links link WHERE link.resource_id=r.id AND link.status='active'),true)`

// Keep untested resources and resources with any surviving mirror. The
// small invalid set is hashed once instead of probing the entire catalog.
const withoutDeadResources = `r.id NOT IN (
 SELECT DISTINCT bad.resource_id FROM resource_links bad
 WHERE bad.status='active' AND bad.check_state='invalid'
 AND NOT EXISTS (SELECT FROM resource_links mirror WHERE mirror.resource_id=bad.resource_id
 AND mirror.status='active' AND mirror.check_state<>'invalid'))`

// For versioned downloads, the actual release usually starts with the
// requested name and version. For other queries a prefix alone must not
// displace a matching edition in the requested language.
func titlePriority(q, title string) string {
	exact := "CASE WHEN lower(r.title)=lower(" + q + ") THEN 3 "
	if len(textsearch.Versions(title)) > 0 {
		exact += "WHEN starts_with(lower(r.title),lower(" + q + ")) THEN 2 "
	}
	return exact + "WHEN strpos(lower(r.title),lower(" + q + "))>0 THEN 1 ELSE 0 END DESC, "
}

func (s *Server) list(ctx context.Context, f Filter) (*Listing, error) {
	if f.PerPage <= 0 || f.PerPage > 200 {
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
		// A mixed search already requires a surviving active mirror below.
		if f.Check == "" && f.TaskID == "" && f.HybridTask == "" {
			if f.homePreview {
				where = append(where, homeVisibleLinks)
			} else {
				where = append(where, withoutDeadResources)
			}
		}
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
			expr := longIdentifierQuery(queryTitle)
			if expr != "" {
				where = append(where, "strpos(lower(r.title),"+arg(strings.ToLower(queryTitle))+")>0")
			} else {
				expr = indexQuery(f.Query, f.Language)
			}
			if expr == "" {
				expr = q.TSQuery()
			}
			p = arg(expr)
			match := "r.search_tsv @@ " + p + "::tsquery"
			if f.HybridTask != "" {
				// Force a primary-key lookup on the union. IN (subquery) can turn
				// a handful of hits into a hash join over the entire resource table.
				// ANY tests membership, so duplicate mirrors need no separate sort.
				task, ver, before := arg(f.HybridTask), arg(f.Version), arg(f.Before)
				match = `r.id=ANY(ARRAY(SELECT r.id FROM resources r WHERE ` + match + ` AND r.first_seen_at<` + before + `
 UNION ALL SELECT l.resource_id FROM search_evidence e JOIN resource_links l ON l.id=e.link_id
 WHERE e.task_id=` + task + ` AND e.version<=` + ver + ` AND l.status='active' AND l.check_state<>'invalid'))`
			}
			where = append(where, match)
		}
		// Apply literal title filters to the full-text shortlist. strpos makes
		// %, _ and punctuation literal and all user input stays parameterized.
		const normalizedTitle = "lower(normalize(r.title, NFKC))"
		for _, literal := range []string{"c++", "c#", ".net"} {
			if strings.Contains(textsearch.Normalize(queryTitle), literal) {
				where = append(where, "strpos("+normalizedTitle+","+arg(literal)+")>0")
			}
		}
		for _, ver := range textsearch.Versions(queryTitle) {
			where = append(where, normalizedTitle+" ~ "+arg("(^|[^0-9.])v?"+ver+"($|[^0-9])"))
		}
		for _, phrase := range filters.Phrases {
			where = append(where, "strpos("+normalizedTitle+","+arg(phrase)+")>0")
		}
		for _, omit := range filters.Exclude {
			where = append(where, "strpos("+normalizedTitle+","+arg(omit)+")=0")
		}
		rank = "ts_rank(r.search_tsv, " + p + "::tsquery)"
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
	for _, t := range []string{f.Tag, f.Level, f.Genre, f.Region, f.Year, f.Format} {
		if t != "" {
			where = append(where, "r.tags @> ARRAY["+arg(t)+"]::text[]")
		}
	}
	// Preserve the keyword and visibility predicates before applying chips.
	// Bound the facet work separately so a selected category can be changed.
	var facetWhere string
	facetArgs := args
	if f.withFacets && f.HybridTask != "" {
		facetWhere = strings.Join(where, " AND ")
	}
	// A resource may have several mirrors. Both filters must match one link.
	prefix := ""
	if f.TaskID != "" {
		// Shadow the link relation for every predicate and card subquery in this statement.
		prefix = taskLinks(arg(f.TaskID), arg(f.Version))
	}
	if f.HybridTask != "" || f.NativeDHT || f.TaskID != "" || f.Provider != "" || f.Check != "" {
		link := "EXISTS (SELECT 1 FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'"
		if f.NativeDHT {
			link += " AND EXISTS (SELECT FROM link_occurrences o WHERE o.link_id=l.id AND o.source_id='native-dht')"
		}
		if f.Provider != "" {
			link += " AND l.provider=" + arg(f.Provider)
		}
		if f.Check != "" {
			link += " AND l.check_state=" + arg(f.Check)
		} else if len(f.Statuses) == 0 {
			link += " AND l.check_state<>'invalid'"
		}
		where = append(where, link+")")
	}
	if f.Days > 0 {
		where = append(where, "r.content_updated_at > now() - "+arg(f.Days)+" * interval '1 day'")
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
	baseWhere := strings.Join(where, " AND ")
	w := baseWhere
	if categorySet != "" {
		w += " AND r.category IN (" + categorySet + ")"
	}
	// Only the title, URL and timestamp appear in the home sidebar.
	if f.homePreview && f.Sort == "updated" {
		rows, err := s.Pool.Query(ctx, "SELECT r.id,r.title,r.content_updated_at FROM resources r WHERE "+w+" ORDER BY r.content_updated_at DESC, r.id DESC LIMIT "+strconv.Itoa(f.PerPage), args...)
		if err != nil {
			return nil, err
		}
		res.Cards, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Card, error) {
			var c Card
			err := row.Scan(&c.ID, &c.Title, &c.Updated)
			return c, err
		})
		return res, err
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
	plainBrowse := f.BrowseCategory && categorySet != "" && f.TaskID == "" && len(args) == 1
	if plainBrowse {
		// Unfiltered browsing has just the category array. Count the disjoint
		// ranges through the same narrow per-category index as the card query,
		// instead of walking every published row for a small section.
		countSQL = `SELECT coalesce(sum(part.n),0)::bigint FROM (` + categorySet + `) cat
   CROSS JOIN LATERAL (SELECT count(*) n FROM resources r WHERE r.category=cat.slug AND ` + baseWhere + `) part`
	} else if f.TaskID == "" && !f.BrowseCategory {
		countSQL = `SELECT count(*) FROM (SELECT 1 FROM resources r WHERE ` + w + ` LIMIT ` + fmt.Sprint(capN+1) + `) x`
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if facetWhere != "" {
		rows, err := tx.Query(ctx, `WITH hits AS MATERIALIZED (
 SELECT r.id,r.category FROM resources r WHERE `+facetWhere+`
 AND EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.status='active' AND l.check_state<>'invalid')
 ORDER BY r.id DESC LIMIT 4000
)
 SELECT coalesce(c.parent,c.slug),coalesce(p.name,c.name),count(distinct h.id),array_agg(distinct l.provider)
 FROM hits h JOIN categories c ON c.slug=h.category LEFT JOIN categories p ON p.slug=c.parent
 JOIN resource_links l ON l.resource_id=h.id WHERE l.status='active' AND l.check_state<>'invalid'
 GROUP BY 1,2 ORDER BY 3 DESC,1`, append([]any{pgx.QueryExecModeExec}, facetArgs...)...)
		if err != nil {
			return nil, err
		}
		res.categories, res.providers, err = scanSearchFacets(rows)
		if err != nil {
			return nil, err
		}
	}
	// Keep matched rows inside one statement. Count and rank the same bounded
	// set, then read mirrors only for the requested page in this snapshot.
	ranked := rank != "0" && (f.Sort == "" || f.Sort == "relevance") && !f.BrowseCategory && f.TaskID == ""
	var ids []int64
	if ranked {
		q := arg(queryTitle)
		fresh := ""
		if f.HybridTask != "" {
			fresh = "r.id=ANY(ARRAY(SELECT l.resource_id FROM search_evidence e JOIN resource_links l ON l.id=e.link_id WHERE e.task_id=" + arg(f.HybridTask) + " AND e.version<=" + arg(f.Version) + " AND l.status='active' AND l.check_state<>'invalid')) DESC, "
		}
		// Rank a representative of each work before repeat editions or chapters.
		// Allow a known translation to surface before repeated editions.
		// Keep body-only matches behind titles, including repeat editions.
		inTitle := "strpos(lower(r.title),lower(" + q + "))>0"
		if forms := indexForms(f.Query, f.Language); len(forms) > 1 {
			inTitle += " OR EXISTS(SELECT FROM unnest(" + arg(forms[1:min(len(forms), 8)]) + "::text[]) AS alt(word) WHERE word<>'' AND strpos(lower(r.title),lower(word))>0)"
		}
		const verified = `EXISTS (SELECT FROM resource_links ck WHERE ck.resource_id=r.id
          AND ck.status='active' AND ck.check_state='valid') DESC, `
		prefixMatch := "starts_with(lower(r.title),lower(" + q + ")) DESC, "
		priority := titlePriority(q, queryTitle) + languageOrder(queryTitle, f.Language, arg) + verified + prefixMatch + fresh + order
		// If the leading rows already contain enough first editions with a
		// title match, later rows cannot enter this page. Check that the
		// preview really is a prefix by position, independent of CTE scan
		// order. Fall back to the complete window for duplicate-heavy terms.
		need := min(capN, f.Page*f.PerPage)
		if f.group {
			need = capN
		}
		limit := fmt.Sprintf(" LIMIT %d", need)
		// Avoid detoasting descriptions and wide metadata while selecting the
		// newest 4000 matches. Include older exact titles via their own index.
		const cols = "r.id,r.title,r.meta,r.search_tsv,r.content_updated_at"
		sql := `WITH recent AS MATERIALIZED (
 SELECT ` + cols + ` FROM resources r WHERE ` + w + ` ORDER BY r.id DESC LIMIT 4000
), matches AS (
 SELECT * FROM recent
 UNION ALL
 SELECT * FROM (SELECT ` + cols + ` FROM resources r WHERE (SELECT count(*) FROM recent)=4000
 AND lower(left(r.title,256))=lower(left(` + q + `::text,256)) AND lower(r.title)=lower(` + q + `)
 AND ` + w + ` ORDER BY r.id DESC LIMIT 2000) exact WHERE exact.id NOT IN (SELECT id FROM recent)
), ranked AS (
 SELECT r.id, r.title, row_number() OVER (ORDER BY ` + priority + `) AS pos
 FROM matches r
), candidates AS MATERIALIZED (
 SELECT r.id, r.pos, (` + inTitle + `) AS literal,
   translate(lower(left(split_part(r.title,' · ',1),256)), '_/:–—-', '      ') AS work
 FROM ranked r
), head AS (
 SELECT * FROM candidates LIMIT ` + fmt.Sprint(need*3) + `
), representatives AS (
 SELECT DISTINCT ON (work) id, pos, literal FROM head ORDER BY work, pos
), editions AS (
 SELECT id, pos, literal, row_number() OVER (PARTITION BY work ORDER BY pos) AS edition FROM candidates
)
 SELECT (SELECT count(*) FROM recent), CASE
 WHEN (SELECT max(pos)=count(*) FROM head)
  AND (SELECT count(*) FROM representatives WHERE literal)>=` + fmt.Sprint(need) + `
 THEN ARRAY(SELECT id FROM representatives WHERE literal ORDER BY pos` + limit + `)
 ELSE ARRAY(SELECT id FROM editions ORDER BY literal DESC, edition, pos` + limit + `) END`
		if err := tx.QueryRow(ctx, sql, append([]any{pgx.QueryExecModeExec}, args...)...).Scan(&res.Total, &ids); err != nil {
			return nil, err
		}
	} else if plainBrowse && f.Public && f.Page == 1 && f.browseTotal > capN && f.Check == "" && !f.NativeDHT {
		// The first forward window is independent of the exact tail. Reuse
		// the same short-lived count shown on the category chips. Recount
		// filtered, grouped and paged requests inside this snapshot.
		res.Total = f.browseTotal
	} else if !f.homePreview {
		if err := tx.QueryRow(ctx, prefix+countSQL, args...).Scan(&res.Total); err != nil {
			return nil, err
		}
	}
	if res.Total == 0 && f.TaskID == "" && f.Query != "" && !textsearch.ParseFilters(f.Query).Advanced() {
		if alt := textsearch.ToolCorrection(f.Query); alt != "" {
			tx.Rollback(ctx)
			original := f.Query
			f.Query = alt
			corrected, e := s.list(ctx, f)
			if corrected != nil {
				corrected.Filter.Query = original
			}
			return corrected, e
		}
	}
	if f.TaskID == "" && !f.BrowseCategory && res.Total > capN {
		res.Total, res.Capped = capN, true
	}
	res.Pages = (res.Total + f.PerPage - 1) / f.PerPage
	res.Page = min(res.Page, max(1, res.Pages))
	if !ranked && rank != "0" && (f.Sort == "" || f.Sort == "relevance") {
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
		order = titlePriority(q, queryTitle) +
			evidence + languageOrder(langQuery, f.Language, arg) + quality + "(strpos(lower(r.title),lower(" + q + "))=1) DESC, " + order
	}

	window := ` ORDER BY ` + order + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, (res.Page-1)*f.PerPage)
	cardsSQL := `SELECT ` + cardCols + ` FROM resources r JOIN categories c ON c.slug=r.category ` + linkSummary
	// A global date index can scan most of the library before finding even
	// one page in a sparse language. Bound the prefix per category and then
	// merge them in date order before applying a single global offset.
	recentIDs := func(limit int, direction string) string {
		if !f.BrowseCategory || categorySet == "" || f.Query != "" || f.TaskID != "" || f.Sort == "updated" {
			return "SELECT r.id,r.created_at FROM resources r WHERE " + w
		}
		return "SELECT r.* FROM (" + categorySet + ") cat CROSS JOIN LATERAL (" +
			"SELECT r.id,r.created_at FROM resources r WHERE r.category=cat.slug AND " + baseWhere +
			" ORDER BY " + direction + fmt.Sprintf(" LIMIT %d) r", limit)
	}
	// Scan from the nearest end of the date index. The exact count and
	// rows share the repeatable-read snapshot, including a partial last page.
	dateWindow := func(offset, size int) string {
		remaining := res.Total - offset
		direction := order
		if f.BrowseCategory && categorySet != "" && f.Query == "" && f.TaskID == "" && order == "r.created_at DESC, r.id DESC" && remaining < offset {
			direction = "r.created_at ASC, r.id ASC"
			size = min(size, remaining)
			offset = remaining - size
		}
		return recentIDs(offset+size, direction) + " ORDER BY " + direction + fmt.Sprintf(" LIMIT %d OFFSET %d", size, offset)
	}
	var groups []workGroup
	// Keep unbounded category and update streams individually pageable.
	project := f.group && res.Total > 0 && res.Total <= capN && (f.Sort != "language" || f.BrowseCategory) && f.Sort != "updated" && !exactPart(f.Query)
	home := f.group && f.Sort == "language" && !f.BrowseCategory && f.TaskID == "" && f.Query == "" && f.Page == 1
	if home || project {
		if home {
			// Rank the same bounded recent window as language browsing. Page by
			// work before fetching card summaries so a chapter burst cannot
			// consume all 30 places. Expand only when the first batch falls short.
			localized := languageOrder("", f.Language, arg) + order
			q := "SELECT ARRAY(SELECT r.id FROM (" + dateWindow(0, 600) +
				") ids JOIN resources r ON r.id=ids.id ORDER BY " + localized + ")"
			if err := tx.QueryRow(ctx, q, args...).Scan(&ids); err != nil {
				return nil, err
			}
		} else if !ranked {
			if f.Sort == "language" && f.Language != "" && f.ResourceLanguage == "" {
				order = languageOrder("", f.Language, arg) + order
			}
			if err := tx.QueryRow(ctx, prefix+"SELECT ARRAY(SELECT r.id FROM resources r WHERE "+w+" ORDER BY "+order+")", args...).Scan(&ids); err != nil {
				return nil, err
			}
		}
		batch := ids
		if home && len(ids) > 96 {
			batch = ids[:96]
		}
		groups, err = res.project(ctx, tx, batch)
		if err == nil && len(batch) < len(ids) && len(groups) < f.PerPage {
			res.LinkCount = 0
			groups, err = res.project(ctx, tx, ids)
		}
		if err != nil {
			return nil, err
		}
		args = nil
		prefix = ""
		if f.TaskID != "" {
			prefix = taskLinks(arg(f.TaskID), arg(f.Version))
		}
		cardsSQL += "JOIN unnest(" + arg(memberIDs(groups)) + `::bigint[]) WITH ORDINALITY p(id,pos) ON p.id=r.id ORDER BY p.pos`
	} else if ranked {
		offset := (res.Page - 1) * f.PerPage
		if offset >= len(ids) {
			return res, nil
		}
		args = []any{ids[offset:min(offset+f.PerPage, len(ids))]}
		cardsSQL += `JOIN unnest($1::bigint[]) WITH ORDINALITY p(id,pos) ON p.id=r.id ORDER BY p.pos`
	} else if f.Sort == "language" && f.Language != "" && f.ResourceLanguage == "" && f.TaskID == "" && f.Query == "" {
		// Rerank bounded, disjoint windows of recent IDs before pagination.
		// Avoid a language scan of the whole library and keep older items reachable.
		pages := max(1, 600/f.PerPage)
		offset := (res.Page - 1) / pages * pages * f.PerPage
		within := (res.Page - 1) % pages * f.PerPage
		// Apply the expensive script/metadata tie breakers only within the bounded ID window.
		localized := languageOrder("", f.Language, arg) + order
		size := pages * f.PerPage
		candidates := dateWindow(offset, size)
		cardsSQL += "JOIN (SELECT r.id,row_number() over (ORDER BY " + localized + ") pos FROM (" + candidates +
			") ids CROSS JOIN LATERAL (SELECT id,title,meta,created_at FROM resources WHERE id=ids.id OFFSET 0) r ORDER BY " + localized + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, within) +
			") p ON p.id=r.id ORDER BY p.pos"
	} else if res.Capped && rank != "0" && (f.Sort == "" || f.Sort == "relevance") {
		// Bound expensive reranking and mirror aggregation on high-frequency
		// queries. Include exact titles regardless of age. No broad ILIKE scans.
		exact := arg(queryTitle)
		candidates := "(SELECT r.id FROM resources r WHERE " + w + " ORDER BY r.id DESC LIMIT 4000) UNION (SELECT r.id FROM resources r WHERE lower(left(r.title,256))=lower(left(" + exact + "::text,256)) AND lower(r.title)=lower(" + exact + ") AND " + w + " ORDER BY r.id DESC LIMIT 2000)"
		cardsSQL += "JOIN (SELECT r.id FROM resources r JOIN (" + candidates + ") hot ON hot.id=r.id " + window + ") win ON win.id=r.id ORDER BY " + order
	} else if f.BrowseCategory || res.Page > 1 || rank != "0" && f.TaskID == "" {
		// Fetch link summaries for just the current page, even for deep offsets.
		candidates := dateWindow((res.Page-1)*f.PerPage, f.PerPage)
		cardsSQL += `JOIN (` + candidates + `) p ON p.id=r.id ORDER BY ` + order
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
	// Keep a strict boundary even when a join expands a selected row.
	if !home && !project && len(res.Cards) > f.PerPage {
		res.Cards = res.Cards[:f.PerPage]
	}
	for i := range res.Cards {
		res.Cards[i].Round = f.TaskID != ""
		res.Cards[i].TaskID, res.Cards[i].Version = f.TaskID, f.Version
	}
	if err == nil {
		err = rows.Err()
	}
	if err == nil && (f.HybridTask != "" || f.NativeDHT) && len(res.Cards) > 0 {
		err = annotateCards(ctx, tx, res.Cards, f)
	}
	if err == nil && !home && f.group && !f.BrowseCategory && f.Sort == "language" && len(res.Cards) > 0 {
		ids = nil
		for _, c := range res.Cards {
			ids = append(ids, c.ID)
		}
		groups, err = res.project(ctx, tx, ids)
	}
	if err == nil && len(groups) > 0 {
		res.fold(groups)
	}
	return res, err
}

type CategoryCount struct {
	Slug, Name, Parent string
	Count              int // including subcategories
	Own                int // resources classified at this level only
	Children           []CategoryCount
}

// Keep cached navigation counts scoped to the same language as the listing.
// Missing legacy rows are unknown. $1 always carries a validated language.
const facetLanguage = `($1::text='' OR ($1='und' AND NOT EXISTS
 (SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND cardinality(rl.codes)>0))
 OR ($1<>'und' AND r.id IN (SELECT resource_id FROM resource_languages WHERE codes @> ARRAY[$1::text])))`

// categoryCounts returns top-level categories (with their subcategories nested) and counts
// of published resources; a top-level count includes its subcategories.
func (s *Server) categoryCountsDB(ctx context.Context, lang string) ([]CategoryCount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT c.slug,c.name,coalesce(c.parent,''),coalesce(n.total,0)
 FROM categories c LEFT JOIN (SELECT r.category,count(*) total FROM resources r
 WHERE r.status='published' AND `+withoutDeadResources+` AND `+facetLanguage+` GROUP BY r.category) n ON n.category=c.slug
 ORDER BY c.sort,c.slug`, lang)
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
	return s.publicCategoriesFor(ctx, "")
}

func (s *Server) publicCategoriesFor(ctx context.Context, lang string) ([]CategoryCount, error) {
	cats, err := s.categoryCountsFor(ctx, lang)
	if err != nil {
		return nil, err
	}
	return publicTree(cats, s.st(ctx).HideAdult), nil
}

func publicTree(cats []CategoryCount, hide bool) []CategoryCount {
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
	return out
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
func (s *Server) facetGroupsDB(ctx context.Context, section string, slugs []string, lang string) []FacetGroup {
	rows, err := s.Pool.Query(ctx, `SELECT t, count(*) FROM (SELECT unnest(tags) t FROM resources r
		WHERE status='published' AND `+facetLanguage+` AND category IN (SELECT slug FROM categories WHERE slug = ANY($2) OR parent = ANY($2))) x
		GROUP BY t ORDER BY 2 DESC, t LIMIT 400`, lang, slugs)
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

func taskLinks(task, version string) string {
	return `WITH resource_links AS MATERIALIZED (SELECT l.*,e.seen,e.variant,e.host,e.trust FROM public.resource_links l JOIN
 (SELECT link_id,min(observed_at) seen,min(variant) variant,(array_agg(CASE WHEN confidence>0 THEN origin_host ELSE '' END ORDER BY variant,confidence DESC,origin_host))[1] host,max(confidence) trust FROM search_evidence WHERE task_id=` + task + ` AND version<=` + version + ` GROUP BY link_id) e ON e.link_id=l.id WHERE l.status='active') `
}
