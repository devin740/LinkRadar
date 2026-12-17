-- psql -X -v ON_ERROR_STOP=1 -v cut='2026-12-17T13:52:13Z' -v seconds=600
-- Two equal elapsed windows. Include the pilot only when its window fits between deployments.
BEGIN READ ONLY;
SET LOCAL statement_timeout='90s';
SET LOCAL max_parallel_workers_per_gather=0;
WITH anchor AS (
 SELECT applied_at a, :'cut'::timestamptz b, make_interval(secs=>:seconds) span
 FROM schema_migrations WHERE version='0042_metadata_partitions'
), windows AS (
 SELECT name,lo,hi FROM anchor CROSS JOIN LATERAL (VALUES
 ('baseline',a-span,a),('pilot',a,a+span),('final',b,b+span)) v(name,lo,hi)
 WHERE a<=b AND b+span<=now() AND span>interval '0' AND (name<>'pilot' OR a+span<=b)
), runs AS MATERIALIZED (
 SELECT id,source_id,started_at,finished_at,stats s,stats->'dht' d,stats->'notes'->>0 note
 FROM crawl_runs,anchor WHERE started_at>=a-span AND started_at<b+span AND finished_at IS NOT NULL
 AND source_id IN ('native-dht','webcrawl')
), counts AS (
 SELECT w.name, w.lo,w.hi,source_id,count(*) finished,sum((s->>'requests')::int) requests,
 sum((s->>'created')::int) created,sum((s->>'new_links')::int) new_links,
 sum(coalesce(d->>'Lookups',substring(note from 'lookups=([0-9]+)'))::int) lookups,
 sum(coalesce(d->>'Verified',substring(note from 'verified=([0-9]+)'))::int) verified,
 sum((d->>'RetryQueries')::int) retry_udp,sum((d->>'RetryVerified')::int) retry_verified,
 sum(substring(note from '新发现网站 ([0-9]+)')::int) new_sites
 FROM windows w JOIN runs ON started_at>=lo AND started_at<hi AND finished_at<=hi GROUP BY 1,2,3,4
), indexed AS MATERIALIZED (
 SELECT DISTINCT name,x.id,CASE WHEN o.source_id='native-dht' THEN o.source_id ELSE 'webcrawl' END AS channel
 FROM windows w JOIN resources x ON x.first_seen_at>=lo AND x.first_seen_at<hi
 JOIN resource_links l ON l.resource_id=x.id JOIN link_occurrences o ON o.link_id=l.id
 WHERE (o.source_id LIKE 'web:%' OR o.source_id='native-dht' OR o.source_id='webcrawl')
 AND o.first_seen_at>=lo AND o.first_seen_at<hi
 AND l.status='active' AND l.check_state<>'invalid' AND x.status='published'
 AND x.category<>'adult' AND x.search_tsv<>''::tsvector
), web AS (
 -- The crawler writes during a run, sometimes well past the nominal window boundary.
 -- Count only first publication by web sources during these finished runs.
 SELECT w.name,count(DISTINCT x.id) AS web_created_visible
 FROM windows w JOIN runs r ON r.started_at>=w.lo AND r.started_at<w.hi AND r.finished_at<=w.hi AND r.source_id='webcrawl'
 JOIN resources x ON x.first_seen_at>=r.started_at AND x.first_seen_at<=r.finished_at
 WHERE x.origin_source LIKE 'web:%' AND x.status='published' AND x.category<>'adult'
 AND x.search_tsv<>''::tsvector AND EXISTS (
 SELECT FROM resource_links l JOIN link_occurrences o ON o.link_id=l.id
 WHERE l.resource_id=x.id AND l.status='active' AND l.check_state<>'invalid' AND o.source_id=x.origin_source)
 GROUP BY 1
), staged AS (
 SELECT w.name,count(*) FILTER (WHERE i.state='done' AND i.result->>'status' IN ('created','updated','unchanged')) saved,
 count(DISTINCT i.item_key) FILTER(WHERE i.result->>'status'='created' AND x.status='published'
 AND x.category<>'adult' AND x.search_tsv<>''::tsvector AND x.meta ? 'metadata_fetched_at'
 AND EXISTS(SELECT FROM resource_links l JOIN link_occurrences o ON o.link_id=l.id
 WHERE l.resource_id=x.id AND l.status='active' AND l.provider='magnet'
 AND l.check_state<>'invalid' AND o.source_id='native-dht')) new_hashes
 FROM windows w JOIN runs r ON started_at>=lo AND started_at<hi AND finished_at<=hi
 JOIN staged_items i ON i.run_id=r.id AND i.source_id='native-dht'
 LEFT JOIN resources x ON x.id=(i.result->>'resource_id')::bigint GROUP BY 1
)
SELECT c.*, CASE WHEN c.source_id='native-dht' THEN s.saved END AS dht_saved,
 CASE WHEN c.source_id='native-dht' THEN s.new_hashes END AS dht_searchable_hashes,
 v.n AS first_seen_indexed,CASE WHEN c.source_id='webcrawl' THEN coalesce(web_created_visible,0) END AS web_created_visible, round(1000.0*(CASE WHEN c.source_id='native-dht' THEN coalesce(s.new_hashes,0) ELSE coalesce(web_created_visible,0) END)/nullif(requests,0),2) AS per_1000,
 round(100.0*verified/nullif(lookups,0),2) AS verified_pct
FROM counts c LEFT JOIN staged s USING(name) LEFT JOIN web USING(name)
CROSS JOIN LATERAL (SELECT count(*) n FROM indexed i WHERE i.name=c.name AND i.channel=c.source_id) v
ORDER BY source_id,lo;
COMMIT;
