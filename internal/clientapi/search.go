package clientapi

import (
	"context"
	"fmt"
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *API) submit(ctx context.Context, p principal, c wire.Command) (wire.Page, error) {
	b, err := search.Submit(ctx, a.Pool, a.Settings.Get(ctx), p.id, p.id, search.Intent{ID: c.Request, Q: c.Q, Scope: c.Scope, UI: c.Filter.Prefer, Language: c.Filter.Language, Category: c.Filter.Category, Platform: c.Filter.Provider})
	if err != nil {
		return wire.Page{}, problem{err.Code, err.Message}
	}
	if b.Scope != "online" {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.views == nil {
			a.views = make(map[string]view)
		}
		for k, v := range a.views {
			if time.Now().After(v.until) {
				delete(a.views, k)
			}
		}
		if len(a.views) >= 2048 {
			return wire.Page{}, problem{429, "请稍后再试"}
		}
		b.ID = uuid.NewString()
		b.Status = "completed"
		v := view{owner: p.id, q: strings.Join(strings.Fields(c.Q), " "), scope: b.Scope, until: time.Now().Add(30 * time.Minute)}
		if b.Scope != "exact" && search.SafeKeyword(v.q) {
			v.language = netsearch.NewPlan(v.q, c.Filter.Prefer, "", "", "").Language
			if c.Filter.Language != "auto" && search.ValidLanguage(c.Filter.Language) {
				v.preference = c.Filter.Language
			}
		}
		a.views[b.ID] = v
	}
	if b.Scope == "online" && c.Scope == "hybrid" {
		b.Scope = "hybrid"
	}
	return wire.Page{ID: b.ID, Status: b.Status, Scope: b.Scope}, nil
}
func (a *API) cancel(ctx context.Context, p principal, id string) error {
	if !validID(id) {
		return pgx.ErrNoRows
	}
	var job int64
	if e := a.Pool.QueryRow(ctx, "SELECT job_id FROM search_tasks WHERE id=$1 AND principal=$2 AND expires_at>now()", id, p.id).Scan(&job); e != nil {
		return e
	}
	_, e := a.Pool.Exec(ctx, "UPDATE jobs SET state='cancelled',generation=generation+1,finished_at=now() WHERE id=$1 AND kind='online_search' AND state IN ('queued','running')", job)
	return e
}
func (a *API) task(ctx context.Context, p principal, id, version string, f *search.Filter, out *wire.Page) error {
	if !validID(id) {
		return pgx.ErrNoRows
	}
	out.ID = id
	a.mu.Lock()
	v, ok := a.views[id]
	a.mu.Unlock()
	if ok {
		if p.id != v.owner {
			return pgx.ErrNoRows
		}
		if time.Now().After(v.until) {
			return problem{410, "搜索已过期"}
		}
		f.Query = v.q
		if v.language != "" {
			out.Language, f.Language = v.language, v.language
		}
		if v.preference != "" {
			f.Language = v.preference
		}
		out.Scope = v.scope
		f.NativeDHT = v.scope == "dht"
		out.Status = "completed"
		if v.scope == "offline" {
			return a.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM search_exits WHERE state='online' AND checked>now()-interval '15 seconds')").Scan(&out.Recovered)
		}
		return nil
	}
	var expired, hybrid bool
	var preference string
	var plan struct {
		Engines []string `json:"engines"`
		Reports []struct {
			Engine                             string
			Hits, Requests, Candidates, Stored int
			Error                              string
		} `json:"reports"`
	}
	e := a.Pool.QueryRow(ctx, `SELECT keyword,status,scope,reason_code,result_version,expires_at<=now(),
 coalesce(jsonb_array_length(nullif(progress->'reports','null')),0),coalesce(jsonb_array_length(nullif(progress->'engines','null')),0),progress,coalesce(intent->>'language',''),coalesce(intent->>'preference',''),hybrid,created_at
 FROM search_tasks WHERE id=$1 AND principal=$2`, id, p.id).Scan(&f.Query, &out.Status, &out.Scope, &out.Reason, &f.Version, &expired, &out.Done, &out.Sources, &plan, &out.Language, &preference, &hybrid, &f.Before)
	if e != nil {
		return e
	}
	for _, engine := range plan.Engines {
		option := wire.Facet{Kind: "engine", Label: engine, Value: "running"}
		for _, r := range plan.Reports {
			if r.Engine == engine {
				option.Count = r.Hits
				option.Requests, option.Candidates, option.Stored = r.Requests, r.Candidates, r.Stored
				if engine == "origin" && len(plan.Engines) == 1 && r.Requests == 0 && r.Error == "" && out.Status == "completed" && f.Version == 0 {
					out.Reason = "origin_no_routes"
				}
				option.Value = "succeeded"
				if r.Error != "" {
					option.Value = "failed"
					// Never return provider error text, which may contain a request URL.
					switch r.Error {
					case "network_error", "timeout", "rate_limited", "access_restricted", "structure_changed", "no_links", "budget_exhausted", "not_configured", "parse_error", "blocked", "unreachable", "login_required":
						option.Reason = r.Error
					default:
						option.Reason = "source_error"
					}
				}
				break
			}
		}
		if option.Value == "running" && out.Status != "running" && out.Status != "queued" {
			option.Value = "cancelled"
		}
		out.Options = append(out.Options, option)
	}
	if expired {
		return problem{410, "搜索已过期"}
	}
	if out.Reason == "job_cancelled" {
		out.Status = "cancelled"
	}
	out.Latest = fmt.Sprint(f.Version)
	if version != "" {
		n, err := strconv.ParseInt(version, 10, 64)
		if err != nil || n < 0 || n > f.Version {
			return problem{409, "无效快照"}
		}
		f.Version = n
	}
	out.Version = fmt.Sprint(f.Version)
	if out.Language != "" {
		f.Language = out.Language
	}
	if preference != "" && preference != "auto" {
		f.Language = preference
	}
	if out.Scope == "online" {
		f.TaskID = id
		if (hybrid || f.Kind == "mix") && f.Engine == "" && f.Kind != "round" {
			f.TaskID, f.HybridTask, out.Scope = "", id, "hybrid"
		}
	}
	return nil
}
func (a *API) read(r *http.Request, p principal, parts []string) (out wire.Page, e error) {
	ctx := r.Context()
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(1, min(page, 1000000))
	f := search.Filter{Public: true, Category: q.Get("category"), Provider: q.Get("provider"), Check: q.Get("check"), Sort: q.Get("sort"), Tag: q.Get("tag"), Page: page, Genre: q.Get("genre"), Region: q.Get("region"), Year: q.Get("year"), Format: q.Get("fmt"), OriginSource: q.Get("origin"), ResourceLanguage: q.Get("language"), Language: q.Get("prefer")}
	f.PerPage, _ = strconv.Atoi(q.Get("per_page"))
	if f.PerPage < 1 || f.PerPage > 200 {
		f.PerPage = 24
	}
	f.Days, _ = strconv.Atoi(q.Get("days"))
	if f.Days < 0 || f.Days > 3650 {
		return out, problem{400, "时间范围无效"}
	}
	if parts[0] == "catalog" || parts[0] == "searches" || parts[0] == "facets" && len(parts) > 1 && parts[1] == "catalog" {
		f.Category = expandSection(f.Category)
	}
	f.Engine = q.Get("engine")
	f.Kind = q.Get("kind")
	f.Lane = q.Get("lane")
	f.RunID = q.Get("run_id")
	f.Topic = q.Get("topic")
	f.SectionsOnly = q.Get("sections_only") == "true"
	hide := a.Settings.Get(ctx).HideAdult
	switch parts[0] {
	case "origins":
		return a.origins(ctx, f, hide)
	case "activity":
		return a.activity(ctx, p, hide)
	case "apps":
		if len(parts) != 1 {
			return out, pgx.ErrNoRows
		}
		return a.applications(ctx, wire.Filter{Topic: f.Topic, Kind: f.Kind, Prefer: q.Get("prefer"), Provider: f.Provider, Category: f.Category, Page: f.Page, PerPage: f.PerPage})
	case "overview":
		return a.overview(ctx, hide, f.Language, f.Kind != "counts")
	case "facets":
		if len(parts) != 2 {
			return out, pgx.ErrNoRows
		}
		if parts[1] == "catalog" {
			if f.SectionsOnly && f.OriginSource == "" && f.Engine == "" {
				counts, err := a.navigation(ctx, hide)
				return wire.Page{Options: counts.sections}, err
			}
			return a.resourceFacets(ctx, f, hide)
		}
		return a.facets(ctx, parts[1], hide, f.Category)
	case "searches":
		if len(parts) != 2 && (len(parts) != 3 || parts[2] != "results" && parts[2] != "facets" && parts[2] != "index") {
			return out, pgx.ErrNoRows
		}
		if e = a.task(ctx, p, parts[1], q.Get("version"), &f, &out); e != nil || len(parts) == 2 {
			return
		}
		if parts[2] == "index" {
			if out.Scope == "dht" || out.Scope == "exact" || f.Engine != "" || f.OriginSource != "" {
				return
			}
			st := a.Settings.Get(ctx)
			refPage := min(page, 10000)
			f.Page = 1
			out.Page = refPage
			if hits := search.Indexed(ctx, a.Pool, f, f.Before, refPage, hide, st.AutoPublish, out.Scope == "online" && refPage == 1); hits != nil {
				for _, hit := range hits.Resources {
					out.Items = append(out.Items, wire.Item{ID: strings.TrimPrefix(hit.Page, "/r/"), Title: hit.Title, Info: hit.Label})
				}
				plan := netsearch.NewPlan(f.Query, out.Language, f.Language, f.Category, f.Provider)
				for _, hit := range hits.References {
					if q.Get("presentation") == "desktop" && !plan.MatchesTitle(hit.Title) {
						continue
					}
					out.References = append(out.References, wire.Item{Title: hit.Title, Info: hit.Label, URL: hit.Page})
				}
				out.Pages = refPage
				if hits.MoreRefs && refPage < 10000 {
					out.Pages++
				}
			}
			return
		}
		if parts[2] == "facets" {
			return a.resourceFacets(ctx, f, hide)
		}
	case "resources":
		if len(parts) != 2 {
			return out, pgx.ErrNoRows
		}
		if id := q.Get("search_id"); id != "" {
			if e = a.task(ctx, p, id, q.Get("version"), &f, &out); e != nil {
				return
			}
		}
		return a.detail(ctx, parts[1], f, hide)
	case "catalog":
		f.BrowseCategory = true
		out.Scope = "catalog"
	default:
		return a.directory(ctx, p, parts, f, hide)
	}
	// Match the HTML listing while keeping the flat API for earlier clients.
	f.Group = q.Get("presentation") == "desktop" && (f.BrowseCategory || (f.HybridTask == "" && !f.NativeDHT && out.Scope != "exact" && (f.Query != "" || f.TaskID != "")))
	l, e := search.List(ctx, a.Pool, hide, f)
	if e != nil {
		return out, e
	}
	if parts[0] == "searches" && l.Page <= 1 {
		refFilter := f
		if f.HybridTask != "" {
			refFilter.TaskID = f.HybridTask
		}
		refs, err := search.References(ctx, a.Pool, a.Settings.Get(ctx), refFilter, out.Scope)
		if err != nil {
			return out, err
		}
		plan := netsearch.NewPlan(f.Query, out.Language, f.Language, f.Category, f.Provider)
		for _, v := range refs {
			if q.Get("presentation") == "desktop" && (f.Category != "" || f.Provider != "" || f.Check != "" || !plan.MatchesTitle(v.Title)) {
				continue
			}
			out.References = append(out.References, wire.Item{Title: v.Title, URL: v.Page, Info: v.Rights})
		}
	}
	out.Total = l.Total
	out.Pages = l.Pages
	out.Page = l.Page
	for _, v := range l.Cards {
		if f.TaskID != "" || (parts[0] == "searches" && f.HybridTask == "" && !f.NativeDHT) {
			v.Origin = ""
		}
		out.Items = append(out.Items, resourceItem(v))
	}
	return out, nil
}

