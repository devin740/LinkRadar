package search

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Card struct {
	contentRating                           classify.Rating
	LanguageInfo                            ingest.LanguageInfo `json:"-"`
	Created                                 time.Time           `json:"-"`
	Members                                 []Card              `json:"-"`
	Chapters                                int                 `json:"-"`
	Origin                                  string              `json:"-"`
	Observed                                *time.Time          `json:"-"`
	NativeVerified                          bool                `json:"-"`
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

func CheckLabel(s string) string {
	return map[string]string{"unchecked": "未检查", "valid": "有效", "invalid": "已失效", "needs_code": "需要提取码", "needs_login": "需要登录",
		"restricted": "访问受限", "unknown": "暂时未知", "unsupported": "不支持检查"}[s]
}

// A result observed by an online source may not have been probed at all.
// Show the best surviving mirror, without claiming that a magnet was tested.
func (c Card) Availability() string {
	return CheckLabel(c.AvailabilityState())
}

// AvailabilityState is the machine-readable mirror decision shared with native cards.
func (c Card) AvailabilityState() string {
	if c.Valid > 0 {
		return "valid"
	}
	if c.Active > 0 && c.Invalid == c.Active {
		return "invalid"
	}
	for _, state := range []string{"needs_code", "needs_login", "restricted", "unknown", "unchecked"} {
		if state == "unchecked" && !c.Round && c.Origin == "" {
			continue
		}
		if slices.Contains(c.States, state) {
			return state
		}
	}
	return ""
}

var reSummaryNoise = regexp.MustCompile(`[◎●★☆■□◆◇▲△▼▽○【】\[\]「」『』]+|(?i)https?://\S+|(提取码|访问码|密码)\s*[:：]?\s*\w{4,8}`)

// Older dataset summaries start with the source hostname, sometimes followed by a license.
var reSummaryHost = regexp.MustCompile(`(?i)^(?:[a-z0-9-]+\.)+[a-z]{2,}(?:\s+|$)`)

var reSummaryAd = regexp.MustCompile(`(?i)(进群|加群|加\s*vx|加微信|vx[:：]|微信号|公众号|关注我们|扫码|qq群)`)

var reSpacedLabel = regexp.MustCompile(`(?:^|\s)(译|片|年|产|类|语|字|国|地|导|编|主|简|集|片|上)\s+(名|代|地|别|言|幕|家|区|演|剧|介|数|长|映)(?:\s|$)`)

// CardSummary is a one-paragraph description for cards: noise removed, at most ~120 runes,
// empty when it would only repeat the title.
func CardSummary(desc, title string) string {
	if strings.Count(strings.ToLower(desc), "file:") >= 2 || reSummaryAd.MatchString(desc) {
		return "" // a file listing or an advert, not a description
	}
	d := reSummaryNoise.ReplaceAllString(desc, " ")
	d = reSummaryHost.ReplaceAllString(strings.Join(strings.Fields(d), " "), "")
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
	HomePreview, Group bool
	BrowseTotal        int

	WithFacets                       bool
	Topic, Engine, Kind, Lane, RunID string
	SectionsOnly                     bool
	HybridTask                       string
	Before                           time.Time
	NativeDHT                        bool
	ResourceLanguage                 string
	Language                         string // UI language for public relevance and discovery ordering
	BrowseCategory                   bool   // category pages can browse all matching resources

	Query          string
	Category       string
	Tag            string
	Level          string
	Genre          string // facet tags (题材 / 地区 / 年份)
	Region         string
	Year           string
	Format         string // facet tag of the 版本/格式/特性 row
	Provider       string
	Check          string
	Days           int
	Sort           string // new | updated | relevance
	Page           int
	PerPage        int
	Statuses       []string // default published
	TaskID         string
	Version        int64
	Public         bool     // visitor-facing listing: honours the "hide adult content" setting
	OriginSource   string   // resources created from this source (e.g. "web:<host>")
	PublisherHosts []string `json:"-"` // site detail, including publishers reached through shared readers
}

type CategoryCount struct {
	Slug, Name, Parent string
	Count              int // including subcategories
	Own                int // resources classified at this level only
	Children           []CategoryCount
}

type Listing struct {
	Groups, LinkCount int `json:"-"`
	Categories        []CategoryCount
	Providers         []string
	Cards             []Card
	Total             int
	Capped            bool
	FacetsCapped      bool
	Page              int
	Pages             int
	Filter            Filter
	Empty             bool // query had no searchable terms
}

const CardCols = `r.id, r.title, r.category, c.name, r.tags, coalesce((r.meta->>'size')::bigint,0), r.first_seen_at, r.content_updated_at,
	r.source_published_at, r.is_test_data, r.status,
	lc.providers, lc.valid, lc.invalid, lc.states, lc.active, lc.checked_at, left(r.description, 400),coalesce(r.meta->>'page_language',''),coalesce(r.meta->>'title_language',''),false AS alias_match,'' AS source_host, '' AS card_origin, coalesce(nullif((SELECT codes FROM resource_languages WHERE resource_id=r.id),'{}'),
 CASE WHEN r.meta->'languages' @> '[{"source":"opds_language","aspect":"catalog","language":"mul"}]'
 OR r.meta->'languages' @> '[{"source":"publisher_filename","aspect":"resource","language":"mul"}]' THEN ARRAY['mul'] END),r.meta->'languages',r.created_at,
 coalesce(r.meta->>'upstream_type',''),coalesce(nullif(r.meta->'file_profile'->>'representative',''),r.meta->'files'->0->>'path','')`

const LinkSummary = ` CROSS JOIN LATERAL (
 SELECT coalesce(array_agg(DISTINCT provider ORDER BY provider),'{}') providers,
 count(*) FILTER (WHERE check_state='valid') valid, count(*) FILTER (WHERE check_state='invalid') invalid,
 array_agg(DISTINCT check_state) states, count(*) active, coalesce(max(checked_at) FILTER (WHERE check_state='valid'),max(checked_at)) checked_at
 FROM resource_links WHERE resource_id=r.id AND status='active') lc `

func ScanCards(rows interface {
	Next() bool
	Scan(...any) error
	Close()
}) ([]Card, error) {
	defer rows.Close()
	var out []Card
	for rows.Next() {
		var c Card
		var m ingest.Meta
		var filename string
		if err := rows.Scan(&c.ID, &c.Title, &c.Category, &c.CategoryName, &c.Tags, &c.Size, &c.FirstSeen, &c.Updated, &c.SourcePublished, &c.IsTest, &c.Status,
			&c.Providers, &c.Valid, &c.Invalid, &c.States, &c.Active, &c.CheckedAt, &c.Summary, &c.PageLanguage, &c.TitleLanguage, &c.CrossLanguage, &c.SourceHost, &c.Origin, &c.Languages, &m.Languages, &c.Created, &m.UpstreamType, &filename); err != nil {
			return nil, err
		}

		m.TitleLanguage, m.PageLanguage = c.TitleLanguage, c.PageLanguage
		c.LanguageInfo = m.LanguageInfo(c.Title, c.Summary, c.Languages)
		c.contentRating = cardRating(c.Title, m.UpstreamType, filename)
		c.Summary = CardSummary(c.Summary, c.Title)
		out = append(out, c)
	}
	return out, nil
}

// Exact link lookups use the unique provider/identity index. They are
// deliberately local: share passwords and magnet trackers are not keywords.
func LinkQuery(q string) (linkid.Link, bool) {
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

// Keep untested resources and resources with any surviving mirror. The
// small invalid set is hashed once instead of probing the entire catalog.
const WithoutDeadResources = `r.id NOT IN (
 SELECT DISTINCT bad.resource_id FROM resource_links bad
 WHERE bad.status='active' AND bad.check_state='invalid'
 AND NOT EXISTS (SELECT FROM resource_links mirror WHERE mirror.resource_id=bad.resource_id
 AND mirror.status='active' AND mirror.check_state<>'invalid'))`

// Keep untested resources and resources with any surviving mirror. The
// small invalid set is hashed once instead of probing the entire catalog.
const withoutDeadResources = `r.id NOT IN (
 SELECT DISTINCT bad.resource_id FROM resource_links bad
 WHERE bad.status='active' AND bad.check_state='invalid'
 AND NOT EXISTS (SELECT FROM resource_links mirror WHERE mirror.resource_id=bad.resource_id
 AND mirror.status='active' AND mirror.check_state<>'invalid'))`

func taskLinks(task, version, engine string) string {
	return `WITH resource_links AS MATERIALIZED (SELECT l.*,e.seen,e.variant,e.host,e.trust FROM public.resource_links l JOIN
 (SELECT link_id,min(observed_at) seen,min(variant) variant,(array_agg(CASE WHEN confidence>0 THEN origin_host ELSE '' END ORDER BY variant,confidence DESC,origin_host))[1] host,max(confidence) trust FROM search_evidence WHERE task_id=` + task + ` AND version<=` + version + engine + ` GROUP BY link_id) e ON e.link_id=l.id WHERE l.status='active') `
}

func selection(f Filter, hideAdult bool) (prefix, w, baseWhere, categorySet, rank, queryTitle string, args []any, empty bool) {
	var where []string

	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if len(f.Statuses) == 0 {
		where = append(where, "r.status='published'")
		if f.Check == "" && f.TaskID == "" && f.HybridTask == "" {
			where = append(where, WithoutDeadResources)
		}
	} else {
		where = append(where, "r.status = ANY("+arg(f.Statuses)+")")
	}
	rank = "0"
	queryTitle = strings.TrimSpace(f.Query)

	if l, ok := LinkQuery(f.Query); ok {
		where = append(where, "r.id IN (SELECT resource_id FROM resource_links WHERE status='active' AND provider="+arg(l.Provider)+" AND identity="+arg(l.Identity)+")")
	} else if strings.TrimSpace(f.Query) != "" {
		filters := textsearch.ParseFilters(f.Query)
		queryTitle = filters.Keywords
		q := textsearch.ParseQuery(queryTitle)
		if q.Empty() {
			empty = true
			return
		}
		p := "TASK_RANK"
		if f.TaskID == "" {
			expr := LongIdentifierQuery(queryTitle)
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

	if f.Category != "" {
		// a top-level category includes its subcategories; a section lists several
		cats := strings.Split(f.Category, ",")
		if f.Public {
			cats = PublicMembers(cats, hideAdult)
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
	if len(f.PublisherHosts) > 0 {
		var hosts, origins []string
		for _, host := range f.PublisherHosts {
			host = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
			if host != "" && !slices.Contains(hosts, host) {
				hosts = append(hosts, host)
				origins = append(origins, "web:"+host)
			}
		}
		// Reuse occurrence_site_link, including resources first discovered
		// elsewhere. A search-engine observation is not a site publication.
		// Apply check and provider to the actual referring mirror too.
		match := "l.status='active'"
		if f.Check != "" {
			match += " AND l.check_state=" + arg(f.Check)
		} else if len(f.Statuses) == 0 {
			match += " AND l.check_state<>'invalid'"
		}
		if f.Provider != "" {
			match += " AND l.provider=" + arg(f.Provider)
		}
		where = append(where, `r.id IN (
 SELECT l.resource_id FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id
 WHERE (o.source_id='webcrawl' OR o.source_id LIKE 'web:%')
 AND regexp_replace(lower(split_part(o.page_url,'/',3)), '^www[.]', '')=ANY(`+arg(hosts)+`::text[])
 AND `+match+`
 UNION ALL
 SELECT x.id FROM resources x WHERE x.origin_source=ANY(`+arg(origins)+`::text[]) AND x.origin_key<>'')`)
	}
	if f.Public {
		where = append(where, PublicVisibility(hideAdult || f.HomePreview))
	}
	for _, t := range []string{f.Tag, f.Level, f.Genre, f.Region, f.Year, f.Format} {
		if t != "" {
			where = append(where, "r.tags @> ARRAY["+arg(t)+"]::text[]")
		}
	}
	// A resource may have several mirrors. Both filters must match one link.
	prefix = ""
	if f.TaskID != "" {
		// Shadow the link relation for every predicate and card subquery in this statement.
		engine := ""
		if f.Engine != "" {
			engine = " AND engine=" + arg(f.Engine)
		}
		prefix = taskLinks(arg(f.TaskID), arg(f.Version), engine)
	}
	if f.NativeDHT && f.TaskID == "" {
		prefix = `WITH resource_links AS NOT MATERIALIZED (SELECT l.* FROM public.resource_links l WHERE EXISTS (SELECT FROM link_occurrences o WHERE o.link_id=l.id AND o.source_id='native-dht')) `
	}
	if f.HybridTask != "" || f.NativeDHT || f.TaskID != "" || f.Provider != "" || f.Check != "" {
		link := "EXISTS (SELECT 1 FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'"
		if f.NativeDHT && f.TaskID != "" {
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
	baseWhere = strings.Join(where, " AND ")
	w = baseWhere
	if categorySet != "" {
		w += " AND r.category IN (" + categorySet + ")"
	}
	return
}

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

func List(ctx context.Context, pool *pgxpool.Pool, hideAdult bool, f Filter) (*Listing, error) {
	if f.PerPage <= 0 || f.PerPage > 200 {
		f.PerPage = 24
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.TaskID == "" && !f.BrowseCategory && f.Page > 200 {
		f.Page = 200
	}
	res := &Listing{Filter: f, Page: f.Page}
	prefix, w, baseWhere, categorySet, rank, queryTitle, args, empty := selection(f, hideAdult)
	if empty {
		res.Empty = true
		return res, nil
	}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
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
	plainBrowse := f.BrowseCategory && categorySet != "" && f.TaskID == "" && f.Query == "" &&
		f.OriginSource == "" && len(f.PublisherHosts) == 0 && f.Check == "" && f.Provider == "" && f.Days == 0 && !f.NativeDHT &&
		f.Tag == "" && f.Genre == "" && f.Format == "" && f.Year == "" && f.Level == "" && f.Region == "" && len(f.Statuses) == 0
	if plainBrowse && f.ResourceLanguage == "" {
		// Unfiltered browsing has just the category array. Count the disjoint
		// ranges through the same narrow per-category index as the card query,
		// instead of walking every published row for a small section.
		countSQL = `SELECT coalesce(sum(part.n),0)::bigint FROM (` + categorySet + `) cat
   CROSS JOIN LATERAL (SELECT count(*) n FROM resources r WHERE r.category=cat.slug AND ` + baseWhere + `) part`
	} else if f.TaskID == "" && !f.BrowseCategory {
		countSQL = `SELECT count(*) FROM (SELECT 1 FROM resources r WHERE ` + w + ` LIMIT ` + fmt.Sprint(capN+1) + `) x`
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if f.WithFacets && f.Public && f.TaskID == "" {
		// Keep every active refinement except category when calculating
		// alternative category counts. Retain native/hybrid evidence scopes.
		base := f
		base.Category = ""
		lead, facetWhere, _, _, _, _, facetArgs, _ := selection(base, hideAdult)
		if lead == "" {
			lead = "WITH "
		} else {
			lead += ", "
		}
		// Bound broad queries independently from the 2,000-card cap.
		// A LEFT JOIN keeps resources without a link in the same counts.
		rows, err := tx.Query(ctx, lead+`hits AS MATERIALIZED (
 SELECT r.id,r.category FROM resources r WHERE `+facetWhere+` ORDER BY r.id DESC LIMIT 4001
)
 SELECT coalesce(c.parent,c.slug),coalesce(p.name,c.name),count(distinct h.id),array_remove(array_agg(distinct l.provider),NULL)
 FROM hits h JOIN categories c ON c.slug=h.category LEFT JOIN categories p ON p.slug=c.parent
 LEFT JOIN resource_links l ON l.resource_id=h.id AND l.status='active'
 GROUP BY 1,2 ORDER BY 3 DESC,1`, append([]any{pgx.QueryExecModeExec}, facetArgs...)...)
		if err != nil {
			return nil, err
		}
		res.Categories, res.Providers, err = ScanSearchFacets(rows)
		if err != nil {
			return nil, err
		}
		matched := 0
		for _, c := range res.Categories {
			matched += c.Count
		}
		res.FacetsCapped = matched > 4000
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
		priority := titlePriority(q, queryTitle)
		if f.Category == "paper" {
			priority += paperEvidence
		}
		priority += languageOrder(queryTitle, f.Language, arg) + verified + prefixMatch + fresh + order
		// If the leading rows already contain enough first editions with a
		// title match, later rows cannot enter this page. Check that the
		// preview really is a prefix by position, independent of CTE scan
		// order. Fall back to the complete window for duplicate-heavy terms.
		need := min(capN, f.Page*f.PerPage)
		if f.Group {
			need = capN
		}
		limit := fmt.Sprintf(" LIMIT %d", need)
		// Avoid detoasting descriptions and wide metadata while selecting the
		// newest 4000 matches. Include older exact titles via their own index.
		const cols = "r.id,r.title,r.meta,r.search_tsv,r.content_updated_at"
		// Reuse the scoped link CTE during ranking as well as when loading cards.
		lead := prefix + ", "
		if prefix == "" {
			lead = "WITH "
		}
		sql := lead + `recent AS MATERIALIZED (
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
	} else if plainBrowse && f.Public && f.Page == 1 && f.BrowseTotal > capN && f.Check == "" && !f.NativeDHT {
		res.Total = f.BrowseTotal
	} else if !f.HomePreview {
		if err := tx.QueryRow(ctx, prefix+countSQL, args...).Scan(&res.Total); err != nil {
			return nil, err
		}
	}
	if res.Total == 0 && f.TaskID == "" && f.Query != "" && !textsearch.ParseFilters(f.Query).Advanced() {
		if alt := textsearch.ToolCorrection(f.Query); alt != "" {
			tx.Rollback(ctx)
			original := f.Query
			f.Query = alt
			corrected, e := List(ctx, pool, hideAdult, f)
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
	cardsSQL := `SELECT ` + CardCols + ` FROM resources r JOIN categories c ON c.slug=r.category ` + LinkSummary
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
	project := f.Group && res.Total > 0 && res.Total <= capN && (f.Sort != "language" || f.BrowseCategory) && f.Sort != "updated" && !exactPart(f.Query)
	home := f.HomePreview
	if paperBrowse(f) {
		project = false
		cardsSQL += "JOIN (" + paperWindow(f, res.Page, w, arg) + ") p ON p.id=r.id ORDER BY p.pos"
	} else if softwareBrowse(f) {
		localized := order
		if f.ResourceLanguage == "" {
			localized = languageOrder("", f.Language, arg) + order
		}
		// Reuse the same where clause for the count and the round-robin listing.
		// Fetch link summaries only after reducing to one page.
		sql := softwareRank + w + softwareEditions + "SELECT r.id,row_number() OVER (ORDER BY edition," + localized + ") pos FROM editions JOIN resources r USING(id) ORDER BY pos" + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, (res.Page-1)*f.PerPage)
		cardsSQL += "JOIN (" + sql + ") p ON p.id=r.id ORDER BY p.pos"
	} else if home || project {
		if home {
			ids, err = res.homeIDs(ctx, tx)
			if err != nil {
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
			prefix = groupedTaskLinks(f, arg)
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
			") ids JOIN resources r ON r.id=ids.id ORDER BY " + localized + fmt.Sprintf(" LIMIT %d OFFSET %d", f.PerPage, within) +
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
	if f.ResourceLanguage != "" {
		// Re-plan for the selected language: a common language and a rare
		// one can require opposite join orders.
		args = append([]any{pgx.QueryExecModeExec}, args...)
	}
	rows, err := tx.Query(ctx, prefix+cardsSQL, args...)
	if err != nil {
		return nil, err
	}
	res.Cards, err = ScanCards(rows)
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
	if err == nil && !home && f.Group && !f.BrowseCategory && f.Sort == "language" && len(res.Cards) > 0 {
		ids = nil
		for _, c := range res.Cards {
			ids = append(ids, c.ID)
		}
		groups, err = res.project(ctx, tx, ids)
	}
	if err == nil && len(groups) > 0 {
		res.fold(groups)
	}
	if err == nil && f.Public && !home {
		res.filterLegacy(hideAdult)
	}
	return res, err
}

func FacetRows(ctx context.Context, pool *pgxpool.Pool, hideAdult bool, f Filter) (pgx.Rows, error) {
	cats := PublicMembers(strings.Split(f.Category, ","), hideAdult)
	base := Filter{Public: true, HybridTask: f.HybridTask, Before: f.Before, Language: f.Language, NativeDHT: f.NativeDHT, Query: f.Query, TaskID: f.TaskID, Version: f.Version, Engine: f.Engine, OriginSource: f.OriginSource, PublisherHosts: f.PublisherHosts}
	prefix, w, _, _, _, _, args, empty := selection(base, hideAdult)
	if empty {
		w = "false"
		args = nil
	}
	if f.SectionsOnly {
		return pool.Query(ctx, prefix+`SELECT 'category',r.category,c.name,coalesce(c.parent,''),count(*) FROM resources r JOIN categories c ON c.slug=r.category WHERE `+w+` GROUP BY r.category,c.name,c.parent ORDER BY 5 DESC,2`, args...)
	}
	if prefix == "" {
		prefix = "WITH "
	} else {
		prefix += ", "
	}
	scope := "true"
	if f.Category != "" {
		args = append(args, cats)
		scope = fmt.Sprintf("v.category=ANY($%d) OR v.parent=ANY($%d)", len(args), len(args))
	}
	sql := prefix + `visible AS MATERIALIZED (
   SELECT r.id,r.category,c.name,coalesce(c.parent,'') AS parent,r.tags,r.title,r.origin_source
   FROM resources r JOIN categories c ON c.slug=r.category WHERE ` + w + `
 ), scoped AS MATERIALIZED (SELECT * FROM visible v WHERE ` + scope + `),
 links AS MATERIALIZED (SELECT l.resource_id,l.provider,l.check_state FROM scoped r JOIN resource_links l ON l.resource_id=r.id WHERE l.status='active')
 SELECT 'category',category,name,parent,count(*) FROM visible GROUP BY category,name,parent
 UNION ALL SELECT 'provider',provider,provider,'',count(DISTINCT resource_id) FROM links GROUP BY provider
 UNION ALL SELECT 'check',check_state,check_state,'',count(DISTINCT resource_id) FROM links GROUP BY check_state
 UNION ALL SELECT 'language',lang,lang,'',count(*) FROM scoped s LEFT JOIN resource_languages rl ON rl.resource_id=s.id CROSS JOIN LATERAL unnest(CASE WHEN cardinality(rl.codes)>0 THEN rl.codes ELSE ARRAY['und'] END) AS langs(lang) GROUP BY lang
 UNION ALL (SELECT 'origin',r.origin_source,coalesce(s.name,r.origin_source),'',count(*) FROM scoped r LEFT JOIN sources s ON s.id=r.origin_source WHERE r.origin_source<>'' GROUP BY r.origin_source,s.name ORDER BY 5 DESC,2 LIMIT 100)
 UNION ALL (SELECT 'tag',t,t,'',count(*) FROM scoped CROSS JOIN LATERAL unnest(tags) t WHERE t<>'' GROUP BY t ORDER BY 5 DESC,2 LIMIT 1200)
 ORDER BY 5 DESC,2`
	return pool.Query(ctx, sql, args...)
}

func PublicMembers(slugs []string, hide bool) []string {
	if !hide && slices.Contains(slugs, "video") && !slices.Contains(slugs, "adult") {
		return append(slices.Clone(slugs), "adult")
	}
	return slugs
}

func ScanSearchFacets(rows pgx.Rows) ([]CategoryCount, []string, error) {
	defer rows.Close()
	var cats []CategoryCount
	providers := []string{}
	seen := map[string]bool{}
	for rows.Next() {
		var c CategoryCount
		var ps []string
		if e := rows.Scan(&c.Slug, &c.Name, &c.Count, &ps); e != nil {
			return nil, nil, e
		}
		cats = append(cats, c)
		for _, p := range ps {
			if !seen[p] {
				providers = append(providers, p)
				seen[p] = true
			}
		}
	}
	return cats, providers, rows.Err()
}
