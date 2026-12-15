package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devin740/LinkRadar/internal/codecat"
	"github.com/devin740/LinkRadar/internal/textsearch"
)

// RepoCard is one repository in the 代码 listing.
type RepoCard struct {
	ID          int64
	FullName    string
	Description string
	Language    string
	Topics      []string
	License     string
	Stars       int
	Stars7d     int
	Forks       int
	Archived    bool
	Pushed      *time.Time
	FirstSeen   time.Time
	Category    string
	Path        []codecat.Category
}

// CodeCat is a taxonomy node with the number of repositories under it.
type CodeCat struct {
	Slug, Name string
	Count      int
	Children   []CodeCat
}

// codeCounts counts repositories per taxonomy node (cached).
func (s *Server) codeCounts(ctx context.Context) map[string]int {
	return cached(s, "codecounts", 2*time.Minute, func(ctx context.Context) (map[string]int, error) {
		out := map[string]int{}
		rows, err := s.Pool.Query(ctx, `SELECT p, count(*) FROM repos, unnest(cat_path) p WHERE NOT is_fork GROUP BY p`)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int
			if rows.Scan(&k, &n) == nil {
				out[k] = n
			}
		}
		var total int
		_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM repos WHERE NOT is_fork`).Scan(&total)
		out[""] = total
		return out, nil
	})
}

// codeTree is the taxonomy below parent with counts (two levels).
func (s *Server) codeTree(ctx context.Context, parent string, lang string) []CodeCat {
	counts := s.codeCounts(ctx)
	var out []CodeCat
	for _, c := range codecat.Children(parent) {
		n := CodeCat{Slug: c.Slug, Name: catName(c, lang), Count: counts[c.Slug]}
		for _, k := range codecat.Children(c.Slug) {
			if counts[k.Slug] > 0 {
				n.Children = append(n.Children, CodeCat{Slug: k.Slug, Name: catName(k, lang), Count: counts[k.Slug]})
			}
		}
		out = append(out, n)
	}
	return out
}

func catName(c codecat.Category, lang string) string {
	if strings.HasPrefix(lang, "zh") {
		return c.ZH
	}
	return c.EN
}

func (s *Server) codeLanguages(ctx context.Context, cat string) []Facet {
	return cached(s, "codelang:"+cat, 5*time.Minute, func(ctx context.Context) ([]Facet, error) {
		var out []Facet
		q := `SELECT language, count(*) FROM repos WHERE language <> '' AND NOT is_fork`
		args := []any{}
		if cat != "" {
			q += ` AND cat_path @> ARRAY[$1]::text[]`
			args = append(args, cat)
		}
		rows, err := s.Pool.Query(ctx, q+` GROUP BY language ORDER BY 2 DESC LIMIT 18`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var f Facet
			if rows.Scan(&f.Value, &f.Count) == nil {
				out = append(out, f)
			}
		}
		return out, nil
	})
}

func (s *Server) handleCode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang, _ := langOf(r)
	qv := r.URL.Query()
	cat, language, q, sortBy := qv.Get("cat"), qv.Get("lang"), strings.TrimSpace(qv.Get("q")), qv.Get("sort")
	if _, ok := codecat.Get(cat); !ok {
		cat = ""
	}
	if utf8.RuneCountInString(q) > 60 {
		q = string([]rune(q)[:60])
	}
	page := max(1, atoiDefault(qv.Get("page"), 1))
	const per = 30
	where := []string{"NOT r.is_fork"}
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if cat != "" {
		where = append(where, "r.cat_path @> ARRAY["+arg(cat)+"]::text[]")
	}
	if language != "" {
		where = append(where, "r.language = "+arg(language))
	}
	if q != "" {
		if tq := textsearch.ParseQuery(q); !tq.Empty() {
			where = append(where, "r.search_tsv @@ "+arg(tq.TSQuery())+"::tsquery")
		}
	}
	order := "r.stars DESC"
	switch sortBy {
	case "growth":
		order = "r.stars_7d DESC, r.stars DESC"
	case "new":
		order = "r.gh_created_at DESC NULLS LAST"
	case "pushed":
		order = "r.pushed_at DESC NULLS LAST"
	default:
		sortBy = ""
	}
	w2 := strings.Join(where, " AND ")
	var total int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM repos r WHERE `+w2+` LIMIT 5001) x`, args...).Scan(&total)
	rows, err := s.Pool.Query(ctx, `SELECT r.id, r.full_name, r.description, r.language, r.topics, r.license, r.stars, r.stars_7d, r.forks, r.archived,
		r.pushed_at, r.first_seen_at, r.category FROM repos r WHERE `+w2+` ORDER BY `+order+fmt.Sprintf(" LIMIT %d OFFSET %d", per, (page-1)*per), args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var cards []RepoCard
	for rows.Next() {
		var c RepoCard
		if rows.Scan(&c.ID, &c.FullName, &c.Description, &c.Language, &c.Topics, &c.License, &c.Stars, &c.Stars7d, &c.Forks, &c.Archived,
			&c.Pushed, &c.FirstSeen, &c.Category) == nil {
			c.Path = codecat.Path(c.Category)
			cards = append(cards, c)
		}
	}
	rows.Close()
	var path []CodeCat
	for _, c := range codecat.Path(cat) {
		path = append(path, CodeCat{Slug: c.Slug, Name: catName(c, lang)})
	}
	// the facet shows the children of the selected node (or its siblings at the deepest level)
	facetParent := cat
	if cat != "" && len(codecat.Children(cat)) == 0 {
		if c, ok := codecat.Get(cat); ok {
			facetParent = c.Parent
		}
	}
	// three filter rows: 领域 (areas), 方向 (groups) and 细分 (leaves), narrowed by the selection
	var p0, p1, p2 string
	for i, c := range codecat.Path(cat) {
		switch i {
		case 0:
			p0 = c.Slug
		case 1:
			p1 = c.Slug
		case 2:
			p2 = c.Slug
		}
	}
	l1 := s.codeLevel(ctx, lang, "")
	var l2, l3 []CodeCat
	switch {
	case p0 != "":
		l2 = s.codeLevel(ctx, lang, p0)
	default:
		l2 = s.codeLevel(ctx, lang, slugsOf(codecat.Children(""))...)
	}
	switch {
	case p1 != "":
		l3 = s.codeLevel(ctx, lang, p1)
	case p0 != "":
		l3 = s.codeLevel(ctx, lang, slugsOf(codecat.Children(p0))...)
	}
	shown := total
	if language == "" && q == "" {
		shown = s.codeCounts(ctx)[cat] // exact, from the cached per-category counts
	}
	pages := (min(total, 5000) + per - 1) / per
	s.render(w, r, "code", "代码", map[string]any{
		"Cards": cards, "Total": shown, "More": (language != "" || q != "") && total > 5000, "Page": page, "Pages": pages, "Cat": cat, "Path": path, "Lang": language, "Q": q, "Sort": sortBy,
		"Tree": s.codeTree(ctx, "", lang), "Facet": s.codeTree(ctx, facetParent, lang), "FacetParent": facetParent,
		"Languages": s.codeLanguages(ctx, cat), "All": s.codeCounts(ctx)[""],
		"L1": l1, "L2": l2, "L3": l3, "P0": p0, "P1": p1, "P2": p2,
		"Dir": s.codeDirectory(ctx, lang), "DirOpen": cat == "" && q == "" && page == 1,
	})
}
