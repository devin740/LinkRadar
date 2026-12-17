package netsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devin740/LinkRadar/internal/crawler"
	"github.com/devin740/LinkRadar/internal/ingest"
	"github.com/devin740/LinkRadar/internal/linkid"
	"github.com/devin740/LinkRadar/internal/sources"
)

func publisherRoutes(ctx context.Context, pool *pgxpool.Pool, kw string, p originPolicy) ([]*url.URL, error) {
	if p.noBuiltin {
		return nil, nil
	}
	var pages, hosts []string
	for _, raw := range crawler.ReleasePages(kw) {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		pages = append(pages, raw)
		hosts = append(hosts, crawler.HostKey(u))
	}
	rows, err := pool.Query(ctx, `SELECT x.page,x.host,0 FROM unnest($1::text[], $2::text[]) x(page,host)
		LEFT JOIN sites s ON s.host=x.host WHERE (s.host IS NULL OR
		(s.status IN ('ok','pending') AND s.category<>'adult')) AND (x.page<>$3 OR NOT EXISTS (
		 SELECT FROM sources WHERE kind='rss' AND config->>'feed_url'=$4 AND (NOT enabled OR cooldown_until>now())))`, pages, hosts, crawler.FOSSTorrentPage, crawler.FOSSTorrentURL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return approvedURLs(rows, &p, 7)
}

var filmNames = regexp.MustCompile("(?i)big[._ -]*buck[._ -]*bunny|tears[._ -]*of[._ -]*steel")

// A multi-product table can list dozens of different operating systems and
// versions. Use each file's own name, never the page heading or adjacent row.
func publisherFiles(base *url.URL, d *goquery.Document, kw string) []Hit {
	var hits []Hit
	seen := map[string]bool{}
	d.Find("a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		u, err := base.Parse(strings.TrimSpace(a.AttrOr("href", "")))
		if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "magnet") {
			return true
		}
		l, err := linkid.Parse(u.String())
		if err != nil || seen[l.Identity] {
			return true
		}
		title := linkid.FileName(l)
		if l.Magnet != nil {
			title = l.Magnet.DisplayName
		}
		if title == "" {
			return true
		}
		switch strings.ToLower(path.Ext(title)) {
		case ".exe", ".msi", ".msix":
			if qualifier(osName, title) == "" {
				title = "Windows · " + title
			}
		}
		// The open movie mirror abbreviates the title on the Sunflower
		// re-release. Scope that expansion to the publisher's BBB directory.
		if base.Hostname() == "mirror.clarkson.edu" && base.Path == "/blender/demo/movies/BBB/" && strings.HasPrefix(title, "bbb_sunflower_") {
			title = "Big Buck Bunny · " + title
		}
		title = filmNames.ReplaceAllStringFunc(title, func(v string) string {
			if strings.EqualFold(v[:3], "big") {
				return "Big Buck Bunny"
			}
			return "Tears of Steel"
		})
		if !fits(kw, title) || !eligible(Plan{}, kw, Hit{Title: title, Links: []ingest.CandidateLink{{URI: u.String()}}}) {
			return true
		}
		seen[l.Identity] = true
		hits = append(hits, Hit{Key: hashKey(l.Identity), Title: title, PageURL: base.String(), Links: []ingest.CandidateLink{{URI: u.String(), Evidence: "publisher"}}})
		return len(hits) < 10
	})
	return hits
}

// An independent live feed read has no saved crawler cursor. Reuse the
// normal RSS adapter so enclosures, hashes and links have the same identity.
func (c *Client) torrentFeed(ctx context.Context, kw string) ([]Hit, error) {
	if !c.claim() || !c.claim() {
		return nil, errors.New("budget_exhausted")
	}
	cfg, err := json.Marshal(sources.RSSConfig{FeedURL: crawler.FOSSTorrentURL})
	if err != nil {
		return nil, err
	}
	src := sources.Source{ID: "search-publishers", BaseURL: crawler.FOSSTorrentPage, Kind: "rss", Config: cfg, RequestIntervalMS: int(max(c.Interval, 3*time.Second).Milliseconds()), TimeoutSeconds: 8}
	adapter, err := sources.NewRSSAdapter(src)
	if err != nil {
		return nil, err
	}
	res, err := adapter.Discover(ctx, &sources.Env{Fetch: c.Fetch, Source: src, Lane: "interactive", CheckRobots: crawler.RobotsGate(c.Pool, c.Fetch)}, "incremental", nil)
	if err != nil {
		return nil, err
	}
	var hits []Hit
	for _, a := range res.Candidates {
		h := Hit{Key: hashKey(a.ItemKey), Title: a.Title, Content: a.Description, PageURL: crawler.FOSSTorrentPage, Links: a.Links, Meta: a.Meta}
		if eligible(Plan{}, kw, h) && fits(kw, h.Title) {
			hits = append(hits, h)
			if len(hits) >= 20 {
				break
			}
		}
	}
	return hits, nil
}
