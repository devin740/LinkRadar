package clientapi

import (
	"context"
	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/netsearch"
	"github.com/devin740/LinkRadar/internal/sysstat"
	"slices"
)

// Heartbeats and unexpired job leases distinguish an actual collection from
// an enabled schedule, a crashed agent, and an interactive search.
func (a *API) activity(ctx context.Context, p principal, hide bool) (out wire.Page, err error) {
	st := a.Settings.Get(ctx)
	v := &wire.Activity{Paused: st.CollectionPaused, NetworkPaused: a.LocalID != "" && st.DesktopNetworkPaused}
	err = a.Pool.QueryRow(ctx, `WITH workers AS (
   SELECT worker_id FROM worker_heartbeats WHERE NOT info @> '{"stopped":true}' AND role='worker' AND seen_at>now()-interval '35 seconds'
 ), live AS (
   SELECT kind,state,payload,priority,lease_owner FROM jobs
   WHERE kind IN ('discover','ingest_staged') AND
     (state='queued' OR (state='running' AND lease_until>now() AND lease_owner IN (SELECT worker_id FROM workers)))
 ), automatic AS (
   SELECT id,status,cooldown_until,last_success_at,
     greatest(cooldown_until,least(next_run_at,CASE WHEN backfill_enabled AND NOT backfill_done THEN next_backfill_at END)) due
   FROM sources WHERE enabled AND kind NOT IN ('search','peer')
 )
 SELECT count(*), count(*) FILTER(WHERE status IN ('error','degraded','cooldown')),
   count(*) FILTER(WHERE cooldown_until>now()), coalesce(max(last_success_at)::text,''),coalesce(min(due)::text,''),
   EXISTS(SELECT FROM workers),
   (SELECT count(*) FROM live WHERE kind='discover' AND state='running'),
   (SELECT count(*) FROM live WHERE kind='discover' AND state='queued' AND
     (priority>=50 OR (NOT $1 AND payload->>'source_id' IN (SELECT id FROM automatic WHERE cooldown_until IS NULL OR cooldown_until<=now())))),
   EXISTS(SELECT FROM live WHERE kind='ingest_staged' AND state='running'),
   (SELECT count(*) FROM staged_items WHERE state='pending'),
   CASE WHEN $2 THEN (SELECT count(*) FROM resources WHERE status='pending' AND status_reason='awaiting_review' AND NOT ($3 AND category='adult')) ELSE 0 END
 FROM automatic`, v.Paused, slices.Contains(p.permissions, "resources:manage"), hide).Scan(
		&v.Enabled, &v.Failed, &v.Cooling, &v.LastSuccess, &v.Next, &v.Healthy, &v.Running, &v.Queued, &v.Ingesting, &v.Staged, &v.Review)
	if err != nil {
		return
	}
	// Aggregate all lanes, even while automatic collection is paused. Only a
	// live worker holding an unexpired lease can be shown as executing.
	err = a.Pool.QueryRow(ctx, `WITH workers AS (SELECT worker_id FROM worker_heartbeats WHERE NOT info @> '{"stopped":true}' AND role='worker' AND seen_at>now()-interval '35 seconds'),
 busy AS (SELECT j.id,j.kind,j.started_at,coalesce(s.name,'') AS source,coalesce(j.payload->>'mode','') AS mode,
 coalesce(j.lease_until>now() AND j.lease_owner IN (SELECT worker_id FROM workers),false) alive
 FROM jobs j LEFT JOIN sources s ON s.id=j.payload->>'source_id' WHERE j.state='running')
 SELECT count(*) FILTER(WHERE alive),count(*) FILTER(WHERE NOT alive),
 (SELECT count(*) FROM jobs WHERE state='queued'),(SELECT count(*) FROM workers),
 (SELECT count(*) FROM staged_items WHERE state='failed'),
 (SELECT count(*) FROM jobs WHERE state IN ('failed','dead','partial') AND finished_at>now()-interval '24 hours'),
 (SELECT count(*) FROM resources WHERE created_at>now()-interval '1 hour' AND status='published' AND NOT ($1 AND category='adult')),
 (SELECT count(*) FROM crawl_frontier WHERE fetched_at>now()-interval '1 minute'),
 (SELECT count(*) FROM crawl_frontier WHERE fetched_at>now()-interval '5 minutes'),
 (SELECT jsonb_agg(r) FROM (SELECT id::text AS id,kind,source,mode,started_at AS started FROM busy WHERE alive ORDER BY started_at,id LIMIT 12) r) FROM busy`, hide).Scan(
		&v.Active, &v.Stuck, &v.Waiting, &v.Workers, &v.Broken, &v.RecentFailures, &v.NewHour, &v.PagesMin, &v.Pages5Min, &v.Now)
	if err != nil {
		return
	}
	out.Activity = v
	// Keep fast local host counters separate from the cached database report.
	if a.LocalID != "" {
		host := sysstat.Read()
		for _, x := range []wire.Facet{
			{Kind: "percent", Value: "cpu", Count: host.CPUPct},
			{Kind: "percent", Value: "memory", Count: host.MemUsedPct()},
			{Kind: "percent", Value: "disk", Count: host.DiskUsedPct()},
		} {
			if x.Count >= 0 {
				out.Options = append(out.Options, x)
			}
		}
	}
	switch {
	case v.NetworkPaused:
		out.Status = "network_paused"
	case v.Paused:
		out.Status = "paused"
	case !v.Healthy:
		out.Status = "unavailable"
	case v.Running > 0:
		out.Status = "running"
	case v.Ingesting:
		out.Status = "ingesting"
	case v.Queued > 0:
		out.Status = "queued"
	case v.Enabled == 0:
		out.Status = "disabled"
	case v.Cooling == v.Enabled:
		out.Status = "cooldown"
	case v.Failed == v.Enabled:
		out.Status = "failed"
	case v.Staged > 0:
		out.Status = "staged"
	default:
		out.Status = "idle"
	}
	return
}

