-- Read only. psql -v seconds=300 -f scripts/language-yield.sql
-- For a rollout without a migration add -v rollout=2026-12-17T22:16:07Z
-- (UTC after the old worker stopped). Defaults to migration 0046. Allow 45 s for
-- draining the old workers. A later re-run may reflect link rechecks,
-- language corrections and expiry of staged items. Empty = not ready.
\if :{?seconds}
\else
\set seconds 300
\endif
WITH deployment AS (
  SELECT applied_at - interval '45 seconds' AS stopped,
         (SELECT min(started_at) FROM crawl_runs WHERE started_at > applied_at) AS resumed,
         make_interval(secs => :'seconds'::int) AS span
\if :{?rollout}
  FROM (SELECT :'rollout'::timestamptz AS applied_at) AS release
\else
  FROM schema_migrations WHERE version = '0046_crawl_language_yield'
\endif
), windows AS (
  SELECT label, lo, hi FROM deployment CROSS JOIN LATERAL (VALUES
    ('before', stopped-span, stopped), ('after', resumed, resumed+span)
  ) v(label,lo,hi)
  WHERE now() >= resumed+span AND span > interval '0 seconds'
), library AS (
  SELECT w.label, count(*) FILTER (WHERE r.origin_source LIKE 'web:%') AS web,
         count(*) FILTER (WHERE r.origin_source = 'native-dht') AS dht,
         count(*) FILTER (WHERE r.origin_source = 'meta-kiwix') AS kiwix,
         count(*) FILTER (WHERE 'zh'=ANY(l.codes)) AS zh,
         count(*) FILTER (WHERE 'en'=ANY(l.codes)) AS en
  FROM windows w JOIN resources r ON r.created_at >= w.lo AND r.created_at < w.hi
  LEFT JOIN resource_languages l ON l.resource_id = r.id
  WHERE (r.origin_source LIKE 'web:%' OR r.origin_source IN ('native-dht','meta-kiwix'))
    AND r.status='published' AND r.category<>'adult' AND r.search_tsv<>''::tsvector
    AND EXISTS (SELECT FROM resource_links x WHERE x.resource_id=r.id
                AND x.status='active' AND x.check_state<>'invalid')
  GROUP BY w.label
), runs AS MATERIALIZED (
  SELECT w.label, c.id, c.stats->'dht' AS d, c.finished_at-c.started_at AS elapsed FROM windows w JOIN crawl_runs c
    ON c.started_at >= w.lo AND c.finished_at <= w.hi
  WHERE c.source_id='native-dht' AND c.stats->'dht' IS NOT NULL
), totals AS (
  SELECT label, count(*) AS jobs, round(avg(extract(epoch FROM elapsed)),2) AS avg_seconds, sum((d->>'Queries')::int) AS udp,
         sum((d->>'Replies')::int) AS replies,
         sum((d->>'RetryQueries')::int) AS retries,
         sum((d->>'Lookups')::int) AS lookups, sum((d->>'Verified')::int) AS verified
  FROM runs GROUP BY label
), retained AS (
  SELECT c.label, count(DISTINCT r.id) AS dht_indexed
  FROM runs c JOIN staged_items i ON i.run_id=c.id AND i.source_id='native-dht'
  JOIN resources r ON r.id=(i.result->>'resource_id')::bigint
  WHERE i.state='done' AND i.result->>'status'='created'
    AND r.status='published' AND r.category<>'adult' AND r.search_tsv<>''::tsvector
    AND r.meta ? 'metadata_fetched_at' AND EXISTS (
        SELECT FROM resource_links x JOIN link_occurrences o ON o.link_id=x.id
        WHERE x.resource_id=r.id AND x.provider='magnet' AND x.status='active'
          AND x.check_state<>'invalid' AND o.source_id='native-dht')
  GROUP BY c.label
)
SELECT w.*,coalesce(web,0) AS web,coalesce(dht,0) AS dht,coalesce(kiwix,0) AS kiwix,
       coalesce(zh,0) AS zh,coalesce(en,0) AS en,
       jobs,udp,replies,retries,lookups,verified,coalesce(dht_indexed,0) AS dht_indexed,
       round(1000.0*coalesce(dht_indexed,0)/nullif(udp,0),2) AS new_per_1000,avg_seconds
FROM windows w LEFT JOIN library USING(label) LEFT JOIN totals USING(label)
LEFT JOIN retained USING(label) ORDER BY w.lo;
