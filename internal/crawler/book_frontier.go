package crawler

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/ingest"
)

const bookHome = "https://www.digitalbook.io/"

// Refresh through the ordinary frontier. Only an already productive site
// can qualify. Use existing queue capacity, leases, robots and per-host
// delays for the home page, detail pages and the slow one-off repair.
func (c *Crawler) prepareBooks(ctx context.Context) error {
	room := c.freeSlots(true)
	if c.Cfg.NoBuiltinSeeds || room < 8 || c.excluded("www.digitalbook.io") {
		return nil
	}
	tag, err := c.Pool.Exec(ctx, `WITH active AS (
   SELECT id FROM sites WHERE host='digitalbook.io' AND status='ok' AND resource_pages>0
 ), due AS (
   SELECT url FROM crawl_frontier
   WHERE url=$1 AND site_id IN(SELECT id FROM active) AND is_home AND state='done'
   AND fetched_at<now()-interval '45 minutes'
   AND (SELECT count(*) FROM (SELECT 1 FROM crawl_frontier WHERE host='digitalbook.io'
        AND state='queued' AND url LIKE 'https://www.digitalbook.io/audiobook/%' LIMIT 240) q)<240
 ), capacity AS (
   -- Repair pages outrank new ones. Keep only one outstanding when
   -- fresh works are due, even if a previous run did not reach this site.
   SELECT greatest(0, (CASE WHEN EXISTS (
     SELECT 1 FROM crawl_frontier WHERE host='digitalbook.io' AND state='queued'
       AND NOT is_home AND fetched_at IS NULL AND next_at<=now()
   ) THEN 1 ELSE $2::int END) - (
     SELECT count(*) FROM (SELECT 1 FROM crawl_frontier WHERE host='digitalbook.io'
       AND state IN ('queued','running') AND fetched_at IS NOT NULL AND priority=92
       AND url LIKE 'https://www.digitalbook.io/%audiobook/%' LIMIT 4) backlog
   )) AS slots
 ), old AS (
   SELECT url FROM crawl_frontier WHERE host='digitalbook.io' AND site_id IN(SELECT id FROM active)
   AND state='done' AND found_links>=4 AND coalesce(validator_profile,'')<>'books-v2'
   AND url LIKE 'https://www.digitalbook.io/%audiobook/%'
   AND fetched_at<now()-interval '30 minutes'
   ORDER BY found_links DESC,fetched_at LIMIT (SELECT slots FROM capacity)
 )
 UPDATE crawl_frontier SET state='queued',next_at=now(),priority=CASE WHEN is_home THEN 104 ELSE 92 END,
    etag='',last_modified=''
 WHERE state='done' AND url IN (SELECT url FROM due UNION ALL SELECT url FROM old)`, bookHome, min(4, room/8))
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

// DigitalBook translates its navigation into many languages. Only the
// actual title slug helps choose among works on the same site. Use this
// hint solely for scheduling; the HTML declaration decides indexing.
func (b *siteBatch) preferWorkTitles(preferred string) {
	if b.host != "digitalbook.io" || preferred == "" {
		return
	}
	var primary, english, other []string
	for _, raw := range b.urls {
		u, err := url.Parse(raw)
		if err != nil {
			other = append(other, raw)
			continue
		}
		if raw == bookHome {
			primary = append(primary, raw)
			continue
		}
		prefix := digitalBookPage.FindString(u.Path)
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
