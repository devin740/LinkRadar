package web

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
)

type Card = search.Card
type Filter = search.Filter
type Listing = search.Listing

const cardCols = search.CardCols

var scanCards = search.ScanCards
var cardSummary = search.CardSummary
var linkQuery = search.LinkQuery
var publicVisibility = search.PublicVisibility

func localOnly(q string) bool {
	if _, ok := linkQuery(q); ok {
		return true
	}
	l := strings.ToLower(strings.TrimSpace(q))
	return strings.Contains(l, "://") || strings.Contains(l, "magnet:") || textsearch.ParseFilters(q).Advanced()
}

const linkSummary = search.LinkSummary
const withoutDeadResources = search.WithoutDeadResources

func (s *Server) list(ctx context.Context, f Filter) (*Listing, error) {
	return search.List(ctx, s.Pool, f.Public && s.st(ctx).HideAdult, f)
}

type CategoryCount = search.CategoryCount

// Keep cached navigation counts scoped to the same language as the listing.
// Missing legacy rows are unknown. $1 always carries a validated language.
const facetLanguage = `($1::text='' OR ($1='und' AND NOT EXISTS
 (SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND cardinality(rl.codes)>0))
 OR ($1<>'und' AND r.id IN (SELECT resource_id FROM resource_languages WHERE codes @> ARRAY[$1::text])))`

// categoryCounts returns top-level categories (with their subcategories nested) and counts
// of published resources; a top-level count includes its subcategories.
func (s *Server) categoryCountsDB(ctx context.Context, lang, visibility string) ([]CategoryCount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT c.slug,c.name,coalesce(c.parent,''),coalesce(n.total,0)
 FROM categories c LEFT JOIN (SELECT r.category,count(*) total FROM resources r
 WHERE r.status='published' AND `+visibility+` AND `+withoutDeadResources+` AND `+facetLanguage+` GROUP BY r.category) n ON n.category=c.slug
 ORDER BY c.sort,c.slug`, pgx.QueryExecModeExec, lang)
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
	hide := s.st(ctx).HideAdult
	return publicTree(s.loadPublicCounts(lang, true, hide), hide), nil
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
var publicMembers = search.PublicMembers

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

// sectionFor is the vocabulary section of a category page (including the virtual Files page).
func sectionFor(slug string) string {
	if slug == "adult" {
		return "video"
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
		WHERE status='published' AND `+publicVisibility(s.st(ctx).HideAdult)+` AND `+withoutDeadResources+` AND `+facetLanguage+` AND category IN (SELECT slug FROM categories WHERE slug = ANY($2) OR parent = ANY($2))) x
		GROUP BY t ORDER BY 2 DESC, t LIMIT 400`, pgx.QueryExecModeExec, lang, slugs)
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
