-- Titles that were only a version number ("162.0.1") get the file's name; same-titled
-- duplicates from one site (one song as MP3 and WAV) are merged into one resource.
UPDATE resources r SET
  title = trim(regexp_replace(regexp_replace(
            substring(l.canonical_url from '([^/?#]+)(?:[?#].*)?$'),
            '\.(tar\.(gz|xz|bz2|zst)|zip|rar|7z|gz|xz|bz2|exe|msi|dmg|pkg|deb|rpm|apk|iso|img|appimage|jar|torrent|epub|mobi|azw3|mkv|mp4|avi|flac|ape|mp3)$', '', 'i'),
            '[-_+]+', ' ', 'g')),
  updated_at = now()
FROM resource_links l
WHERE l.resource_id = r.id AND l.provider = 'direct' AND r.status = 'published'
  AND r.title ~* '^\s*v?[0-9]+(\.[0-9]+)*[a-z0-9-]{0,8}\s*$';

UPDATE resources SET status = 'hidden', status_reason = 'title is only a version number', updated_at = now()
WHERE status = 'published' AND title ~* '^\s*v?[0-9]+(\.[0-9]+)*[a-z0-9-]{0,8}\s*$';

UPDATE resources SET search_tsv = to_tsvector('simple', title)
WHERE status = 'published' AND updated_at > now() - interval '1 minute' AND search_tsv IS NOT NULL
  AND id IN (SELECT resource_id FROM resource_links WHERE provider = 'direct');

WITH ranked AS (
  SELECT r.id, first_value(r.id) OVER (PARTITION BY lower(r.title), r.origin_source ORDER BY r.id) AS keeper
  FROM resources r
  WHERE r.status = 'published' AND r.origin_source LIKE 'web:%'
    AND NOT EXISTS (SELECT 1 FROM resource_links l WHERE l.resource_id = r.id AND l.provider <> 'direct')
), dups AS (SELECT id, keeper FROM ranked WHERE id <> keeper),
moved AS (UPDATE resource_links l SET resource_id = d.keeper FROM dups d WHERE l.resource_id = d.id RETURNING l.id)
UPDATE resources r SET status = 'merged', merged_into = d.keeper, status_reason = 'same title on the same site', updated_at = now()
FROM dups d WHERE r.id = d.id;
