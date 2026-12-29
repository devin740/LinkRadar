package clientapi

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/devin740/LinkRadar/internal/app/search"
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Only allowlisted fields cross the desktop boundary. Task payloads, raw
// errors, search terms and the paths/query strings of fetched URLs stay private.
const taskStateSQL = `CASE WHEN j.state='running' AND NOT coalesce(j.lease_until>now() AND EXISTS(
 SELECT FROM worker_heartbeats w WHERE NOT w.info @> '{"stopped":true}' AND w.worker_id=j.lease_owner AND w.role='worker' AND w.seen_at>now()-interval '35 seconds'),false)
 THEN 'stalled' ELSE j.state END`

const runStatsSQL = `jsonb_build_object(
 'job',r.job_id::text,'mode',r.mode,'started',r.started_at,'outcome',r.status,'reason',r.zero_reason,
 'candidates',r.stats->'candidates','created',r.stats->'created','updated',r.stats->'updated',
 'rejected',r.stats->'rejected','failed',r.stats->'ingest_failed','duplicates',r.stats->'unchanged',
 'new_links',r.stats->'new_links','requests',r.stats->'requests','pages',r.stats->'list_pages',
 'details',r.stats->'detail_pages','skipped',r.stats->'skipped_known')`

func failureKind(field string) string {
	// field is always a column literal defined here. Never interpolate filter values.
	return strings.ReplaceAll(`CASE WHEN @='' OR @ IS NULL THEN '' WHEN @~*'timeout|deadline' THEN 'timeout'
 WHEN @~*'429|rate limit' THEN '429' WHEN @~*'403|denied' THEN '403'
 WHEN @~*'dns|no such host' THEN 'DNS' WHEN @~*'connection' THEN 'connection' ELSE 'failed' END`, "@", field)
}

