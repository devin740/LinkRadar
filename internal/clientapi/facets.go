package clientapi

import (
	"context"
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/classify"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/codecat"
	"github.com/jackc/pgx/v5"
)

const fileCategories = "material,dataset,os-image,source-archive,binary-archive,other,uncategorized"

func expandSection(cat string) string {
	if cat == "files" {
		return fileCategories
	}
	return cat
}

func (a *API) resourceFacets(ctx context.Context, f search.Filter, hide bool) (out wire.Page, err error) {
	rows, err := search.FacetRows(ctx, a.Pool, hide, f)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	section := classify.SectionOf(f.Category, func(slug string) string { return classify.BuiltinParents[slug] })
	if section == fileCategories {
		section = "material"
	}
	if section == "adult" {
		section = "video"
	}
	labels := map[string]string{}
	for _, d := range classify.Sections[section] {
		labels[d.Key] = d.Label
	}
	for rows.Next() {
		var v wire.Facet
		if err = rows.Scan(&v.Kind, &v.Value, &v.Label, &v.Parent, &v.Count); err != nil {
			return
		}
		if v.Kind == "origin" && f.TaskID != "" {
			continue
		}
		if v.Kind == "category" && v.Value == "adult" {
			v.Parent = "video"
		}
		if v.Kind == "tag" {
			if dim := classify.DimensionOf(section, v.Value); dim != "" {
				v.Kind = dim
				v.Parent = labels[dim]
			}
		}
		out.Options = append(out.Options, v)
	}
	return out, rows.Err()
}

func (a *API) facets(ctx context.Context, section string, hide bool, cat string) (out wire.Page, err error) {
	var sql string
	args := []any{hide, cat}
	switch section {
	case "sites":
		sql = `WITH visible AS (SELECT category,tags FROM sites WHERE status='ok' AND NOT ($1 AND category='adult'))
 SELECT 'category',c.slug,c.name,coalesce(c.parent,''),count(*) FROM visible s JOIN site_categories leaf ON leaf.slug=s.category JOIN site_categories c ON c.slug IN (leaf.slug,leaf.parent) GROUP BY c.slug
 UNION ALL (SELECT 'tag',tag,tag,'',count(*) FROM visible v JOIN site_categories c ON c.slug=v.category CROSS JOIN LATERAL unnest(v.tags) tag WHERE $2='' OR c.slug=$2 OR c.parent=$2 GROUP BY tag ORDER BY 5 DESC,2 LIMIT 100) ORDER BY 5 DESC,2`
	case "code":
		args = []any{cat}
		sql = `WITH scoped AS MATERIALIZED (SELECT language,topics FROM repos WHERE NOT is_fork AND ($1='' OR cat_path @> ARRAY[$1]::text[]))
 SELECT 'category',cat,cat,'',count(*) FROM repos CROSS JOIN LATERAL unnest(cat_path) cat WHERE NOT is_fork GROUP BY cat
 UNION ALL SELECT 'tag',language,language,'',count(*) FROM scoped WHERE language<>'' GROUP BY language
 UNION ALL (SELECT 'topic',topic,topic,'',count(*) FROM scoped CROSS JOIN LATERAL unnest(topics) topic GROUP BY topic ORDER BY 5 DESC,2 LIMIT 36)
 ORDER BY 5 DESC,2`
		for _, p := range codecat.Platforms {
			out.Options = append(out.Options, wire.Facet{Kind: "platform", Label: p.Key, Value: p.Key})
		}
	default:
		return out, pgx.ErrNoRows
	}
	rows, e := a.Pool.Query(ctx, sql, args...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var f wire.Facet
		if e = rows.Scan(&f.Kind, &f.Value, &f.Label, &f.Parent, &f.Count); e != nil {
			return out, e
		}
		if section == "code" && f.Kind == "category" {
			if c, ok := codecat.Get(f.Value); ok {
				f.Label = c.ZH
				f.Parent = c.Parent
			}
		}
		if f.Value != "" {
			out.Options = append(out.Options, f)
		}
	}
	return out, rows.Err()
}
