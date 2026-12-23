package crawler

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/ingest"
)

// Refresh through the ordinary frontier. Only an already productive site
// can qualify. Use existing queue capacity, leases, robots and per-host
// delays for the home page, detail pages and the slow one-off repair.
func (c *Crawler) prepareBooks(ctx context.Context) error {
	room := c.freeSlots(true)
	if room < 8 || len(c.Cfg.CustomSeeds()) == 0 {
		return nil
	}
	// Select an existing catalogue by previously observed page structure.
	// No request is issued here. Recheck the current seed allowlist before requeueing.
	var raw string
	err := c.Pool.QueryRow(ctx, `SELECT s.url FROM sites s
   JOIN crawl_frontier f ON f.site_id=s.id
   WHERE s.status='ok' AND s.resource_pages>0 AND f.url LIKE '%/audiobook/%'
   LIMIT 1`).Scan(&raw)
	if err != nil {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || c.excluded(u.Hostname()) {
		return nil
	}
	home := u.Scheme + "://" + u.Host + "/"
	if c.allowedOrigins != nil && !c.allowedOrigins[strings.ToLower(u.Hostname())] {
		return nil
	}
	tag, err := c.Pool.Exec(ctx, `WITH active AS (
   SELECT id FROM sites WHERE host=$3 AND status='ok' AND resource_pages>0
 ), due AS (
   SELECT url FROM crawl_frontier
   WHERE url=$1 AND site_id IN(SELECT id FROM active) AND is_home AND state='done'
   AND fetched_at<now()-interval '45 minutes'
   AND (SELECT count(*) FROM (SELECT 1 FROM crawl_frontier WHERE host=$3
        AND state='queued' AND url LIKE $1||'audiobook/%' LIMIT 240) q)<240
 ), capacity AS (
   -- Repair pages outrank new ones. Keep only one outstanding when
   -- fresh works are due, even if a previous run did not reach this site.
   SELECT greatest(0, (CASE WHEN EXISTS (
     SELECT 1 FROM crawl_frontier WHERE host=$3 AND state='queued'
       AND NOT is_home AND fetched_at IS NULL AND next_at<=now()
   ) THEN 1 ELSE $2::int END) - (
     SELECT count(*) FROM (SELECT 1 FROM crawl_frontier WHERE host=$3
       AND state IN ('queued','running') AND fetched_at IS NOT NULL AND priority=92
       AND url LIKE $1||'%audiobook/%' LIMIT 4) backlog
   )) AS slots
 ), old AS (
   SELECT url FROM crawl_frontier WHERE host=$3 AND site_id IN(SELECT id FROM active)
   AND state='done' AND found_links>=4 AND coalesce(validator_profile,'')<>'books-v2'
   AND url LIKE $1||'%audiobook/%'
   AND fetched_at<now()-interval '30 minutes'
   ORDER BY found_links DESC,fetched_at LIMIT (SELECT slots FROM capacity)
 )
 UPDATE crawl_frontier SET state='queued',next_at=now(),priority=CASE WHEN is_home THEN 104 ELSE 92 END,
    etag='',last_modified=''
 WHERE state='done' AND url IN (SELECT url FROM due UNION ALL SELECT url FROM old)`, home, min(4, room/8), HostKey(u))
	if err == nil {
		c.queueSize.Add(tag.RowsAffected())
	}
	return err
}

// The index lists audio shards first, then much larger text archives.
// Reading only the last XML file on every visit starves all recordings.
// Rotate among the announced shards without constructing any remote URLs.
func bookSitemapOrder(children []string, turn int64) []string {
	var audio, books []string
	for _, child := range children {
		u, err := url.Parse(child)
		if err != nil || !strings.HasSuffix(u.Path, ".xml.gz") {
			continue
		}
		switch {
		case strings.HasPrefix(u.Path, "/sitemap_audiobook_"):
			audio = append(audio, child)
		case strings.HasPrefix(u.Path, "/sitemap_ebook_"):
			books = append(books, child)
		}
	}
	// Every fourth visit starts with ebooks. The caller traverses backwards.
	group := audio
	index := turn - turn/4
	if turn%4 == 3 {
		group = books
		index = turn / 4
	}
	if len(group) > 0 {
		child := group[index%int64(len(group))]
		children = append(children, child)
	}
	return children
}

func bookSitemapTurn() int64 { return time.Now().Unix() / int64((45 * time.Minute).Seconds()) }

// Catalogues can translate their navigation into many languages. Only the
// actual title slug helps choose among works on the same site. Use this
// hint solely for scheduling; the HTML declaration decides indexing.
func (b *siteBatch) preferWorkTitles(preferred string) {
	if preferred == "" {
		return
	}
	var primary, english, other []string
	for _, raw := range b.urls {
		u, err := url.Parse(raw)
		if err != nil {
			other = append(other, raw)
			continue
		}
		if u.Path == "/" {
			primary = append(primary, raw)
			continue
		}
		prefix := catalogueBookPage.FindString(u.Path)
		if prefix == "" {
			other = append(other, raw)
			continue
		}
		code := ingest.ShortTitleLanguage(strings.TrimPrefix(u.Path, prefix))
		switch code {
		case preferred:
			primary = append(primary, raw)
		case "en":
			english = append(english, raw)
		default:
			other = append(other, raw)
		}
	}
	b.urls = append(append(primary, english...), other...)
}
