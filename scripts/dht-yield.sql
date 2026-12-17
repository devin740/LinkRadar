-- Read-only. Compare equal elapsed windows around 0042; retain equal operator budgets.
-- Run for up to 24h after rollout. 1h/24h/7d include pre-upgrade runs where present.
WITH boundary AS (
 SELECT applied_at AS t,least(now()-applied_at,interval '24 hours') AS span
 FROM schema_migrations WHERE version='0042_metadata_partitions'
), windows AS (
 SELECT name,lo,hi FROM boundary CROSS JOIN LATERAL (VALUES
 ('before',t-span,t),('after',t,t+span),('1h',now()-interval '1h',now()),
 ('24h',now()-interval '24h',now()),('7d',now()-interval '7d',now())
 ) AS v(name,lo,hi)
), runs AS MATERIALIZED (
 SELECT id,started_at,stats AS s,stats->'dht' AS d,stats->'notes'->>0 AS note
 FROM crawl_runs WHERE source_id='native-dht' AND finished_at IS NOT NULL
 AND started_at >= now()-interval '7 days'
), funnel AS (
 SELECT w.name,min(w.lo) AS begins,max(w.hi) AS ends,count(id) AS completed,
 count(d->>'Verified') AS structured,
 sum((s->>'requests')::int) AS requests,
 sum(coalesce(d->>'Replies',substring(note from 'replies=([0-9]+)'))::int) AS replies,
 sum((d->>'Sampled')::int) AS sampled_raw,
 sum(coalesce(d->>'Hashes',substring(note from 'hashes=([0-9]+)'))::int) AS fresh,
 sum(coalesce(d->>'Known',substring(note from 'known=([0-9]+)'))::int) AS known,
 sum(coalesce(d->>'Lookups',substring(note from 'lookups=([0-9]+)'))::int) AS lookups,
 sum(coalesce(d->>'WithPeers',substring(note from 'with_peers=([0-9]+)'))::int) AS with_peers,
 sum((d->>'Connected')::int) AS connected,sum((d->>'Negotiated')::int) AS negotiated,
 sum((d->>'Private')::int) AS private,
 sum(coalesce(d->>'Verified',substring(note from 'verified=([0-9]+)'))::int) AS verified,
 sum((s->>'created')::int) AS created
 FROM windows w LEFT JOIN runs ON started_at>=lo AND started_at<hi GROUP BY w.name
), retained AS MATERIALIZED (
 SELECT r.started_at,i.item_key,i.state,i.processed_at-i.created_at AS lag,
 i.result->>'status' AS action,
 x.status='published' AND x.category<>'adult' AND x.search_tsv<>''::tsvector
 AND x.meta ? 'metadata_fetched_at' AND EXISTS (
 SELECT 1 FROM resource_links l JOIN link_occurrences o ON o.link_id=l.id
 WHERE l.resource_id=x.id AND l.status='active' AND l.provider='magnet'
 AND l.check_state<>'invalid' AND o.source_id='native-dht'
 ) AS searchable
 FROM runs r JOIN staged_items i ON i.run_id=r.id AND i.source_id='native-dht'
 LEFT JOIN resources x ON x.id=(i.result->>'resource_id')::bigint
), outcome AS (
 SELECT w.name,count(i.item_key) AS retained_rows,count(*) FILTER (WHERE state='done' AND action IN ('created','updated','unchanged')) AS ingested,
 count(DISTINCT item_key) FILTER (WHERE searchable AND action='created') AS new_searchable,
 count(DISTINCT item_key) FILTER (WHERE searchable) AS searchable_hashes,
 count(*) FILTER (WHERE state='pending') AS pending,percentile_disc(0.95) within group(order by lag) AS p95_stage
 FROM windows w LEFT JOIN retained i ON started_at>=lo AND started_at<hi GROUP BY w.name
)
SELECT f.*,retained_rows,ingested,new_searchable,searchable_hashes,pending,p95_stage,
 round(1000.0*new_searchable/nullif(requests,0),2) AS new_per_1000,
 round(100.0*verified/nullif(lookups,0),2) AS verified_pct,
 CASE WHEN retained_rows=verified THEN round(100.0*ingested/nullif(verified,0),2) END AS ingested_pct
FROM funnel f JOIN outcome USING(name) ORDER BY name;
