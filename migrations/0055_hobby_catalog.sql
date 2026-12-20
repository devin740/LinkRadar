INSERT INTO categories (slug,name,sort,parent) VALUES ('hobby','兴趣爱好',36,'course')
ON CONFLICT (slug) DO NOTHING;

-- Old Kiwix imports read only the first 24 characters of the OPDS field.
-- A multilingual catalogue does not distinguish speech from translations.
-- Preserve independent evidence and respect manual language/title locks.
WITH revised AS (
 UPDATE resources r SET meta=jsonb_set(r.meta,'{languages}',
    coalesce((SELECT jsonb_agg(e) FROM jsonb_array_elements(r.meta->'languages') e
              WHERE e->>'source' IS DISTINCT FROM 'opds_language'),'[]'::jsonb)
    || '[{"aspect":"catalog","language":"mul","source":"opds_language","confidence":95}]'::jsonb)
 WHERE category='dataset' AND title LIKE '%[Kiwix Metalink]'
 AND NOT (manual_locks && ARRAY['language','languages','title'])
 AND (strpos(description,'_mul_')>0 OR
      (SELECT count(DISTINCT e->>'language') FROM jsonb_array_elements(r.meta->'languages') e
       WHERE e->>'source'='opds_language')>1)
 RETURNING id,meta
)
UPDATE resource_languages l SET codes=ARRAY(
 SELECT DISTINCT split_part(e->>'language','-',1) AS code FROM jsonb_array_elements(r.meta->'languages') e
 WHERE e->>'aspect' IN ('audio','resource') AND e->>'language' ~ '^[a-z]{2}(-|$)' ORDER BY code
) FROM revised r WHERE r.id=l.resource_id;
