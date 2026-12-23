-- Only reclassify publisher-identified Android games, never arbitrary APKs.
UPDATE resources r
SET category='mobilegame',meta=jsonb_set(meta,'{upstream_type}','"release:mobilegame"'::jsonb),updated_at=now()
WHERE origin_source='webcrawl' AND category IN ('game','game-tools')
 AND meta->>'upstream_type'='release:game'
 AND NOT ('category'=ANY(manual_locks))
 AND EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.provider='direct'
 AND l.canonical_url LIKE 'https://f-droid.org/repo/%.apk');
