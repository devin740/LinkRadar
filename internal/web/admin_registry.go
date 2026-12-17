package web

import (
	"context"
	"github.com/jackc/pgx/v5"
	"net/http"
	"time"
)

type registryItem struct {
	ID, Name, Mode, Locale, Category, Adapters, State, Reason string
}
type originSummary struct {
	Name                                                                                              string
	Configured, Enabled, Success, Productive, Searchable, Requests, Created, Skipped, Errors, Pending int64
	PerThousand                                                                                       float64
	Last                                                                                              string
}

const registryRows = `WITH items AS (
 SELECT external_id AS id,record->>'name' AS name,record->>'mode' AS mode,
 coalesce(record->>'locale','') AS locale,coalesce(record->>'category','') AS category,
 coalesce(a.ids,'') AS adapters,CASE WHEN record->>'mode'='X' THEN 'excluded'
 WHEN a.enabled AND a.failure<>'' THEN 'failed'
 WHEN a.enabled AND a.searchable THEN 'searchable'
 WHEN a.enabled AND a.success THEN 'verified'
 WHEN a.enabled THEN 'enabled'
 WHEN a.ids IS NOT NULL THEN 'disabled'
 WHEN record->>'mode'='P' THEN 'permission'
 WHEN record->>'mode'='O' THEN 'indirect' ELSE 'pending' END AS state,
 coalesce(nullif(a.failure,''),left(record->>'conditions',240),'') AS reason
 FROM registry_current r LEFT JOIN LATERAL (
 SELECT string_agg(s.id,', ' ORDER BY s.id) ids,bool_or(s.enabled) enabled,
 bool_or(s.enabled AND s.last_success_at IS NOT NULL) success,
 max(s.last_error_kind) FILTER(WHERE s.enabled AND s.last_error<>'') failure,
 bool_or(s.enabled AND EXISTS(SELECT FROM metadata_documents d WHERE d.source_id=s.id AND NOT d.adult AND d.search_tsv<>''::tsvector)) searchable
 FROM sources s WHERE s.id=ANY(r.bindings)) a ON true
 WHERE ($1='' OR record->>'locale' ILIKE '%'||$1||'%') AND ($2='' OR record->>'category'=$2)
 AND ($3='' OR record->>'mode'=$3) AND ($4='' OR external_id=$4 OR record->>'name' ILIKE '%'||$4||'%')
 AND ($5='' OR record->>'group'=$5)
) SELECT * FROM items WHERE ($6='' OR state=$6) AND ($7='' OR reason ILIKE '%'||$7||'%')
 ORDER BY id LIMIT 100 OFFSET $8`

// A configured adapter is counted once per dimension. The registry is not a
// list of active connections. Metadata references do not count as files.
const originMetrics = `WITH runs AS (
 SELECT source_id,sum(coalesce((stats->>'requests')::bigint,0)) req,
 sum(coalesce((stats->>'created')::bigint,0)) created,
 sum(coalesce((stats->>'skipped_known')::bigint,0)) skipped,
 count(*) FILTER(WHERE status='failed') errors
 FROM crawl_runs WHERE started_at>=now()-make_interval(hours=>$1) GROUP BY 1
), pending AS (SELECT source_id,count(*) n FROM staged_items WHERE state='pending' GROUP BY 1),
 tags AS(SELECT unnest(bindings) id, min(record->>'locale') lang,min(record->>'category') cat FROM registry_current GROUP BY 1),
 measured AS (
 SELECT CASE $2::text WHEN 'channel' THEN s.kind WHEN 'language' THEN coalesce(nullif(tags.lang,''),'—')
 WHEN 'category' THEN coalesce(nullif(tags.cat,''),'—') ELSE s.id END AS grp,s.enabled,s.last_success_at,
 coalesce(r.req,0) req,coalesce(r.created,0) created,coalesce(r.skipped,0) skipped,coalesce(r.errors,0) errors,coalesce(p.n,0) pending,
 s.enabled AND (EXISTS(SELECT FROM metadata_documents d WHERE d.source_id=s.id AND NOT d.adult AND d.search_tsv<>''::tsvector)
 OR EXISTS(SELECT FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id JOIN resources x ON x.id=l.resource_id
 WHERE o.source_id=s.id AND l.status='active' AND l.check_state<>'invalid' AND x.status='published' AND x.category<>'adult' AND x.search_tsv<>''::tsvector)) searchable
 FROM sources s LEFT JOIN runs r ON s.id=r.source_id LEFT JOIN pending p ON s.id=p.source_id LEFT JOIN tags ON tags.id=s.id)
 SELECT grp,count(*),count(*) FILTER(WHERE enabled),count(*) FILTER(WHERE last_success_at>=now()-make_interval(hours=>$1)),
 count(*) FILTER(WHERE created>0),count(*) FILTER(WHERE searchable),sum(req),sum(created),sum(skipped),sum(errors),sum(pending),
 coalesce(round(sum(created)*1000.0/nullif(sum(req),0),1),0)::float8,coalesce(to_char(max(last_success_at) AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI'),'—')
 FROM measured GROUP BY 1 ORDER BY sum(created) DESC,1 LIMIT 200`

func (s *Server) adminRegistry(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	q := r.URL.Query()
	page := min(10000, max(1, atoiDefault(q.Get("page"), 1)))
	rows, err := s.Pool.Query(ctx, registryRows, q.Get("locale"), q.Get("category"), q.Get("mode"), q.Get("source"), q.Get("group"), q.Get("state"), q.Get("reason"), (page-1)*100)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[registryItem])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hours := 24
	if q.Get("hours") == "168" {
		hours = 168
	}
	rows, err = s.Pool.Query(ctx, originMetrics, hours, q.Get("dimension"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	summary, err := pgx.CollectRows(rows, pgx.RowToStructByPos[originSummary])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "admin_registry", "来源登记", map[string]any{"Items": items, "Summary": summary, "Hours": hours, "Page": page})
}
