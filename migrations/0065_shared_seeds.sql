-- The crawler owns the list. Preserve ordering, explicit paths and both
-- engines' independent enablement, exclusions and scheduling preferences.
WITH merged AS (
 SELECT coalesce(jsonb_agg(seed ORDER BY priority,ord),'[]'::jsonb) seeds
 FROM (
    SELECT DISTINCT ON (seed) seed, (id='directory')::int AS priority, ord
    FROM sources CROSS JOIN LATERAL jsonb_array_elements_text(
      CASE WHEN jsonb_typeof(config->(CASE id WHEN 'directory' THEN 'directory_seeds' ELSE 'seeds' END))='array'
           THEN config->(CASE id WHEN 'directory' THEN 'directory_seeds' ELSE 'seeds' END) ELSE '[]'::jsonb END
    ) WITH ORDINALITY s(seed,ord)
    WHERE id IN ('webcrawl','directory') AND seed <> ''
    ORDER BY seed,priority,ord
 ) ordered
)
UPDATE sources SET config=jsonb_set(config-'directory_seeds','{seeds}',merged.seeds)
FROM merged WHERE id='webcrawl';
UPDATE sources SET config=config-'directory_seeds'
WHERE id='directory' AND EXISTS (SELECT FROM sources WHERE id='webcrawl');