// Return only structured diagnostics. Raw failures, config, payload and
// samples may contain credentials or user searches and never leave the DB.
func (a *API) sources(ctx context.Context, f search.Filter) (out wire.Page, err error) {
	rows, err := a.Pool.Query(ctx, `SELECT s.id,CASE WHEN s.id='search-origin' THEN 'LinkRadar · 原站搜索' ELSE s.name END,s.kind,
 CASE WHEN s.kind<>'search' OR NOT s.enabled THEN s.status
 WHEN s.cooldown_until>now() THEN 'cooldown'
 WHEN NOT EXISTS(SELECT FROM enabled_search_sources a WHERE a.id=s.id) THEN
   CASE WHEN s.id='search-origin' THEN 'crawler_unavailable' ELSE 'external_disabled' END
 WHEN s.id='search-searxng' AND NOT $6 THEN 'searx_unconfigured'
 ELSE 'search_ready' END,s.enabled,s.xmin::text,s.consecutive_failures,
 coalesce(s.last_success_at::text,''),s.last_error_kind,coalesce((CASE WHEN s.cooldown_until>now() THEN s.cooldown_until END)::text,''),
 coalesce(work.state,''),coalesce(work.mode,''),coalesce(s.last_run_at::text,''),
 CASE WHEN s.enabled AND s.kind<>'search' THEN greatest(s.cooldown_until,s.next_run_at)::text ELSE '' END,
 'backfill'=ANY(s.capabilities) OR s.backfill_enabled,
 coalesce(last.status,''),coalesce(last.zero_reason,''),
 coalesce((last.stats->>'candidates')::int,0),coalesce((last.stats->>'created')::int,0),
 coalesce((last.stats->>'updated')::int,0),coalesce((last.stats->>'rejected')::int,0),coalesce((last.stats->>'ingest_failed')::int,0),
 count(*) OVER()
 FROM sources s
 LEFT JOIN LATERAL (
    SELECT j.state,j.payload->>'mode' mode FROM jobs j WHERE j.kind='discover' AND j.payload->>'source_id'=s.id
      AND (j.state='queued' OR (j.state='running' AND j.lease_until>now() AND EXISTS(
          SELECT FROM worker_heartbeats w WHERE NOT w.info @> '{"stopped":true}' AND w.worker_id=j.lease_owner AND w.seen_at>now()-interval '35 seconds')))
    ORDER BY j.state='running' DESC,j.priority DESC,j.id LIMIT 1
 ) work ON true
 LEFT JOIN LATERAL (SELECT status,zero_reason,stats FROM crawl_runs WHERE source_id=s.id AND finished_at IS NOT NULL ORDER BY started_at DESC LIMIT 1) last ON true
 WHERE NOT (s.kind='search' AND s.config @> '{"removed":true}') AND ($2='' OR ($2='enabled' AND s.enabled) OR ($2='disabled' AND NOT s.enabled)
  OR ($2='issues' AND s.enabled AND s.kind<>'search' AND s.status IN ('cooldown','error','degraded'))
  OR s.status=$2 OR work.state=$2)
 AND ($3='' OR strpos(lower(s.name),lower($3))>0 OR strpos(lower(s.kind),lower($3))>0)
 AND ($4='' OR s.kind=$4 OR ($4='scheduled' AND s.kind NOT IN ('peer','search')) OR ($4='auto' AND s.kind='rss' AND s.id LIKE 'feed-%'))
 ORDER BY s.enabled DESC,s.kind='search',s.kind,s.name,s.id LIMIT $5 OFFSET $1`, (f.Page-1)*f.PerPage, f.Check, f.Tag, f.Category, f.PerPage, netsearch.SearxReady())
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		r := &wire.Run{}
		v := wire.Item{Run: r}
		if err = rows.Scan(&v.ID, &v.Title, &v.Info, &v.State, &v.Enabled, &v.Revision, &v.Count, &v.Date, &v.Boundary, &v.Description,
			&r.Job, &r.Mode, &r.Started, &r.Next, &r.Backfill, &r.Outcome, &r.Reason, &r.Candidates, &r.Created, &r.Updated, &r.Rejected, &r.Failed, &out.Total); err != nil {
			return
		}
		out.Items = append(out.Items, v)
	}
	out.Page = f.Page
	out.Pages = (out.Total + f.PerPage - 1) / f.PerPage
	return out, rows.Err()
}
