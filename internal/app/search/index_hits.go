package search

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// Indexed hits never enter a live task's evidence, facets, version or counts.
// The page renders them once outside the replacement region. Polling does not
// run the catalog queries again.
type IndexHit struct {
	Title string `json:"title"`
	Label string `json:"label"`
	Page  string `json:"page"`
}

const indexPageSize = 24

type IndexHits struct {
	RefPage    int        `json:"ref_page,omitempty"`
	MoreRefs   bool       `json:"more_references,omitempty"`
	Resources  []IndexHit `json:"resources,omitempty"`
	References []IndexHit `json:"references,omitempty"`
}

// A long mixed identifier is indexed only by its digit/letter components.
// Use selective GIN terms already present on disk and require the literal
// identifier in the surviving titles. Never send these identifiers online.
func LongIdentifierQuery(q string) string {
	if len(q) <= 64 || len(q) > 180 || textsearch.SensitiveKeyword(q) {
		return ""
	}
	for _, r := range q {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	terms := textsearch.DocTokens(q)
	if len(terms) < 2 {
		return ""
	}
	for _, part := range terms {
		if len(part) >= 8 {
			return (textsearch.Query{Terms: terms}).TSQuery()
		}
	}
	return ""
}

func indexForms(q, lang string) []string {
	p := netsearch.NewPlan(q, lang, "", "", "")
	var forms []string
	for _, v := range p.Variants {
		forms = append(forms, v.Text)
	}
	if len(p.Phrases) == 0 {
		forms = append(forms, textsearch.LocalForms(p.Keywords)...)
	}
	return forms
}
func indexQuery(q, lang string) string {
	forms := indexForms(q, lang)
	var queries []string
	seen := map[string]bool{}
	for _, v := range forms {
		ts := textsearch.ParseQuery(v)
		if ts.Empty() {
			continue
		}
		expr := ts.TSQuery()
		if seen[expr] {
			continue
		}
		seen[expr] = true
		queries = append(queries, "("+expr+")")
		if len(queries) == 8 {
			break
		}
	}
	return strings.Join(queries, " | ")
}

func Indexed(ctx context.Context, pool *pgxpool.Pool, f Filter, before time.Time, refPage int, hideAdult, autoPublish, resources bool) *IndexHits {
	if !canExpand(f) {
		return nil
	}
	query := indexQuery(f.Query, f.Language)
	if query == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out := &IndexHits{}
	// Use the existing resource GIN index and only expand surviving matches.
	// Check title tokens separately to avoid a hit based only on page boilerplate.
	if resources {
		rows, err := pool.Query(ctx, `WITH matched AS MATERIALIZED (
			SELECT r.id,r.title,r.first_seen_at FROM resources r
			WHERE r.status='published' AND r.search_tsv @@ $1::tsquery
			AND r.first_seen_at < $2 AND (NOT $3 OR r.category<>'adult')
			AND NOT EXISTS (SELECT FROM resource_content_flags f WHERE f.resource_id=r.id AND ($3 OR f.rating='spam'))
			ORDER BY (lower(r.title)=lower($4)) DESC,(strpos(lower(r.title),lower($4))>0) DESC,
			r.first_seen_at DESC,r.id DESC LIMIT 160
		) SELECT r.id,r.title,l.provider FROM matched r JOIN LATERAL (
			SELECT provider FROM resource_links l WHERE l.resource_id=r.id AND l.status='active' AND l.check_state<>'invalid'
			ORDER BY (l.check_state='valid') DESC, (provider='magnet') DESC,l.id LIMIT 1
		) l ON true ORDER BY (lower(r.title)=lower($4)) DESC,(strpos(lower(r.title),lower($4))>0) DESC,r.first_seen_at DESC,r.id DESC`, query, before, hideAdult, f.Query)
		if err == nil {
			plan := netsearch.NewPlan(f.Query, f.Language, "", "", "")
			seen := map[string]bool{}
			for rows.Next() {
				var id int64
				var h IndexHit
				if err = rows.Scan(&id, &h.Title, &h.Label); err != nil {
					break
				}
				key := textsearch.Normalize(h.Title)
				if seen[key] || !plan.MatchesTitle(h.Title) || classify.TitleRating(h.Title).Hidden(hideAdult) {
					continue
				}
				seen[key] = true
				h.Page = "/r/" + strconv.FormatInt(id, 10)
				out.Resources = append(out.Resources, h)
				if len(out.Resources) == indexPageSize {
					break
				}
			}
			rows.Close()
			if err == nil {
				err = rows.Err()
			}
		}
		if err != nil {
			slog.WarnContext(ctx, "resource index unavailable")
		}
	}
	if autoPublish && ctx.Err() == nil {
		// Deduplicate the same DOI across publishers before taking a page.
		// One spare row signals continuation without a second count query.
		rows, err := pool.Query(ctx, `WITH scored AS (
            SELECT d.title,d.page,d.byline,s.name,d.source_id,
                (lower(d.title)=lower($3)) AS exact,
                (strpos(lower(d.title),lower($3))>0) AS contains_query,
                (split_part(d.lang,'-',1)=$4) AS preferred,
                ts_rank(d.search_tsv,$1::tsquery) AS relevance
            FROM metadata_documents d JOIN sources s ON s.id=d.source_id
            WHERE s.enabled AND s.kind='metadata' AND NOT ($2 AND d.adult)
            AND d.search_tsv @@ $1::tsquery
        ), unique_pages AS (
            SELECT DISTINCT ON (page) * FROM scored
            ORDER BY page,exact DESC,contains_query DESC,preferred DESC,relevance DESC,title,source_id
        ) SELECT title,page,name,byline FROM unique_pages
          ORDER BY exact DESC,contains_query DESC,preferred DESC,relevance DESC,title,page
          LIMIT $5 OFFSET $6`, query, hideAdult, f.Query, f.Language, indexPageSize+1, (refPage-1)*indexPageSize)
		if err == nil {
			for rows.Next() {
				var h IndexHit
				var by string
				if err = rows.Scan(&h.Title, &h.Page, &h.Label, &by); err != nil {
					break
				}
				if !strings.HasPrefix(h.Page, "https://") || classify.TitleRating(h.Title).Hidden(hideAdult) {
					continue
				}
				if len(out.References) == indexPageSize {
					out.MoreRefs = true
					break
				}
				out.RefPage = refPage
				if by != "" && by != h.Label {
					h.Label += " · " + by
				}
				out.References = append(out.References, h)
			}
			rows.Close()
			if err == nil {
				err = rows.Err()
			}
		}
		if err != nil {
			slog.WarnContext(ctx, "metadata index unavailable")
		}
	}
	if len(out.Resources)+len(out.References) == 0 {
		return nil
	}
	return out
}

func canExpand(f Filter) bool {
	return !(f.Page > 1 || f.Category != "" || f.ResourceLanguage != "" || f.Provider != "" || f.Check != "" || f.Days != 0 || f.Tag != "" || f.Format != "" || f.Year != "" || f.Region != "" || f.Genre != "" || f.Level != "" || !SafeKeyword(f.Query) || textsearch.ParseFilters(f.Query).Advanced())
}

// LocalMatches is a preview outside the resource list. Never merge these
// rows into downloads, online evidence, or the resource pagination count.
type LocalMatches struct {
	Sites []IndexHit `json:"sites,omitempty"`
	Code  []IndexHit `json:"code,omitempty"`
}

func LocalCatalog(ctx context.Context, pool *pgxpool.Pool, f Filter, hideAdult bool) *LocalMatches {
	if !canExpand(f) || f.NativeDHT || f.TaskID != "" || f.OriginSource != "" || f.Engine != "" {
		return nil
	}
	query := indexQuery(f.Query, f.Language)
	if query == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	rows, err := pool.Query(ctx, `
 -- Limit on the indexed sort key before reranking. Common language names
 -- can match hundreds of thousands of descriptions on a small server.
 WITH candidates AS MATERIALIZED (
 SELECT full_name, language, stars FROM repos
 WHERE NOT is_fork AND NOT archived AND search_tsv @@ $1::tsquery
 ORDER BY stars DESC LIMIT 80)
 (SELECT 'site', coalesce(nullif(title,''),host),host,'/sites/'||id
 FROM sites WHERE status='ok' AND NOT ($2 AND category='adult')
 AND search_tsv @@ $1::tsquery
 ORDER BY (host=lower($3)) DESC, ts_rank(search_tsv,$1::tsquery) DESC,inbound DESC,id LIMIT 2)
 UNION ALL
 (SELECT 'code',full_name,language,'/code/'||full_name
 FROM candidates WHERE full_name ~ '^[a-zA-Z0-9_-]+/[a-zA-Z0-9_][a-zA-Z0-9_.-]*$'
 ORDER BY (lower(full_name)=lower($3)) DESC, (lower(split_part(full_name,'/',2))=lower($3)) DESC,
 (strpos(lower(full_name),lower($3))>0) DESC,stars DESC,full_name LIMIT 2)`, query, hideAdult, f.Query)
	if err != nil {
		slog.WarnContext(ctx, "local catalog preview unavailable")
		return nil
	}
	defer rows.Close()
	var result LocalMatches
	for rows.Next() {
		var kind string
		var hit IndexHit
		if rows.Scan(&kind, &hit.Title, &hit.Label, &hit.Page) != nil {
			return nil
		}
		if kind == "site" {
			result.Sites = append(result.Sites, hit)
		} else {
			result.Code = append(result.Code, hit)
		}
	}
	if rows.Err() != nil || len(result.Sites)+len(result.Code) == 0 {
		return nil
	}
	return &result
}
