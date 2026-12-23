package clientapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/codecat"
	"github.com/devin740/LinkRadar/internal/textsearch"
	"github.com/jackc/pgx/v5"
	"strconv"
	"strings"
)

// Read totals and page rows in a single snapshot.
func (a *API) directory(ctx context.Context, p principal, parts []string, f search.Filter, hide bool) (out wire.Page, e error) {
	var sql string
	var args []any
	var withTags bool
	switch parts[0] {
	case "pending":
		sql = `SELECT r.id::text,r.title,c.name,r.status,'',left(r.description,400),false,r.created_at::text,r.xmin::text,'',0,count(*) OVER() FROM resources r JOIN categories c ON r.category=c.slug WHERE r.status='pending' AND r.status_reason='awaiting_review' AND NOT ($2 AND r.category='adult') ORDER BY r.id DESC`
		args = []any{hide}
	case "sources":
		if len(parts) == 3 && parts[2] == "settings" {
			return a.discovery(ctx, parts[1])
		}
		return a.sources(ctx, f)
	case "jobs":
		if len(parts) != 1 {
			return out, pgx.ErrNoRows
		}
		return a.operations(ctx, f, hide)
	case "sites":
		withTags = true
		order := "s.inbound DESC,s.resource_pages DESC,s.id"
		if f.Sort == "new" {
			order = "s.first_seen_at DESC,s.id DESC"
		} else if f.Sort == "resource" {
			order = "s.resource_links DESC,s.inbound DESC,s.id"
		}
		args = []any{hide, f.Category, f.Tag, f.Check}
		extra := ""
		if query := strings.TrimSpace(f.Provider); query != "" {
			parsed := textsearch.ParseQuery(query)
			if parsed.Empty() {
				out.Page = 1
				return out, nil
			}
			args = append(args, parsed.TSQuery(), "%"+strings.ToLower(query)+"%")
			extra = " AND (s.search_tsv @@ $6::tsquery OR s.host ILIKE $7)"
			if f.Sort == "" {
				order = "ts_rank(s.search_tsv,$6::tsquery) DESC," + order
			}
		} else if f.Sort == "" && f.Language != "" {
			args = append(args, f.Language)
			order = "(split_part(lower(replace(s.lang,'_','-')),'-',1)=$6) DESC," + order
		}
		sql = `SELECT s.id::text,coalesce(nullif(s.title,''),s.host),c.name,s.category,s.url,s.description,false,s.first_seen_at::text,s.resource_links::text,s.host,s.inbound,count(*) OVER(),s.tags,s.resource_pages::text,coalesce(s.lang,'')
 FROM sites s JOIN site_categories c ON c.slug=s.category WHERE s.status='ok' AND NOT ($2 AND s.category='adult')
 AND ($3='' OR s.category=$3 OR c.parent=$3) AND ($4='' OR $4=ANY(s.tags))
 AND ($5<>'resources' OR s.resource_pages>0)` + extra + " ORDER BY " + order
	case "code":
		withTags = true
		arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)+1) }
		term := strings.TrimSpace(f.Provider)
		filters, _ := codecat.DirectoryFilters(f.Category, f.Tag, f.Kind, f.Topic, term, arg)
		order, date := "r.stars DESC,r.id", "r.pushed_at"
		from := "repos r"
		// Compute changes only for visible rows on the non-ranking tabs.
		gain := "(SELECT coalesce(sum(delta),0) FROM repo_star_steps WHERE repo_id=r.id AND prior_day>=current_date-7 AND day<=current_date)"
		switch f.Sort {
		case "growth":
			from += " JOIN (" + codecat.WeeklyStarGains + ") g ON g.repo_id=r.id"
			gain, order = "g.gain", "g.gain DESC,r.stars DESC,r.id"
		case "forks":
			order = "r.forks DESC,r.stars DESC,r.id"
		case "updated", "pushed":
			order = "r.pushed_at DESC NULLS LAST,r.id"
		case "new":
			order, date = "r.gh_created_at DESC NULLS LAST,r.id", "r.gh_created_at"
		case "discovered":
			order, date = "r.first_seen_at DESC,r.id", "r.first_seen_at"
		case "rising":
			filters = append(filters, "r.gh_created_at>=current_date-90", "NOT r.archived")
		default:
			if term != "" {
				order = "(lower(split_part(r.full_name,'/',2))=lower(" + arg(term) + ")) DESC," + order
			}
		}
		source := " FROM " + from + " WHERE " + strings.Join(filters, " AND ")
		// Avoid spooling every project description and topic array for a window count.
		total := "(SELECT count(*)" + source + ")"
		if f.Sort == "growth" {
			total = "count(*) OVER()"
		}
		sql = `SELECT r.id::text,r.full_name,r.category,r.language,'https://github.com/'||r.full_name,r.description,false,
        coalesce(to_char(` + date + ` AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),''),r.forks::text,r.license,r.stars,` + total + `,r.topics,` + gain + "::text" + source + " ORDER BY " + order
	case "saved":
		if len(parts) == 1 {
			sql = `SELECT s.id::text,s.name,s.keyword,s.criteria::text,coalesce(s.criteria->>'tag',''),coalesce(s.criteria->>'provider',''),NOT s.paused,coalesce(s.criteria->>'check',''),s.revision::text,coalesce(max(m.receipt),0)::text,count(*) FILTER(WHERE m.unread),count(*) OVER() FROM saved_searches s
 LEFT JOIN (saved_matches m JOIN resources r ON r.id=m.resource_id) ON s.id=m.subscription AND m.revision=s.revision AND m.notified AND saved_visible(r,s.criteria,$3) WHERE s.device_id=$2 GROUP BY s.id ORDER BY s.id DESC`
			args = []any{p.id, hide}
		} else {
			id, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil {
				return out, pgx.ErrNoRows
			}
			sql = `SELECT r.id::text,r.title,r.category,'','','',m.unread,'',s.revision::text,m.receipt::text,0,count(*) OVER() FROM saved_searches s JOIN saved_matches m ON s.id=m.subscription AND m.revision=s.revision JOIN resources r ON r.id=m.resource_id WHERE s.device_id=$2 AND s.id=$3 AND m.notified AND saved_visible(r,s.criteria,$4) ORDER BY m.unread DESC,m.receipt DESC`
			args = []any{p.id, id, hide}
		}
	default:
		return out, pgx.ErrNoRows
	}
	out.Page = f.Page
	rows, e := a.Pool.Query(ctx, sql+" LIMIT "+strconv.Itoa(f.PerPage)+" OFFSET $1", append([]any{(f.Page - 1) * f.PerPage}, args...)...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var v wire.Item
		cols := []any{&v.ID, &v.Title, &v.Info, &v.State, &v.URL, &v.Description, &v.Enabled, &v.Date, &v.Revision, &v.Boundary, &v.Count, &out.Total}
		if withTags {
			cols = append(cols, &v.Tags, &v.Detail)
		}
		if parts[0] == "sites" {
			cols = append(cols, &v.Language)
		}
		if e = rows.Scan(cols...); e != nil {
			return
		}
		if parts[0] == "sites" {
			v.Language, _, _ = strings.Cut(strings.ReplaceAll(strings.ToLower(v.Language), "_", "-"), "-")
			v.Criteria.Category = v.State
			v.State = ""
			v.Origin = "web:" + v.Boundary
		}
		if parts[0] == "code" {
			v.Criteria.Category = v.Info
			if c, ok := codecat.Get(v.Info); ok {
				v.Info = c.ZH
			}
		}
		if parts[0] == "saved" && len(parts) == 1 {
			v.Criteria = wire.Filter{Page: 1}
			if e = json.Unmarshal([]byte(v.State), &v.Criteria); e != nil {
				return out, e
			}
			var c struct{ Cat string }
			if e = json.Unmarshal([]byte(v.State), &c); e != nil {
				return out, e
			}
			v.Criteria.Category = c.Cat
			if c.Cat == fileCategories {
				v.Criteria.Category = "files"
			}
			v.State, v.URL, v.Description, v.Date = "", "", "", ""
		}
		out.Items = append(out.Items, v)
	}
	out.Pages = (out.Total + f.PerPage - 1) / f.PerPage
	return out, rows.Err()
}
