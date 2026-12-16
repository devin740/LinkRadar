-- Only local counts. Run against a test database with 0028–0032 installed.
BEGIN READ ONLY;
SELECT day,phase,source,lang,category,sample,runs,requests,pages,
       raw_candidates,parsed,added,visible,available,restricted,timeouts,unknown,invalid
FROM discovery_daily
WHERE day >= (now() AT TIME ZONE 'UTC')::date - 7
ORDER BY 1,2,3,4,5,6;

-- Last complete UTC week. First insert gets credit; check status as of now.
WITH boundary AS (SELECT date_trunc('week',now() AT TIME ZONE 'UTC')::date AS stop),
attempts AS (
 SELECT source,lang,sum(requests) req
 FROM discovery_daily CROSS JOIN boundary
 WHERE phase='collect' AND NOT sample AND day>=stop-7 AND day<stop
 GROUP BY 1,2
), links AS (
 SELECT harvest_engine AS source,harvest_lang AS lang,count(*) AS new_links,
        count(*) FILTER (WHERE check_state='valid') good,
        count(*) FILTER (WHERE check_state='invalid') bad
 FROM resource_links l JOIN resources r ON r.id=l.resource_id CROSS JOIN boundary
 WHERE harvest_engine IS NOT NULL AND l.status='active' AND r.status='published'
   AND NOT r.is_test_data AND l.created_at>=((stop-7)::timestamp AT TIME ZONE 'UTC')
   AND l.created_at<(stop::timestamp AT TIME ZONE 'UTC')
 GROUP BY 1,2
)
SELECT source,lang,req,coalesce(new_links,0) AS new_links,
       coalesce(good,0) AS valid,coalesce(bad,0) AS invalid,
       coalesce(new_links-good-bad,0) AS other_states,
       round(100.0*coalesce(good,0)/nullif(req,0),2) AS confirmed_per_100
FROM attempts LEFT JOIN links USING (source,lang)
ORDER BY 1,2;
COMMIT;
