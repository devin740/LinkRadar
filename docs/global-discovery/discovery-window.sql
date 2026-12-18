-- Pass explicit UTC bounds with psql -v start_at=... -v end_at=...
-- Counts reflect current visibility. A later merge or takedown can change a rerun.
BEGIN READ ONLY;
SET LOCAL statement_timeout = '45s';
SET LOCAL TIME ZONE 'UTC';

WITH bounds AS (
    SELECT :'start_at'::timestamptz AS lo, :'end_at'::timestamptz AS hi
), runs AS (
    SELECT count(*) AS runs,
           sum((stats->'dht'->>'Lookups')::bigint) AS lookups,
           sum((stats->'dht'->>'Connections')::bigint) AS connections,
           sum((stats->'dht'->>'TCPTimeouts')::bigint) AS tcp_timeouts,
           sum((stats->'dht'->>'Verified')::bigint) AS verified
    FROM crawl_runs, bounds
    WHERE source_id='native-dht' AND finished_at>=lo AND finished_at<hi
), indexed AS (
    SELECT count(DISTINCT r.id) AS published, count(DISTINCT l.identity) AS active_hashes
    FROM bounds JOIN resources r ON r.created_at>=lo AND r.created_at<hi
    LEFT JOIN resource_links l ON l.resource_id=r.id AND l.provider='magnet' AND l.status='active'
    WHERE r.origin_source='native-dht' AND r.status='published'
      AND r.meta->>'upstream'='native-dht' AND r.meta ? 'metadata_fetched_at'
)
SELECT * FROM bounds CROSS JOIN runs CROSS JOIN indexed;

-- The frontier keeps the last observation per URL. Its totals can change on a revisit.
WITH pages AS (
    SELECT count(*) AS observed,
           count(*) FILTER (WHERE state='done' AND http_status BETWEEN 200 AND 299) AS ok_2xx,
           count(*) FILTER (WHERE state='done' AND http_status=304) AS unchanged,
           count(*) FILTER (WHERE found_links>0) AS with_links,
           count(*) FILTER (WHERE state='failed') AS failed,
           count(*) FILTER (WHERE state='skipped') AS skipped
    FROM crawl_frontier
    WHERE fetched_at>=:'start_at'::timestamptz AND fetched_at<:'end_at'::timestamptz
), indexed AS (
    SELECT count(*) AS published, count(DISTINCT origin_source) AS sources,
           count(*) FILTER (WHERE 'en'=ANY(l.codes)) AS en,
           count(*) FILTER (WHERE 'zh'=ANY(l.codes)) AS zh
    FROM resources r LEFT JOIN resource_languages l ON l.resource_id=r.id
    WHERE r.status='published' AND r.origin_source LIKE 'web:%'
      AND r.created_at>=:'start_at'::timestamptz AND r.created_at<:'end_at'::timestamptz
)
SELECT * FROM pages CROSS JOIN indexed;
COMMIT;
