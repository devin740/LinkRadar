-- Clean up direct-download entries collected before the stricter harvesting rules:
-- hide site-chrome installers and pages that are errors/profiles, and give entries whose
-- title was only a format label ("MP3 (320 kbps)") a title from the file name.
WITH direct_only AS (
  SELECT r.id FROM resources r
  WHERE r.status = 'published'
    AND EXISTS (SELECT 1 FROM resource_links l WHERE l.resource_id = r.id AND l.provider = 'direct')
    AND NOT EXISTS (SELECT 1 FROM resource_links l WHERE l.resource_id = r.id AND l.provider <> 'direct')
)
UPDATE resources SET status = 'hidden', status_reason = 'direct-link cleanup: site chrome or error page', updated_at = now()
WHERE id IN (SELECT id FROM direct_only) AND (
  title ~* '(nothing here|is private|not found|reviews on|''s profile|page not found|access denied|sign in|log in)'
  OR id IN (SELECT resource_id FROM resource_links WHERE provider = 'direct' AND canonical_url ~* '(gog-statics\.com|/galaxy|setup_galaxy)')
);

UPDATE resources r SET
  title = initcap(regexp_replace(regexp_replace(substring(l.canonical_url from '([^/]+)\.[a-z0-9]+$'), '[-_+.]+', ' ', 'g'), '\s+', ' ', 'g')),
  search_tsv = to_tsvector('simple', regexp_replace(substring(l.canonical_url from '([^/]+)\.[a-z0-9]+$'), '[-_+.]+', ' ', 'g')),
  updated_at = now()
FROM resource_links l
WHERE l.resource_id = r.id AND l.provider = 'direct' AND r.status = 'published'
  AND (r.title ~* '^\s*(mp3|wav|flac|ape|m4a|aac|ogg|zip|rar|7z)\s*(\(|（)?[0-9. ]*(kbps|khz)?(\)|）)?\s*$'
       OR r.title ~* '^[a-z0-9_.+-]+\.(mp3|wav|flac|ape|m4a|ogg|zip|rar|7z)$')
  AND substring(l.canonical_url from '([^/]+)\.[a-z0-9]+$') IS NOT NULL;