func resourceItem(v search.Card) wire.Item {
	item := wire.Item{
		ID: fmt.Sprint(v.ID), Current: v.NativeVerified, Providers: v.Providers, States: v.States,
		Languages: v.Languages, SourceHost: v.SourceHost, CrossLanguage: v.CrossLanguage, Origin: v.Origin,
		Updated: v.Updated.UTC().Format(time.RFC3339), Title: v.Title, Description: v.Summary,
		Info: v.CategoryName + " · " + strings.Join(v.Providers, " / "), State: strings.Join(v.States, " / "),
		Date: v.FirstSeen.UTC().Format(time.RFC3339), Size: fmt.Sprint(v.Size), Tags: v.Tags, Detail: v.Category,
		Criteria: wire.Filter{Category: v.Category}, Count: v.Active, CheckState: v.AvailabilityState(),
	}
	item.Chapters = v.Chapters
	for _, member := range v.Members {
		item.Editions = append(item.Editions, wire.Facet{Kind: "edition", Value: fmt.Sprint(member.ID), Label: member.Title, Count: member.Active})
	}
	if v.CheckedAt != nil && item.CheckState == "valid" {
		item.CheckedAt = v.CheckedAt.UTC().Format(time.RFC3339)
	}
	if v.Observed != nil {
		item.ObservedAt = v.Observed.UTC().Format(time.RFC3339)
	}
	return item
}
func (a *API) detail(ctx context.Context, id string, f search.Filter, hide bool) (out wire.Page, e error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return out, pgx.ErrNoRows
	}
	task := f.TaskID
	if f.HybridTask != "" {
		task = f.HybridTask
	}
	rows, e := a.Pool.Query(ctx, `SELECT l.id::text,l.provider,l.canonical_url,l.share_code,l.check_state,coalesce(to_char(l.checked_at at time zone 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),''),
 EXISTS(SELECT FROM search_evidence e WHERE e.link_id=l.id AND e.task_id=nullif($3,'')::uuid AND e.version<=$4),coalesce((SELECT string_agg(DISTINCT e.engine,', ') FROM search_evidence e WHERE e.link_id=l.id AND e.task_id=nullif($3,'')::uuid AND e.version<=$4 AND ($5='' OR e.engine=$5)),'')
 FROM resource_links l JOIN resources r ON r.id=l.resource_id WHERE r.id=$1 AND r.status='published' AND l.status='active' AND resource_content_visible(r,$2) AND ($5='' OR EXISTS(SELECT FROM search_evidence e WHERE e.link_id=l.id AND e.task_id=nullif($3,'')::uuid AND e.version<=$4 AND e.engine=$5)) AND (NOT $6 OR EXISTS(SELECT FROM link_occurrences o WHERE o.link_id=l.id AND o.source_id='native-dht')) ORDER BY 7 DESC,l.id`, n, hide, task, f.Version, f.Engine, f.NativeDHT)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var item wire.Item
		if e = rows.Scan(&item.ID, &item.Title, &item.URL, &item.Code, &item.State, &item.Date, &item.Current, &item.Info); e != nil {
			return
		}
		out.Items = append(out.Items, item)
	}
	if e = rows.Err(); e == nil && (len(out.Items) == 0 || f.TaskID != "" && !out.Items[0].Current) {
		return wire.Page{}, pgx.ErrNoRows
	}
	if e != nil {
		return
	}
	// Read details only after verifying visibility and the selected search evidence.
	var r wire.Item
	var meta ingest.Meta
	e = a.Pool.QueryRow(ctx, `SELECT r.id::text,r.title,c.name,r.category,left(r.description,64000),r.tags,coalesce(r.meta->>'size',''),coalesce(r.origin_source,''),to_char(r.first_seen_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),to_char(r.content_updated_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),
 (SELECT codes FROM resource_languages WHERE resource_id=r.id),r.meta
 FROM resources r JOIN categories c ON c.slug=r.category
 WHERE r.id=$1 AND r.status='published' AND resource_content_visible(r,$2)`, n, hide).Scan(&r.ID, &r.Title, &r.Info, &r.Detail, &r.Description, &r.Tags, &r.Size, &r.Origin, &r.Date, &r.Updated, &r.Languages, &meta)
	if e == nil {
		if meta.ContentRating(r.Title).Hidden(hide) {
			return wire.Page{}, pgx.ErrNoRows
		}
		out.Resource = &r
	}
	return
}