func (a *API) operations(ctx context.Context, f search.Filter, hide bool) (out wire.Page, err error) {
	if f.Category == "metrics" {
		return a.monitor(ctx, hide)
	}
	var sql string
	var args []any
	var runID int64
	if f.RunID != "" {
		runID, err = strconv.ParseInt(f.RunID, 10, 64)
		if err != nil || runID <= 0 {
			return out, pgx.ErrNoRows
		}
	}
	limit := ` LIMIT $1 OFFSET $2`
	args = []any{f.PerPage, (f.Page - 1) * f.PerPage, f.Check, strings.TrimSpace(f.Tag)}
	switch f.Category {
	case "", "queue":
		// Page IDs before joining run details. Active and ready work must not
		// disappear behind newer terminal jobs, even in a large backlog.
		order := `CASE live_state WHEN 'running' THEN 0 WHEN 'stalled' THEN 1 WHEN 'queued' THEN 2 ELSE 3 END,
  CASE WHEN live_state='queued' THEN priority END DESC,
  CASE WHEN live_state='queued' THEN run_after END, id DESC`
		if f.Sort == "new" {
			order = "id DESC"
		}
		if f.Sort == "old" {
			order = "id"
		}
		sql = `WITH filtered AS (
 SELECT j.id,j.priority,j.run_after,` + taskStateSQL + ` live_state FROM jobs j
 WHERE ($3='' OR ` + taskStateSQL + `=$3 OR ($3='issues' AND j.state IN ('partial','failed','dead') AND j.finished_at>now()-interval '24 hours'))
 AND ($4='' OR strpos(lower(j.kind||' '||j.lane||' '||j.id::text),lower($4))>0 OR EXISTS (SELECT FROM sources s WHERE s.id=j.payload->>'source_id' AND strpos(lower(s.name),lower($4))>0))
 AND ($5='' OR j.kind=$5) AND ($6='' OR j.lane=$6) AND ($7='' OR j.payload->>'source_id'=$7)
 ), chosen AS (SELECT *,count(*) OVER() n,row_number() OVER(ORDER BY ` + order + `) seq FROM filtered ORDER BY ` + order + limit + `)
 SELECT jsonb_build_object(
 'id',j.id::text,'title',j.kind,'info',j.lane,'state',p.live_state,'date',j.created_at,'revision',j.generation::text,'count',j.attempts,
 'boundary',s.name,'origin',s.id,'description',` + failureKind("j.last_error") + `,
 'job',jsonb_build_object('priority',j.priority,'max_attempts',j.max_attempts,'scheduled',j.run_after,'started',j.started_at,'finished',j.finished_at,
 'lease',j.lease_until,'worker',CASE WHEN j.lease_owner<>'' THEN left(md5(j.lease_owner),8) END,'mode',j.payload->>'mode','run_id',r.id::text,
 'done',jsonb_array_length(nullif(t.progress->'reports','null')),'total',jsonb_array_length(nullif(t.progress->'engines','null'))),
 'run',CASE WHEN r.id IS NOT NULL THEN ` + runStatsSQL + ` END),p.n
 FROM chosen p JOIN jobs j ON p.id=j.id LEFT JOIN sources s ON s.id=j.payload->>'source_id'
 LEFT JOIN LATERAL (SELECT * FROM crawl_runs WHERE job_id=j.id ORDER BY id DESC LIMIT 1) r ON true
 LEFT JOIN LATERAL (SELECT progress FROM search_tasks WHERE job_id=j.id AND finished_at IS NULL LIMIT 1) t ON j.kind='online_search'
 ORDER BY p.seq`
		args = append(args, f.Kind, f.Lane, f.OriginSource)
	case "runs":
		sql = `SELECT jsonb_build_object('id',r.id::text,'title',coalesce(s.name,r.source_id),'origin',r.source_id,'info',r.mode,
 'state',r.status,'description',` + failureKind("r.error") + `,'date',r.started_at,'updated',r.finished_at,'run',` + runStatsSQL + `),count(*) OVER()
 FROM crawl_runs r LEFT JOIN sources s ON s.id=r.source_id WHERE ($3='' OR r.status=$3)
 AND ($4='' OR strpos(lower(coalesce(s.name,r.source_id)||' '||r.id::text),lower($4))>0)
 AND ($5='' OR r.mode=$5) AND ($6='' OR r.source_id=$6) AND ($7::bigint=0 OR r.id=$7)
 ORDER BY r.started_at DESC,r.id DESC` + limit
		args = append(args, f.Kind, f.OriginSource, runID)
	case "staged":
		sql = `SELECT jsonb_build_object('id',st.id::text,'title',coalesce(s.name,st.source_id),'origin',st.source_id,
 'state',st.state,'info',left(md5(st.item_key),10),'description',` + failureKind("st.last_error") + `,'date',st.created_at,'updated',st.processed_at,
 'count',st.attempts,'revision',st.xmin::text,'boundary',CASE WHEN st.result->>'status' IN ('created','updated','unchanged','rejected','failed') THEN st.result->>'status' END,
 'detail',res.title,'job',jsonb_build_object('run_id',st.run_id::text,'scheduled',st.next_attempt_at,'resource_id',res.id::text)),count(*) OVER()
 FROM staged_items st LEFT JOIN sources s ON s.id=st.source_id
 LEFT JOIN resources res ON res.id=CASE WHEN st.result->>'resource_id' ~ '^[1-9][0-9]{0,17}$' THEN (st.result->>'resource_id')::bigint END
 AND res.status='published' AND resource_content_visible(res,$7)
 WHERE ($3='' OR st.state=$3)
 AND ($4='' OR strpos(lower(coalesce(s.name,st.source_id)||' '||st.id::text),lower($4))>0)
 AND ($5='' OR st.source_id=$5) AND ($6::bigint=0 OR st.run_id=$6)
 ORDER BY st.id DESC` + limit
		args = append(args, f.OriginSource, runID, hide)
	case "events":
		// Admin events can contain machine paths, request parameters or user
		// names. Expose typed events and counts only, never the message or data.
		var kinds []string
		if err = a.Pool.QueryRow(ctx, "SELECT array_agg(DISTINCT kind ORDER BY kind) FROM events").Scan(&kinds); err != nil {
			return
		}
		for _, k := range kinds {
			out.Options = append(out.Options, wire.Facet{Kind: "kind", Value: k, Label: k})
		}
		sql = `SELECT jsonb_build_object('id',e.id::text,'title',e.kind,'info',coalesce(s.name,''),'origin',s.id,'state',e.level,
 'date',e.created_at,'description',CASE WHEN e.level='error' THEN ` + failureKind("e.message") + ` END),count(*) OVER()
 FROM events e LEFT JOIN sources s ON s.id=e.source_id WHERE ($3='' OR e.level=$3)
 AND ($4='' OR strpos(lower(e.kind||' '||coalesce(s.name,'')||' '||e.id::text),lower($4))>0)
 AND ($5='' OR e.kind=$5) ORDER BY e.created_at DESC,e.id DESC` + limit
		args = append(args, f.Kind)
	case "frontier":
		// Cap the live feed like the Web status page. Do not repeatedly count the
		// crawler's entire frontier every few seconds.
		sql = `WITH recent AS MATERIALIZED (SELECT host,state,http_status,found_links,fetched_at,site_id,left(md5(url),16) ident
 FROM crawl_frontier WHERE fetched_at IS NOT NULL ORDER BY fetched_at DESC LIMIT 500)
 SELECT jsonb_build_object('id',ident,'title',f.host,'date',f.fetched_at,'state',f.state,'count',f.found_links,'info',f.http_status::text,'origin','web:'||f.host),count(*) OVER()
 FROM recent f LEFT JOIN sites s ON f.site_id=s.id WHERE ($3='' OR f.state=$3) AND ($4='' OR strpos(lower(f.host),lower($4))>0)
 AND NOT ($5 AND coalesce(s.category='adult',false)) ORDER BY f.fetched_at DESC,ident` + limit
		args = append(args, hide)
	default:
		return out, pgx.ErrNoRows
	}
	rows, e := a.Pool.Query(ctx, sql, args...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	out.Page = f.Page
	for rows.Next() {
		var v wire.Item
		if err = rows.Scan(&v, &out.Total); err != nil {
			return
		}
		out.Items = append(out.Items, v)
	}
	if err = rows.Err(); err != nil {
		return
	}
	out.Pages = (out.Total + f.PerPage - 1) / f.PerPage
	if out.Total == 0 && f.Page > 1 {
		f.Page = 1
		return a.operations(ctx, f, hide)
	}
	return
}

// Only online searches support cooperative running cancellation. Other
// running tasks must finish or expire under the queue's existing lease rules.
func (a *API) changeJob(ctx context.Context, c wire.Command, action string) error {
	id, e := strconv.ParseInt(c.ID, 10, 64)
	if e != nil || id < 1 {
		return pgx.ErrNoRows
	}
	conflict := problem{409, "任务已变化或已有同类任务，请刷新后重试"}
	var q string
	switch action {
	case "cancel":
		q = `UPDATE jobs SET state='cancelled',finished_at=now(),updated_at=now(),lease_until=NULL,lease_owner='',generation=generation+1
 WHERE id=$1 AND generation::text=$2 AND (state='queued' OR (state='running' AND kind='online_search'))`
	case "retry":
		q = `UPDATE jobs SET state='queued',attempts=0,run_after=now(),started_at=NULL,finished_at=NULL,lease_until=NULL,lease_owner='',
 last_error='',result=NULL,generation=generation+1,updated_at=now() WHERE id=$1 AND generation::text=$2
 AND state IN ('dead','failed','partial','cancelled') AND kind<>'online_search'`
	default:
		return pgx.ErrNoRows
	}
	q = "WITH changed AS (" + q + ` RETURNING id,payload)
 INSERT INTO events(kind,source_id,message) SELECT $3,coalesce(payload->>'source_id',''),'桌面端操作任务 #'||id::text FROM changed`
	tag, e := a.Pool.Exec(ctx, q, id, c.Revision, "job_"+action)
	var pe *pgconn.PgError
	if errors.As(e, &pe) && pe.Code == "23505" {
		return conflict
	}
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return conflict
	}
	return nil
}

func (a *API) retryStaged(ctx context.Context, c wire.Command) (out wire.Page, err error) {
	if len(c.IDs) < 1 || len(c.IDs) > 100 {
		return out, problem{400, "请选择 1 到 100 个失败条目"}
	}
	var ids []int64
	for _, raw := range c.IDs {
		n, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || n < 1 {
			return out, problem{400, "条目编号无效"}
		}
		ids = append(ids, n)
	}
	err = pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE staged_items SET state='pending',attempts=0,next_attempt_at=now(),last_error='',processed_at=NULL
 WHERE id=ANY($1::bigint[]) AND state='failed'`, ids)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != int64(len(ids)) {
			return problem{409, "条目已变化，请刷新后重新选择"}
		}
		if _, e = tx.Exec(ctx, `INSERT INTO events(kind,message) VALUES('staged_retry','桌面端重新入库 '||$1::integer||' 条')`, len(ids)); e != nil {
			return e
		}
		_, _, e = jobs.Enqueue(ctx, tx, jobs.Spec{Kind: "ingest_staged", Lane: jobs.LaneBackground, Priority: 5, DedupeKey: "ingest_staged"})
		return e
	})
	if err == nil {
		out.Total = len(ids)
	}
	return
}
