package web

import (
	"context"
	"net/url"
	"sort"
	"time"

	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/codecat"
)

// A category directory shows a whole taxonomy on one page: nodes (an area or a subcategory),
// each with groups (a second level, or a facet dimension) and their items.
type DirItem struct {
	Name, Href string
	Count      int
}

type DirGroup struct {
	DirItem
	Items []DirItem
}

type DirNode struct {
	DirItem
	Icon   string
	Groups []DirGroup
}

// Directory is what the template renders: the nodes and how many entries they hold in all.
type Directory struct {
	Nodes   []DirNode
	Entries int
}

// codeDirectory is the full three-level code taxonomy with repository counts.
func (s *Server) codeDirectory(ctx context.Context, lang string) Directory {
	counts := s.codeCounts(ctx)
	var d Directory
	for _, a := range codecat.Children("") {
		if counts[a.Slug] == 0 {
			continue
		}
		n := DirNode{DirItem: DirItem{Name: catName(a, lang), Href: "/code?cat=" + url.QueryEscape(a.Slug), Count: counts[a.Slug]}}
		d.Entries++
		for _, g := range codecat.Children(a.Slug) {
			if counts[g.Slug] == 0 {
				continue
			}
			grp := DirGroup{DirItem: DirItem{Name: catName(g, lang), Href: "/code?cat=" + url.QueryEscape(g.Slug), Count: counts[g.Slug]}}
			d.Entries++
			for _, l := range codecat.Children(g.Slug) {
				if counts[l.Slug] > 0 {
					grp.Items = append(grp.Items, DirItem{Name: catName(l, lang), Href: "/code?cat=" + url.QueryEscape(l.Slug), Count: counts[l.Slug]})
					d.Entries++
				}
			}
			n.Groups = append(n.Groups, grp)
		}
		d.Nodes = append(d.Nodes, n)
	}
	return d
}

// codeLevel lists the taxonomy nodes under each parent with counts (empty ones left out).
func (s *Server) codeLevel(ctx context.Context, lang string, parents ...string) []CodeCat {
	counts := s.codeCounts(ctx)
	var out []CodeCat
	for _, p := range parents {
		for _, c := range codecat.Children(p) {
			if counts[c.Slug] > 0 {
				out = append(out, CodeCat{Slug: c.Slug, Name: catName(c, lang), Count: counts[c.Slug]})
			}
		}
	}
	return out
}

func slugsOf(cs []codecat.Category) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Slug
	}
	return out
}

// sectionDirectory shows each subcategory of a section with its own facet values (题材, 地区,
// 版本 …): 影视 › 电影 › 动作. Years are left to the filter rows.
func (s *Server) sectionDirectory(ctx context.Context, section string, children []CategoryCount) Directory {
	var slugs []string
	for _, c := range children {
		slugs = append(slugs, c.Slug)
	}
	type key struct{ cat, tag string }
	counts := cached(s, "secdir:"+section, 5*time.Minute, func(ctx context.Context) (map[key]int, error) {
		out := map[key]int{}
		rows, err := s.Pool.Query(ctx, `SELECT category, t, count(*) FROM (SELECT category, unnest(tags) t FROM resources
			WHERE status='published' AND category = ANY($1)) x GROUP BY 1, 2 HAVING count(*) >= 2`, slugs)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var k key
			var n int
			if rows.Scan(&k.cat, &k.tag, &n) == nil {
				out[k] = n
			}
		}
		return out, nil
	})
	byCat := map[string]map[string][]DirItem{}
	for k, n := range counts {
		dim := classify.DimensionOf(section, k.tag)
		if dim == "" || dim == "year" {
			continue
		}
		if byCat[k.cat] == nil {
			byCat[k.cat] = map[string][]DirItem{}
		}
		byCat[k.cat][dim] = append(byCat[k.cat][dim], DirItem{Name: k.tag, Href: "/c/" + url.PathEscape(k.cat) + "?" + url.Values{dim: {k.tag}}.Encode(), Count: n})
	}
	var d Directory
	for _, c := range children {
		if c.Count == 0 {
			continue
		}
		n := DirNode{DirItem: DirItem{Name: c.Name, Href: "/c/" + url.PathEscape(c.Slug), Count: c.Count}, Icon: catIcon(c.Slug)}
		d.Entries++
		for _, dim := range classify.Sections[section] {
			items := byCat[c.Slug][dim.Key]
			if len(items) == 0 {
				continue
			}
			sort.Slice(items, func(i, j int) bool { return items[i].Count > items[j].Count })
			if len(items) > 14 {
				items = items[:14]
			}
			d.Entries += len(items)
			n.Groups = append(n.Groups, DirGroup{DirItem: DirItem{Name: dim.Label}, Items: items})
		}
		d.Nodes = append(d.Nodes, n)
	}
	return d
}
