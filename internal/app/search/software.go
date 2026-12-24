package search

// A batch of architecture builds can be larger than a whole language window.
// Rank across the filtered software set before applying LIMIT/OFFSET. This
// affects default browsing only. Searches and date sorts retain every release.
func softwareBrowse(f Filter) bool {
	if !f.BrowseCategory || !f.Public || f.Sort != "language" || f.TaskID != "" || f.Query != "" {
		return false
	}
	switch f.Category {
	case "software", "linux", "windows", "macos", "android", "ios", "sourcecode":
		return true
	}
	return false
}

// Do not use filename similarity to merge records. Each family gets one
// representative per round; unknown titles remain independent. For Go the
// catalogue lists old versions last, so ingestion time is not version order.
const softwareRank = `WITH products AS (
 SELECT r.id,
  CASE
    WHEN r.title ~ '^go[0-9]+[.][0-9]+([.][0-9]+)?[.](windows|darwin|linux|freebsd|netbsd|openbsd|src)[.-]' THEN 'go-sdk'
    WHEN r.title LIKE '% · %' AND r.meta->>'upstream_type'='release:software'
      THEN lower(split_part(r.title,' · ',1))
    WHEN r.title ~* '^(microsoft edge|firefox|thunderbird|python|nodejs|sqlite-tools)[ ._-]' THEN lower(substring(r.title from '^[a-zA-Z]+'))
    ELSE lower(regexp_replace(left(r.title,160), '[ ._-]+v?[0-9]{1,5}[.][0-9].*$', '', 'i'))
  END product,
  CASE WHEN r.title ~ '^go[0-9]{1,3}[.][0-9]{1,4}' THEN
   regexp_match(r.title,'^go([0-9]{1,3})[.]([0-9]{1,4})[.]([0-9]{1,4}|)')::text[] END go_parts
 FROM resources r WHERE `

const softwareEditions = `
), editions AS (
 SELECT r.id, row_number() OVER (PARTITION BY product ORDER BY
   go_parts[1]::int DESC NULLS LAST,go_parts[2]::int DESC NULLS LAST,
   coalesce(nullif(go_parts[3],'')::int,0) DESC,
   (go_parts IS NOT NULL AND r.title LIKE '%-amd64.%') DESC, r.created_at DESC,r.id DESC) edition
 FROM products JOIN resources r USING(id)
) `
