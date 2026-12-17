-- psql -XqAt -v ON_ERROR_STOP=1 -U linkradar. Only source IDs and aggregate counts.
BEGIN READ ONLY;
SET LOCAL statement_timeout='90s';
SET LOCAL max_parallel_workers_per_gather=0;
select 'binding',external_id,array_to_string(bindings,',') from registry_current order by 2;
WITH keys AS (select distinct unnest(bindings) id from registry_current union select id from sources where kind in ('metadata','dht','native_dht','search') or id='webcrawl'),
live AS (select o.source_id,count(distinct x.id) n,count(distinct x.id)filter(where x.first_seen_at >=now()-interval '24 hours') day_count
 from link_occurrences o join resource_links l on l.id=o.link_id join resources x on x.id=l.resource_id
 where o.source_id in (select id from keys) and l.status='active' and l.check_state<>'invalid' and x.status='published' and x.category<>'adult' and x.search_tsv<>''::tsvector group by 1),
refs as (select source_id,count(*) n from metadata_documents where not adult and search_tsv<>''::tsvector group by 1)
select 'adapter',k.id,coalesce(s.kind,'missing'),s.enabled,s.status,coalesce(s.last_error_kind,''),coalesce(live.n,0),coalesce(day_count,0),coalesce(refs.n,0)
 from keys k left join sources s on s.id=k.id left join live on live.source_id=k.id left join refs on refs.source_id=k.id order by k.id;
WITH endpoints AS (
 SELECT DISTINCT external_id,regexp_replace(host,'^www\.','') h FROM registry_current
),live AS (
 SELECT substr(o.source_id,5) host, count(DISTINCT r.id) n
 FROM link_occurrences o JOIN resource_links l ON l.id=o.link_id JOIN resources r ON r.id=l.resource_id
 WHERE o.source_id LIKE 'web:%' AND l.status='active' AND l.check_state<>'invalid'
 AND r.status='published' AND r.category<>'adult' AND r.search_tsv<>''::tsvector
 GROUP BY 1
),existing AS (
 SELECT regexp_replace(split_part(split_part(lower(base_url),'://',2),'/',1),'^www\.','') h,
 count(*) n FROM sources WHERE base_url LIKE 'http%' GROUP BY 1
)
SELECT 'site',e.external_id,coalesce(s.status,'-'),coalesce(s.pages_crawled,0),coalesce(live.n,0),coalesce(existing.n,0)
 FROM endpoints e LEFT JOIN sites s ON s.host=e.h LEFT JOIN live ON live.host=e.h
 LEFT JOIN existing ON existing.h=e.h ORDER BY 1;
COMMIT;
